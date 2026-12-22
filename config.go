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

// Use value offsets only. Keep comments, key order, multiline strings and unrelated tables intact.
func configure(src []byte, helper, model string) ([]byte, error) {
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
	table, e := toml.Marshal(map[string]any{"name": "人民的AI", "base_url": endpoint, "requires_openai_auth": false, "wire_api": "responses", "supports_websockets": false})
	if e != nil {
		return nil, unsafeConfig
	}
	auth, e := toml.Marshal(map[string]any{"command": helper, "args": []string{"--provider-auth"}, "timeout_ms": 30000})
	if e != nil {
		return nil, unsafeConfig
	}
	out := []byte(fmt.Sprintf("%s%s\n[model_providers.%s]\n%s\n[model_providers.%s.auth]\n%s", top, b, provider, table, provider, auth))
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
}

func (s settings) backup() string  { return filepath.Join(s.Data, "original.bak") }
func (s settings) account() string { return hash([]byte(s.Dir)) }
func (s settings) apply(key, model string) error {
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
	next, e := configure(old, s.helper(), model)
	if e != nil {
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return diskErr
	}
	bin, e := os.ReadFile(exe)
	if e != nil {
		return diskErr
	}
	if e = atomic(s.helper(), bin, 0700); e != nil {
		return e
	}
	if e = atomic(s.backup(), old, 0600); e != nil {
		return e
	}
	rec, _ := json.Marshal(snapshot{hash(old), hash(next), old == nil})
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
	if hash(cur) == a.After {
		if a.Missing {
			e = os.Remove(s.config())
		} else {
			e = atomic(s.config(), old, 0600)
		}
		if e != nil {
			return diskErr
		}
	} else if hash(cur) != a.Before {
		return errors.New("配置已被其他程序修改。为保留修改，请对照原配置备份手动合并。")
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

// 更换密钥时保留第一次接入前的备份，外部修改会中止更新。
func (s settings) importKey(key string) error {
	if !validKey(key) {
		return unsafeConfig
	}
	if _, e := os.Stat(s.state()); os.IsNotExist(e) {
		model := "gpt-6.3-astra"
		b, e := read(s.config())
		if e != nil {
			return e
		}
		var doc struct{ Model string }
		if toml.Unmarshal(bytes.TrimPrefix(b, []byte{239, 187, 191}), &doc) == nil && modelPattern.MatchString(doc.Model) {
			model = doc.Model
		}
		return s.apply(key, model)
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
	if e != nil || hash(cur) != a.After {
		return errors.New("其他程序已修改配置，为保护你的设置，已停止更换密钥。")
	}
	if keyring.Set(service, s.account(), key) != nil {
		return errors.New("无法保存密钥，请检查系统凭据库。")
	}
	return nil
}
