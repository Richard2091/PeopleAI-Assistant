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
	if v, _, err := cmd.GetStringValue(""); err != nil || v != fmt.Sprintf("\"%s\" --import \"%%1\"", dst) {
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

func TestMenuAndRemoval(t *testing.T) {
	dir := t.TempDir()
	base := fmt.Sprintf("Software\\PeopleAI-Test-%d-%d", os.Getpid(), time.Now().UnixNano())
	r := registration{filepath.Join(dir, "安装", "PeopleAI.exe"), filepath.Join(dir, "人民的AI.lnk"), registry.CURRENT_USER, base + "\\protocol", base + "\\uninstall"}
	t.Cleanup(func() {
		for _, key := range []string{r.protocol + "\\shell\\open\\command", r.protocol + "\\shell\\open", r.protocol + "\\shell", r.protocol, r.uninstall, base} {
			if err := registry.DeleteKey(r.hive, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
				t.Error(err)
			}
		}
	})
	src, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{src, r.exe} {
		if err = r.install(path); err != nil {
			t.Fatal("安装", err)
		}
		if ok, err := r.menu(false); !ok || err != nil {
			t.Fatal("快捷方式", err)
		}
		if ok, err := r.ownsUninstall(); !ok || err != nil {
			t.Fatal("卸载入口", err)
		}
	}
	if err = r.unregister(); err != nil {
		t.Fatal("卸载", err)
	}
	if _, err = os.Stat(r.shortcut); !os.IsNotExist(err) {
		t.Fatal("快捷方式没有清理")
	}
	if ok, err := checkProtocol(r.hive, r.protocol, r.exe); ok || err != nil {
		t.Fatal("协议没有清理", err)
	}
	if ok, err := r.ownsUninstall(); ok || err != nil {
		t.Fatal("卸载入口没有清理", err)
	}
	other := r
	other.exe = src
	if _, err = other.menu(true); err != nil {
		t.Fatal(err)
	}
	if err = r.install(src); err != conflictErr {
		t.Fatal("不能接管同名的其他快捷方式", err)
	}
}
func TestSetupMutex(t *testing.T) {
	release, ok := claimInstaller()
	if !ok {
		t.Skip("有安装任务正在运行")
	}
	defer release()
	if another, ok := claimInstaller(); ok {
		another()
		t.Fatal("重复安装")
	}
}
func TestUpgradeLegacy(t *testing.T) {
	dir := t.TempDir()
	base := fmt.Sprintf("Software\\PeopleAI-Test-%d-%d", os.Getpid(), time.Now().UnixNano())
	r := registration{filepath.Join(dir, "安装", "PeopleAI.exe"), filepath.Join(dir, "人民的AI.lnk"), registry.CURRENT_USER, base + "\\protocol", base + "\\uninstall"}
	src, _ := os.Executable()
	if e := r.install(src); e != nil {
		t.Fatal(e)
	}
	defer func() { r.unregister(); registry.DeleteKey(r.hive, base) }()
	key, e := registry.OpenKey(r.hive, r.protocol+"\\"+commandKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if e != nil {
		t.Fatal(e)
	}
	defer key.Close()
	old := fmt.Sprintf("\"%s\" --configure \"%%1\"", r.exe)
	if key.SetStringValue("", old) != nil {
		t.Fatal("写入旧协议失败")
	}
	if e := r.install(src); e != nil {
		t.Fatal(e)
	}
	if val, _, _ := key.GetStringValue(""); val != openCommand(r.exe) || val == old {
		t.Fatal("旧协议未迁移")
	}
}
func TestCustomInstallLocation(t *testing.T) {
	dir := t.TempDir()
	exe, e := windowsDestination(filepath.Join(dir, "中文 路径"))
	if e != nil || exe != filepath.Join(dir, "中文 路径", "PeopleAI", "PeopleAI.exe") {
		t.Fatal(exe, e)
	}
	if same, e := windowsDestination(filepath.Dir(exe)); e != nil || same != exe {
		t.Fatal("重复创建子目录")
	}
	for _, invalid := range []string{"relative", `\\server\share`} {
		if _, e := windowsDestination(invalid); e == nil {
			t.Fatal(invalid)
		}
	}
	base := fmt.Sprintf("Software\\PeopleAI-Test-%d-%d", os.Getpid(), time.Now().UnixNano())
	r := registration{exe, filepath.Join(dir, "人民的AI.lnk"), registry.CURRENT_USER, base + "\\protocol", base + "\\uninstall"}
	defer registry.DeleteKey(r.hive, base)
	src, _ := os.Executable()
	if e = r.install(src); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if ok, _ := r.ownsUninstall(); ok {
			r.unregister()
		}
	}()
	if _, e = windowsDestination(filepath.Dir(exe)); e == nil {
		t.Fatal("同名程序未拒绝")
	}
	baseRegistration := r
	baseRegistration.exe = filepath.Join(dir, "默认", "PeopleAI.exe")
	resolved, e := baseRegistration.resolveLocation()
	if e != nil || resolved.exe != exe {
		t.Fatal("未找到用户选择的位置", e)
	}
	if e = resolved.install(src); e != nil {
		t.Fatal(e)
	}
	if ok, e := resolved.menu(false); !ok || e != nil {
		t.Fatal("快捷方式错误")
	}
	if ok, e := checkProtocol(resolved.hive, resolved.protocol, exe); !ok || e != nil {
		t.Fatal("协议错误")
	}
	if e = resolved.unregister(); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(baseRegistration.exe); !os.IsNotExist(e) {
		t.Fatal("默认路径不应有副本")
	}
}
