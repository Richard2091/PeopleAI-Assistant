package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	ast "github.com/pelletier/go-toml/v2/unstable"
	"github.com/zalando/go-keyring"
)

const endpoint = "https://codex.404exception.cn"
const service = "cn.404exception.peopleai"
const provider = "peopleai_desktop"

var unsafeConfig = errors.New("配置格式不兼容或存在同名服务，请先检查配置。未覆盖原文件。")
var diskErr = errors.New("无法安全读写配置，请检查目录权限和可用空间。")

type settings struct{ Dir, Data string }

func paths() (settings, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return settings{}, diskErr
	}
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".codex")
	}
	if !filepath.IsAbs(dir) {
		return settings{}, diskErr
	}
	return settings{dir, filepath.Join(dir, "peopleai-assistant")}, nil
}
func (s settings) config() string { return filepath.Join(s.Dir, "config.toml") }
func (s settings) state() string  { return filepath.Join(s.Data, "restore.json") }
func (s settings) helper() string {
	name := "peopleai-helper"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(s.Data, name)
}
func read(path string) ([]byte, error) {
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil || !st.Mode().IsRegular() || st.Size() > 8<<20 {
		return nil, diskErr
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, diskErr
	}
	return b, nil
}
func atomic(path string, b []byte, mode os.FileMode) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if e != nil {
		return diskErr
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e == nil {
		e = f.Chmod(mode)
	}
	if e == nil {
		e = f.Sync()
	}
	if f.Close() != nil || e != nil {
		return diskErr
	}
	if os.Rename(f.Name(), path) != nil {
		return diskErr
	}
	return nil
}

type change struct {
	start, end int
	value      string
}

func configure(src []byte, helper, model, imageKey string) ([]byte, error) {
	return configureWithWebSockets(src, helper, model, imageKey, true)
}

// Use value offsets only. Keep comments, key order, multiline strings and unrelated tables intact.
func configureWithWebSockets(src []byte, helper, model, imageKey string, websockets bool) ([]byte, error) {
	bom := []byte{239, 187, 191}
	b := bytes.TrimPrefix(src, bom)
	var doc map[string]any
	if toml.Unmarshal(b, &doc) != nil {
		return nil, unsafeConfig
	}
	if providers, ok := doc["model_providers"].(map[string]any); ok && providers[provider] != nil {
		return nil, unsafeConfig
	}
	fields := map[string]string{"model_provider": provider, "model": model}
	var p ast.Parser
	p.Reset(b)
	var edits []change
	for p.NextExpression() {
		x := p.Expression()
		if x.Kind == ast.Table || x.Kind == ast.ArrayTable {
			break
		}
		if x.Kind != ast.KeyValue {
			continue
		}
		it := x.Key()
		if !it.Next() {
			continue
		}
		key := string(it.Node().Data)
		value, ok := fields[key]
		if !ok || it.Next() {
			continue
		}
		v := x.Value()
		if v.Kind != ast.String || v.Raw.Length == 0 {
			return nil, unsafeConfig
		}
		edits = append(edits, change{int(v.Raw.Offset), int(v.Raw.Offset + v.Raw.Length), fmt.Sprintf("%q", value)})
		delete(fields, key)
	}
	if p.Error() != nil {
		return nil, unsafeConfig
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	for _, c := range edits {
		b = bytes.Join([][]byte{b[:c.start], []byte(c.value), b[c.end:]}, nil)
	}
	var top string
	for _, k := range []string{"model_provider", "model"} {
		if v, ok := fields[k]; ok {
			top += fmt.Sprintf("%s = %q\n", k, v)
		}
	}
	providerFields := map[string]any{"name": "人民的AI", "base_url": endpoint, "requires_openai_auth": false, "wire_api": "responses", "supports_websockets": websockets}
	if imageKey != "" {
		if !validKey(imageKey) {
			return nil, unsafeConfig
		}
		providerFields["experimental_bearer_token"] = imageKey
	}
	table, e := toml.Marshal(providerFields)
	if e != nil {
		return nil, unsafeConfig
	}
	out := []byte(fmt.Sprintf("%s%s\n[model_providers.%s]\n%s", top, b, provider, table))
	if imageKey != "" {
		out = append(out, `http_headers = { "x-openai-actor-authorization" = "local-image-extension" }`+"\n"...)
	} else {
		// 只在恢复或迁移旧版配置时重建命令认证段。
		auth, e := toml.Marshal(map[string]any{"command": helper, "args": []string{"--provider-auth"}, "timeout_ms": 30000})
		if e != nil {
			return nil, unsafeConfig
		}
		out = append(out, fmt.Sprintf("\n[model_providers.%s.auth]\n%s", provider, auth)...)
	}
	var check map[string]any
	if toml.Unmarshal(out, &check) != nil || check["model_provider"] != provider || check["model"] != model {
		return nil, unsafeConfig
	}
	if bytes.HasPrefix(src, bom) {
		out = append(bom, out...)
	}
	return out, nil
}
func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

type snapshot struct {
	Before, After string
	Missing       bool
	Pending       string `json:",omitempty"`
	Restored      string `json:",omitempty"`
}

func (s settings) currentModel() string {
	b, _ := read(s.config())
	if name := readModel(b); name != "" {
		return name
	}
	return "gpt-6.3-astra"
}

func readModel(b []byte) string {
	var doc struct{ Model string }
	if toml.Unmarshal(bytes.TrimPrefix(b, []byte{239, 187, 191}), &doc) == nil && modelPattern.MatchString(doc.Model) {
		return doc.Model
	}
	return ""
}

// 只读取助手托管的服务，供重建配置和校验恢复摘要使用。
func managedImageKey(b []byte) string {
	var doc struct {
		Providers map[string]struct {
			Token string `toml:"experimental_bearer_token"`
		} `toml:"model_providers"`
	}
	if toml.Unmarshal(bytes.TrimPrefix(b, []byte{239, 187, 191}), &doc) != nil {
		return ""
	}
	return doc.Providers[provider].Token
}

func managedWebSockets(b []byte) bool {
	var doc struct {
		Providers map[string]struct {
			WS bool `toml:"supports_websockets"`
		} `toml:"model_providers"`
	}
	if toml.Unmarshal(bytes.TrimPrefix(b, []byte{239, 187, 191}), &doc) != nil {
		return false
	}
	return doc.Providers[provider].WS
}

func (s settings) backup() string  { return filepath.Join(s.Data, "original.bak") }
func (s settings) account() string { return hash([]byte(s.Dir)) }
func (s settings) apply(key, model string) error {
	if !validKey(key) {
		return unsafeConfig
	}
	if os.MkdirAll(s.Data, 0700) != nil {
		return diskErr
	}
	if st, e := os.Lstat(s.Data); e != nil || !st.IsDir() {
		return diskErr
	}
	lock := filepath.Join(s.Data, "lock")
	if os.Mkdir(lock, 0700) != nil {
		return errors.New("配置目录被锁定，请检查是否已有助手在运行。")
	}
	defer os.Remove(lock)
	if b, e := read(s.state()); e != nil || b != nil {
		return errors.New("已保存过配置，请先恢复原配置再重新设置。")
	}
	old, e := read(s.config())
	if e != nil {
		return e
	}
	next, e := configure(old, s.helper(), model, key)
	if e != nil {
		return e
	}
	if e = atomic(s.backup(), old, 0600); e != nil {
		return e
	}
	rec, _ := json.Marshal(snapshot{Before: hash(old), After: hash(next), Missing: old == nil})
	if e = atomic(s.state(), rec, 0600); e != nil {
		return e
	}
	if keyring.Set(service, s.account(), key) != nil {
		os.Remove(s.state())
		return errors.New("系统凭据库不可用，配置未更改。")
	}
	now, e := read(s.config())
	if e != nil || !bytes.Equal(now, old) || atomic(s.config(), next, 0600) != nil {
		keyring.Delete(service, s.account())
		os.Remove(s.state())
		return diskErr
	}
	return nil
}

// 只接受能逐字重建的接入变更。原始备份始终保留首次接入前的内容，
// 摘要对应从该备份生成的版本，其他工具改动的独立表在当前文件中保留。
func (s settings) restoreSource(a snapshot, old, cur []byte) ([]byte, error) {
	if h := hash(cur); h == a.After || h == a.Pending {
		return old, nil
	}
	conflict := errors.New("接入配置已被其他程序修改。为保留修改，请对照原配置备份手动合并。")
	model := readModel(cur)
	if model == "" {
		return nil, conflict
	}
	imageKey := managedImageKey(cur)
	ws := managedWebSockets(cur)
	expected, e := configureWithWebSockets(old, s.helper(), model, imageKey, ws)
	if e != nil || (hash(expected) != a.After && hash(expected) != a.Pending) {
		return nil, conflict
	}
	// 仅在托管段仍完整、原有顶层字段没有移动时移除追加的服务段并还原文件头。
	split := bytes.LastIndex(expected, []byte("\n[model_providers."+provider+"]\n"))
	if split < 0 || !bytes.HasSuffix(cur, expected[split:]) {
		return nil, conflict
	}
	prefix := func(b []byte) []byte {
		var p ast.Parser
		data := bytes.TrimPrefix(b, []byte{239, 187, 191})
		p.Reset(data)
		for p.NextExpression() {
			x := p.Expression()
			if x.Kind == ast.Table || x.Kind == ast.ArrayTable {
				it := x.Key()
				if !it.Next() {
					break
				}
				end := len(b) - len(data) + int(it.Node().Raw.Offset)
				return b[:bytes.LastIndexByte(b[:end], '\n')+1]
			}
		}
		return b
	}
	before, after := prefix(old), prefix(expected[:split])
	body := cur[:len(cur)-(len(expected)-split)]
	if !bytes.Equal(prefix(body), after) {
		return nil, conflict
	}
	restored := bytes.Join([][]byte{before, body[len(after):]}, nil)
	check, e := configureWithWebSockets(restored, s.helper(), model, imageKey, ws)
	if e != nil || !bytes.Equal(check, cur) {
		return nil, conflict
	}
	return restored, nil
}

func (s settings) restore() error {
	lock := filepath.Join(s.Data, "lock")
	if os.Mkdir(lock, 0700) != nil {
		return errors.New("暂无备份或配置正在写入。")
	}
	defer os.Remove(lock)
	r, e := read(s.state())
	var a snapshot
	if e != nil || json.Unmarshal(r, &a) != nil {
		return errors.New("没有可恢复的配置记录。")
	}
	old, e := read(s.backup())
	if e != nil || old == nil || hash(old) != a.Before {
		return errors.New("原配置备份不完整，已停止恢复。")
	}
	cur, e := read(s.config())
	if e != nil {
		return e
	}
	if hash(cur) != a.Before && (a.Restored == "" || hash(cur) != a.Restored) {
		restored, err := s.restoreSource(a, old, cur)
		if err != nil {
			return err
		}
		// 凭据清理失败时仍可重试，不重复覆盖外部编辑。
		if !bytes.Equal(restored, old) {
			a.Restored = hash(restored)
			record, _ := json.Marshal(a)
			if atomic(s.state(), record, 0600) != nil {
				return diskErr
			}
		}
		now, err := read(s.config())
		if err != nil || !bytes.Equal(now, cur) {
			return diskErr
		}
		if a.Missing && len(restored) == 0 {
			e = os.Remove(s.config())
		} else {
			e = atomic(s.config(), restored, 0600)
		}
		if e != nil {
			return diskErr
		}
	}
	if e = keyring.Delete(service, s.account()); e != nil && !errors.Is(e, keyring.ErrNotFound) {
		return errors.New("配置已恢复，凭据清理失败，请再次点击恢复。")
	}
	if os.Remove(s.state()) != nil {
		return diskErr
	}
	os.Remove(s.backup())
	os.Remove(s.helper())
	return nil
}
func validKey(v string) bool {
	return len(v) >= 8 && len(v) <= 2048 && !strings.ContainsAny(v, " \t\r\n\x00")
}

// 更换密钥时保留第一次接入前的备份，接入字段冲突时中止更新。
func (s settings) importKey(key string) error {
	if !validKey(key) {
		return unsafeConfig
	}
	if _, e := os.Stat(s.state()); os.IsNotExist(e) {
		return s.apply(key, s.currentModel())
	}
	return s.update(key, "")
}

// 修改默认模型时保留首次接入前的备份。中途退出仍可从新旧两种受管状态恢复。
func (s settings) update(key, model string) error {
	if (key != "" && !validKey(key)) || (model != "" && !modelPattern.MatchString(model)) || (key == "" && model == "") {
		return unsafeConfig
	}
	lock := filepath.Join(s.Data, "lock")
	if os.Mkdir(lock, 0700) != nil {
		return diskErr
	}
	defer os.Remove(lock)
	r, e := read(s.state())
	var a snapshot
	if e != nil || json.Unmarshal(r, &a) != nil {
		return diskErr
	}
	cur, e := read(s.config())
	if e != nil {
		return e
	}
	old, e := read(s.backup())
	if e != nil || old == nil || hash(old) != a.Before {
		return errors.New("原配置备份不完整，已停止更新。")
	}
	base, e := s.restoreSource(a, old, cur)
	if e != nil {
		return e
	}
	var changed bool
	var written string
	previousModel, previousKey, previousWS := readModel(cur), managedImageKey(cur), managedWebSockets(cur)
	if model == "" {
		model = previousModel
	}
	imageKey := key
	if imageKey == "" {
		imageKey, e = keyring.Get(service, s.account())
		if e != nil || !validKey(imageKey) {
			return errors.New("未能读取已保存的密钥，请重新填写。")
		}
	}
	if model != previousModel || imageKey != previousKey || !previousWS {
		if !modelPattern.MatchString(model) {
			return unsafeConfig
		}
		next, e := configure(base, s.helper(), model, imageKey)
		if e != nil {
			return e
		}
		prev, e := configureWithWebSockets(old, s.helper(), previousModel, previousKey, previousWS)
		if e != nil {
			return e
		}
		canonical, e := configure(old, s.helper(), model, imageKey)
		if e != nil {
			return e
		}
		a.After, a.Pending = hash(prev), hash(canonical)
		written = hash(next)
		b, _ := json.Marshal(a)
		if atomic(s.state(), b, 0600) != nil {
			return diskErr
		}
		now, e := read(s.config())
		if e != nil || !bytes.Equal(now, cur) || atomic(s.config(), next, 0600) != nil {
			_ = atomic(s.state(), r, 0600)
			return diskErr
		}
		changed = true
	}
	if key != "" && keyring.Set(service, s.account(), key) != nil {
		if changed {
			now, e := read(s.config())
			if e != nil || hash(now) != written || atomic(s.config(), cur, 0600) != nil {
				return diskErr
			}
			_ = atomic(s.state(), r, 0600)
		}
		return errors.New("无法保存密钥，请检查系统凭据库。")
	}
	if changed {
		a.After, a.Pending = a.Pending, ""
		b, _ := json.Marshal(a)
		// 写入最终记录失败时，双摘要记录仍然有效。
		_ = atomic(s.state(), b, 0600)
	}
	return nil
}
