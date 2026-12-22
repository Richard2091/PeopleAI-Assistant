package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// 临时键不在 Software\Classes 下，测试不会改变任何 URL 的实际关联。
func TestInstallWindows(t *testing.T) {
	hive := registry.CURRENT_USER
	name := fmt.Sprintf("Software\\PeopleAI-Test-%d-%d", os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		for _, sub := range []string{"\\shell\\open\\command", "\\shell\\open", "\\shell", ""} {
			if err := registry.DeleteKey(hive, name+sub); err != nil && !errors.Is(err, registry.ErrNotExist) {
				t.Error(err)
			}
		}
	})
	dir := t.TempDir()
	src := filepath.Join(dir, "下载的测试助手.exe")
	dst := filepath.Join(dir, "安装 目录", "PeopleAI.exe")
	write := func(path, data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(data string) {
		t.Helper()
		if b, err := os.ReadFile(dst); err != nil || string(b) != data {
			t.Fatal("内容错误", err)
		}
		if ok, err := checkProtocol(hive, name, dst); err != nil || !ok {
			t.Fatal("关联未生效", err)
		}
	}
	write(src, "demo-v1")
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		t.Fatal(err)
	}
	write(dst, "foreign")
	if err := installWindows(src, dst, hive, name); err != conflictErr {
		t.Fatal("未拦截同名文件", err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "foreign" {
		t.Fatal("同名文件被改动")
	}
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{src, src, dst} {
		if err := installWindows(file, dst, hive, name); err != nil {
			t.Fatal(err)
		}
		check("demo-v1")
	}
	write(src, "demo-v2")
	if err := installWindows(src, dst, hive, name); err != nil {
		t.Fatal(err)
	}
	check("demo-v2")
	cmd, err := registry.OpenKey(hive, name+"\\"+commandKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer cmd.Close()
	if v, _, err := cmd.GetStringValue(""); err != nil || v != fmt.Sprintf("\"%s\" --configure \"%%1\"", dst) {
		t.Fatal("启动命令错误")
	}
	if cmd.SetStringValue("", "another-application") != nil {
		t.Fatal("设置测试关联失败")
	}
	write(src, "demo-v3")
	if err := installWindows(src, dst, hive, name); err != conflictErr {
		t.Fatal("未保留现有关联", err)
	}
	if v, _, _ := cmd.GetStringValue(""); v != "another-application" {
		t.Fatal("修改了其他程序关联")
	}
	if b, _ := os.ReadFile(dst); string(b) != "demo-v2" {
		t.Fatal("错误覆盖程序")
	}
}
