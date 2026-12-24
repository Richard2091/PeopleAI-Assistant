package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopBinding(t *testing.T) {
	dir := t.TempDir()
	d := Desktop{s: settings{Dir: dir, Data: filepath.Join(dir, "data")}}
	if boot, e := d.Call("boot", "", "", "", false); e != nil || boot["setup"] != false || boot["version"] != version {
		t.Fatal(boot, e)
	}
	if res, e := d.Call("install", "", "", "", false); e != nil || res["error"] != true {
		t.Fatal(res, e)
	}
	if res, e := d.Call("licenses", "", "", "", false); e != nil || res["text"] == "" {
		t.Fatal("许可缺失")
	}
	const sample = "sk-synthetic-test-only-1234"
	if !incoming.launch("peopleai://configure/" + strings.Repeat("d", 64)) {
		t.Fatal("启动失败")
	}
	incoming.Lock()
	incoming.key = sample
	incoming.Unlock()
	st, e := d.Call("status", "", "", "", false)
	raw, _ := json.Marshal(st)
	if e != nil || st["suffix"] != "1234" || strings.Contains(string(raw), sample) {
		t.Fatal("密钥显示错误")
	}
	d.Call("cancel", "", "", st["id"].(string), false)
	if _, id := incoming.status(); id != "" {
		t.Fatal("取消无效")
	}
	if _, e = os.Stat(d.s.config()); !os.IsNotExist(e) {
		t.Fatal("未确认时写入配置")
	}
}
func TestSetupBinding(t *testing.T) {
	target := filepath.Join(t.TempDir(), "用户选择", "PeopleAI.exe")
	p := installer{path: "default", pick: func() (string, error) { return target, nil }}
	d := Desktop{setup: &p}
	if _, e := d.Call("apply", "sample", "demo", "", false); e == nil {
		t.Fatal("安装页不应提供配置操作")
	}
	if r, e := d.Call("choose", "", "", "", false); e != nil || r["path"] != filepath.Dir(target) {
		t.Fatal("未使用选择的目录")
	}
	p.pick = func() (string, error) { return "", nil }
	if _, e := d.Call("choose", "", "", "", false); e != nil || p.path != target {
		t.Fatal("取消选择时应保留原位置")
	}
}
