package main

import (
	"encoding/json"
	"errors"
	"github.com/syndtr/goleveldb/leveldb"
	"os"
	"path/filepath"
	"testing"
)

func testDB(t *testing.T, dir string) *leveldb.DB {
	t.Helper()
	db, e := leveldb.OpenFile(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
func TestZHOffline(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "leveldb")
	db := testDB(t, dir)
	if _, e := localizeDir(dir); e != busyCache {
		t.Fatalf("未阻止并发写入 %v", e)
	}
	const id = "12345678-1234-4234-8234-123456789abc"
	b := new(leveldb.Batch)
	const previous = evaluations + "123"
	for k, v := range map[string]any{stable: id, modified: zhObject{evaluations + "567": 1}, previous: zhObject{"data": `{"layer_configs":{"72216192":{"value":{"原值":"中文"}}},"time":2}`, "other": json.Number("9007199254740993")}} {
		if e := putZH(b, k, v); e != nil {
			t.Fatal(e)
		}
	}
	if e := db.Write(b, nil); e != nil {
		t.Fatal(e)
	}
	db.Close()
	backup, e := localizeDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	saved := testDB(t, backup)
	var original zhObject
	if readZH(saved, previous, &original) != nil || original["data"] != `{"layer_configs":{"72216192":{"value":{"原值":"中文"}}},"time":2}` {
		t.Fatal("备份内容不一致")
	}
	if _, e = localizeDir(dir); e != nil {
		t.Fatal(e)
	}
	db = testDB(t, dir)
	for _, suffix := range []string{"123", "567", "3586792486", "1138947238"} {
		var r, p zhObject
		if readZH(db, evaluations+suffix, &r) != nil || r == nil || parseZH(r["data"].(string), &p) != nil {
			t.Fatal(suffix)
		}
		for _, layer := range []string{"72216192", "4269166702"} {
			v := p["layer_configs"].(zhObject)[layer].(zhObject)["value"].(zhObject)
			if v["enable_i18n"] != true || v["locale_source"] != "SYSTEM" {
				t.Fatal(v)
			}
			if suffix == "123" && layer == "72216192" && (v["原值"] != "中文" || r["other"] != json.Number("9007199254740993")) {
				t.Fatal("已有字段被改动")
			}
		}
	}
}
func TestZHFirstRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "leveldb")
	testDB(t, dir).Close()
	if _, e := localizeDir(dir); e != nil {
		t.Fatal(e)
	}
	db := testDB(t, dir)
	var id string
	if readZH(db, stable, &id) != nil || len(id) != 36 {
		t.Fatal("设备标识异常")
	}
}
func TestZHInvalid(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "leveldb")
	db := testDB(t, dir)
	key := []byte(origin + evaluations + "123")
	if e := db.Put(key, []byte{1, 123}, nil); e != nil {
		t.Fatal(e)
	}
	db.Close()
	if _, e := localizeDir(dir); !errors.Is(e, invalidCache) {
		t.Fatal(e)
	}
	db = testDB(t, dir)
	if _, e := db.Get([]byte(origin+stable), nil); e != leveldb.ErrNotFound {
		t.Fatal("错误时发生部分写入")
	}
	if raw, e := db.Get(key, nil); e != nil || string(raw) != "\x01{" {
		t.Fatal("原记录被改动")
	}
	if matches, _ := filepath.Glob(dir + ".bak.*"); len(matches) != 1 {
		t.Fatal("缺少备份")
	}
	if _, e := os.Stat(dir); e != nil {
		t.Fatal(e)
	}
}

func TestZHDeviceIDFormats(t *testing.T) {
	const id = "12345678-1234-4234-8234-123456789abc"
	for _, raw := range []string{id, "null", "12345678-1234-4234-8234-123456789abz"} {
		t.Run(raw, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "leveldb")
			db := testDB(t, dir)
			key := []byte(origin + stable)
			if e := db.Put(key, []byte("\x01"+raw), nil); e != nil {
				t.Fatal(e)
			}
			db.Close()
			before, e := os.ReadFile(filepath.Join(dir, "CURRENT"))
			if e != nil {
				t.Fatal(e)
			}
			_, e = localizeDir(dir)
			if raw == id {
				if e != nil {
					t.Fatal(e)
				}
			} else {
				if !errors.Is(e, invalidCache) {
					t.Fatal(e)
				}
				after, e := os.ReadFile(filepath.Join(dir, "CURRENT"))
				if e != nil || string(before) != string(after) {
					t.Fatal("只读检查失败时更换了清单")
				}
			}
			db = testDB(t, dir)
			if got, e := db.Get(key, nil); e != nil || string(got) != "\x01"+raw {
				t.Fatal("设备标识被改写")
			}
			_, e = db.Get([]byte(origin+evaluationName(id, "")), nil)
			if raw == id && e != nil || raw != id && e != leveldb.ErrNotFound {
				t.Fatal("语言记录异常", e)
			}
		})
	}
}
