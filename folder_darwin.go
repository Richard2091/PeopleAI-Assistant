package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func displayFolder(path string) string { return filepath.Dir(path) }
func locationFile(home string) string {
	return filepath.Join(home, "Library", "Application Support", "PeopleAI", "location")
}
func savedBundle(home string) string {
	data, e := os.ReadFile(locationFile(home))
	path := string(data)
	if e == nil && filepath.IsAbs(path) && filepath.Clean(path) == path && filepath.Base(path) == "人民的AI.app" {
		if _, e = os.Lstat(path); !os.IsNotExist(e) {
			return path
		}
	}
	return filepath.Join(home, "Applications", "人民的AI.app")
}
func registerDestination(home, dst string) error {
	if e := registerBundle(dst); e != nil {
		return e
	}
	name := locationFile(home)
	if os.MkdirAll(filepath.Dir(name), 0700) != nil {
		return installErr
	}
	return atomic(name, []byte(dst), 0600)
}
func chooseDestination() (string, error) {
	out, e := exec.Command("/usr/bin/osascript", "-e", `try
 activate
 return POSIX path of (choose folder with prompt "请选择人民的AI安装目录")
 on error number -128
 return ""
 end try`).Output()
	if e != nil {
		return "", errors.New("无法打开文件夹选择窗口，请重试。")
	}
	dir := strings.TrimSuffix(string(out), "\n")
	if dir == "" {
		return "", nil
	}
	return selectedFolder(dir)
}
func selectedFolder(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", installErr
	}
	dst := filepath.Join(dir, "人民的AI.app")
	if _, e := os.Lstat(dst); !os.IsNotExist(e) {
		return "", errors.New("此目录已有同名应用，请选择其他目录。")
	}
	return dst, nil
}
