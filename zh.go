package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/syndtr/goleveldb/leveldb"

	"github.com/syndtr/goleveldb/leveldb/storage"
	"github.com/syndtr/goleveldb/leveldb/util"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

func caches() []string {
	var roots, dbs []string
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(dir) {
			matches, _ := filepath.Glob(filepath.Join(dir, "Packages", "OpenAI.Codex_*", "LocalCache", "Roaming", "Codex"))
			roots = append(roots, matches...)
		}
		if dir := os.Getenv("APPDATA"); filepath.IsAbs(dir) {
			roots = append(roots, filepath.Join(dir, "Codex"))
		}
	} else if h, e := os.UserHomeDir(); e == nil {
		roots = []string{filepath.Join(h, "Library", "Application Support", "Codex")}
	}
	for _, r := range roots {
		for _, root := range []string{r, filepath.Join(r, "web", "Codex", "Default")} {
			d := filepath.Join(root, "Local Storage", "leveldb")
			if f, e := os.Lstat(filepath.Join(d, "CURRENT")); e == nil && f.Mode().IsRegular() {
				dbs = append(dbs, d)
			}
		}
	}
	return dbs
}

const (
	origin      = "_app://-\x00\x01"
	evaluations = "statsig.cached.evaluations."
	modified    = "statsig.last_modified_time.evaluations"
	stable      = "statsig.stable_id.685440364"
)

var invalidCache = errors.New("无法识别语言缓存格式，请检查客户端版本。")
var busyCache = errors.New("无法锁定缓存，请彻底退出桌面客户端并检查目录权限。")

// Statsig 将标识串按 31 进制累加。固定后缀的乘数和余数已预先计算。
func evaluationName(id, user string) string {
	var h uint32
	for _, c := range utf16.Encode([]rune("uid:" + user + "|cids:source_surface_stable_id-" + id + ",stableID-" + id + "|")) {
		h = h*31 + uint32(c)
	}
	return evaluations + strconv.FormatUint(uint64(h*2369433985+685440364), 10)
}

type zhObject = map[string]any

func decodeZH(raw []byte, dst any) error {
	if len(raw) < 2 {
		return invalidCache
	}
	var s string
	switch raw[0] {
	case 1:
		var b strings.Builder
		for _, v := range raw[1:] {
			b.WriteRune(rune(v))
		}
		s = b.String()
	case 0:
		if len(raw)%2 == 0 {
			return invalidCache
		}
		units := make([]uint16, len(raw)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(raw[1+2*i:])
		}
		s = string(utf16.Decode(units))
	default:
		return invalidCache
	}
	return parseZH(s, dst)
}
func parseZH(s string, dst any) error {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return invalidCache
	}
	return nil
}
func putZH(batch *leveldb.Batch, name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return invalidCache
	}
	data := append([]byte{1}, b...)
	if bytes.IndexFunc(b, func(r rune) bool { return r > 127 }) >= 0 {
		data = []byte{0}
		for _, u := range utf16.Encode([]rune(string(b))) {
			data = binary.LittleEndian.AppendUint16(data, u)
		}
	}
	batch.Put([]byte(origin+name), data)
	return nil
}
func readZH(db *leveldb.DB, name string, dst any) error {
	b, e := db.Get([]byte(origin+name), nil)
	if e == leveldb.ErrNotFound {
		return nil
	}
	if e != nil {
		return invalidCache
	}
	return decodeZH(b, dst)
}
func zhChild(m zhObject, key string, defaults zhObject) (zhObject, error) {
	v, exists := m[key]
	if !exists {
		m[key] = defaults
		return defaults, nil
	}
	obj, ok := v.(zhObject)
	if !ok {
		return nil, invalidCache
	}
	return obj, nil
}

func enableLanguage(record zhObject, id string, now int64) error {
	payload := zhObject{"hash_used": "djb2", "feature_gates": zhObject{}, "dynamic_configs": zhObject{}, "sdkParams": zhObject{}, "generator": "PeopleAI"}
	objectData := false
	if value, exists := record["data"]; exists {
		switch data := value.(type) {
		case string:
			payload = nil
			if parseZH(data, &payload) != nil || payload == nil {
				return invalidCache
			}
		case zhObject:
			payload, objectData = data, true
		default:
			return invalidCache
		}
	}
	layers, e := zhChild(payload, "layer_configs", zhObject{})
	if e != nil {
		return e
	}
	for _, key := range []string{"72216192", "4269166702"} {
		layer, e := zhChild(layers, key, zhObject{"name": key, "group": "local", "rule_id": "local", "is_device_based": false, "secondary_exposures": []any{}, "undelegated_secondary_exposures": []any{}})
		if e != nil {
			return e
		}
		values, e := zhChild(layer, "value", zhObject{})
		if e != nil {
			return e
		}
		values["enable_i18n"] = true
		values["locale_source"] = "SYSTEM"
	}
	payload["time"], payload["has_updates"] = now, true
	if !objectData {
		data, e := json.Marshal(payload)
		if e != nil {
			return invalidCache
		}
		record["data"] = string(data)
	}
	record["receivedAt"], record["source"] = now, "Network"
	if record["stableID"] == nil {
		record["stableID"] = id
	}
	if _, ok := record["fullUserHash"]; !ok {
		record["fullUserHash"] = nil
	}
	return nil
}

var bareDeviceID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func prepareLanguage(db *leveldb.DB, batch *leveldb.Batch) error {
	var id string
	raw, err := db.Get([]byte(origin+stable), nil)
	switch {
	case err == leveldb.ErrNotFound:
	case err != nil:
		return unreadableDB
	case len(raw) == 37 && raw[0] == 1 && bareDeviceID.Match(raw[1:]):
		id = string(raw[1:])
	case decodeZH(raw, &id) != nil || id == "":
		return fmt.Errorf("设备标识：%w", invalidCache)
	}
	if id == "" {
		var b [16]byte
		rand.Read(b[:])
		b[6] = b[6]&15 | 64
		b[8] = b[8]&63 | 128
		id = fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
		if e := putZH(batch, stable, id); e != nil {
			return e
		}
	}
	times := zhObject{}
	if readZH(db, modified, &times) != nil || times == nil {
		return fmt.Errorf("时间索引：%w", invalidCache)
	}
	names := map[string]bool{evaluationName(id, ""): true, evaluationName(id, "ua-"+id): true}
	for k := range times {
		if strings.HasPrefix(k, evaluations) {
			names[k] = true
		}
	}
	it := db.NewIterator(util.BytesPrefix([]byte(origin+evaluations)), nil)
	for it.Next() {
		names[string(it.Key()[len(origin):])] = true
	}
	it.Release()
	if it.Error() != nil {
		return invalidCache
	}
	now := time.Now().UnixMilli()
	for name := range names {
		row := zhObject{}
		if readZH(db, name, &row) != nil || row == nil {
			return fmt.Errorf("账号记录：%w", invalidCache)
		}
		if e := enableLanguage(row, id, now); e != nil {
			return fmt.Errorf("语言设置：%w", e)
		}
		if e := putZH(batch, name, row); e != nil {
			return e
		}
		times[name] = now
	}
	if e := putZH(batch, modified, times); e != nil {
		return e
	}
	return nil
}

func backupLanguage(dir string, entries []os.DirEntry) (string, error) {
	tmp, e := os.MkdirTemp(filepath.Dir(dir), ".peopleai-backup-")
	if e != nil {
		return "", diskErr
	}
	defer os.RemoveAll(tmp)
	for _, entry := range entries {
		if entry.Name() == "LOCK" {
			continue
		}
		if copyCacheFile(filepath.Join(dir, entry.Name()), filepath.Join(tmp, entry.Name())) != nil {
			return "", diskErr
		}
	}
	dst := dir + ".bak." + time.Now().Format("20060102-150405.000000000")
	if os.Rename(tmp, dst) != nil {
		return "", diskErr
	}
	return dst, nil
}
func copyCacheFile(src, dst string) error {
	in, e := os.Open(src)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = io.Copy(out, in)
	return errors.Join(e, out.Sync(), out.Close())
}
func localizeDir(dir string) (string, error) {
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() {
		return "", invalidCache
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return "", diskErr
	}
	for _, f := range entries {
		if !f.Type().IsRegular() {
			return "", invalidCache
		}
	}
	st, e := storage.OpenFile(dir, false)
	if e != nil {
		return "", busyCache
	}
	defer st.Close()
	unlock, e := lockChromium(dir)
	if e != nil {
		return "", busyCache
	}
	defer unlock()
	entries, e = os.ReadDir(dir)
	if e != nil {
		return "", diskErr
	}
	for _, f := range entries {
		if !f.Type().IsRegular() {
			return "", invalidCache
		}
	}
	backup, e := backupLanguage(dir, entries)
	if e != nil {
		return "", e
	}
	return backup, writeLanguage(st)
}
func (s settings) localize() (string, error) {
	return localizeDirs(caches())
}

func localizeDirs(dirs []string) (string, error) {
	if len(dirs) == 0 {
		return "", errors.New("未检测到缓存。请先启动一次桌面客户端，再彻底退出。")
	}
	var results []string
	done := 0
	for i, d := range dirs {
		path, e := localizeDir(d)
		status := "已写入"
		if e != nil {
			status = e.Error()
		} else {
			done++
		}
		line := fmt.Sprintf("目录 %d：%s", i+1, status)
		if path != "" {
			line += "\n备份位置：" + path
		} else {
			line += "\n" + d
		}
		results = append(results, line)
	}
	msg := fmt.Sprintf("已完成 %d/%d 个目录。", done, len(dirs))
	if done > 0 {
		msg += "请重新打开客户端。如仍显示英文，请在语言设置中选择简体中文。"
	}
	msg += "\n" + strings.Join(results, "\n")
	if done != len(dirs) {
		return "", errors.New(msg)
	}
	return msg, nil
}
