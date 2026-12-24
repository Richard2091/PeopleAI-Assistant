package main

import (
	"encoding/binary"
	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/journal"
	"github.com/syndtr/goleveldb/leveldb/storage"
	"path/filepath"
	"strings"
	"testing"
)

func TestZHReplay(t *testing.T) {
	for _, tc := range []struct {
		name         string
		last, second uint64
		ok           bool
	}{
		{"连续日志", 11, 11, true}, {"中间缺失", 12, 12, false}, {"日志过短", 12, 11, false}, {"序号重复", 11, 10, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := storage.NewMemStorage()
			write := func(fd storage.FileDesc, records ...[]byte) {
				f, e := st.Create(fd)
				if e != nil {
					t.Fatal(e)
				}
				w := journal.NewWriter(f)
				for _, b := range records {
					r, e := w.Next()
					if e != nil {
						t.Fatal(e)
					}
					if _, e = r.Write(b); e != nil {
						t.Fatal(e)
					}
				}
				if w.Close() != nil || f.Close() != nil {
					t.Fatal("写入失败")
				}
			}
			m := storage.FileDesc{Type: storage.TypeManifest, Num: 1}
			cmp := "leveldb.BytewiseComparator"
			meta := append([]byte{1, byte(len(cmp))}, cmp...)
			write(m, append(meta, 2, 2, 3, 3, 4, byte(tc.last)))
			if e := st.SetMeta(m); e != nil {
				t.Fatal(e)
			}
			batch := func(seq uint64, k string) []byte {
				var b leveldb.Batch
				b.Put([]byte(k), []byte("保留"))
				header := binary.LittleEndian.AppendUint64(nil, seq)
				return append(binary.LittleEndian.AppendUint32(header, 1), b.Dump()...)
			}
			write(storage.FileDesc{Type: storage.TypeJournal, Num: 2}, batch(10, "a"), batch(tc.second, "b"))
			db, e := openLanguageDB(st)
			if !tc.ok {
				if e != unreadableDB {
					t.Fatal("未阻止异常日志", e)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if updateLanguage(db) != nil || db.Close() != nil {
				t.Fatal("写入失败")
			}
			db, e = openLanguageDB(st)
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			for _, k := range []string{"a", "b"} {
				if v, e := db.Get([]byte(k), nil); e != nil || string(v) != "保留" {
					t.Fatal("原日志记录丢失", k)
				}
			}
			var id string
			if readZH(db, stable, &id) != nil || id == "" {
				t.Fatal("语言记录未保存")
			}
		})
	}
}

func TestZHPartial(t *testing.T) {
	bad, good := filepath.Join(t.TempDir(), "bad"), filepath.Join(t.TempDir(), "good")
	db := testDB(t, bad)
	if e := db.Put([]byte(origin+stable), []byte{1, '{'}, nil); e != nil {
		t.Fatal(e)
	}
	db.Close()
	db = testDB(t, good)
	b := new(leveldb.Batch)
	if putZH(b, evaluations+"42", zhObject{"data": zhObject{"保留": true}}) != nil || db.Write(b, nil) != nil {
		t.Fatal("准备失败")
	}
	db.Close()
	_, e := localizeDirs([]string{bad, good})
	if e == nil || !strings.Contains(e.Error(), "1/2") || !strings.Contains(e.Error(), "目录 2：已写入") || strings.Count(e.Error(), "备份位置") != 2 {
		t.Fatal(e)
	}
	db = testDB(t, good)
	var row zhObject
	if readZH(db, evaluations+"42", &row) != nil {
		t.Fatal("读取失败")
	}
	obj, ok := row["data"].(zhObject)
	if !ok || obj["保留"] != true || obj["layer_configs"] == nil {
		t.Fatal("对象格式未保留")
	}
}
