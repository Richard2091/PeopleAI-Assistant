package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var hashes = map[string]string{
	"windows-amd64": "bb4b8a8b8135b0879c6b5fed501793b6b2931b44c56dcf0767d9261cc96deb0d",
	"windows-arm64": "d9e61acd770f355349922f073910e7768afc53ed42a74fe2982c55749e36ca61",
	"darwin-arm64":  "7e12713cffac6cc5e84e80d9587b9404428b4f5a261047a4e2c9b97632d6af8e",
	"darwin-amd64":  "f84a862ef55ffdc0d092a6cb89af7ef991f138aabd86b7175d2ce0e18d8a9530",
}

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
func pluginName() string {
	n := "codex-offline-zh-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	return n
}
func verified(path string) bool {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 32<<20 {
		return false
	}
	data, e := os.ReadFile(path)
	return e == nil && hash(data) == hashes[runtime.GOOS+"-"+runtime.GOARCH]
}
func (s settings) plugin() (string, error) {
	path := filepath.Join(s.Data, pluginName())
	if verified(path) {
		return path, nil
	}
	if os.MkdirAll(s.Data, 0700) != nil {
		return "", diskErr
	}
	var data []byte
	if exe, e := os.Executable(); e == nil {
		local := filepath.Join(filepath.Dir(exe), pluginName())
		if verified(local) {
			data, _ = os.ReadFile(local)
		}
	}
	if data == nil {
		cl := http.Client{Timeout: 90 * time.Second}
		resp, e := cl.Get("https://github.com/fengfengzhidao/codex-offline-zh/releases/download/v0.2.0/" + pluginName())
		fail := errors.New("下载失败，请检查网络或按说明放入离线组件。")
		if e != nil {
			return "", fail
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return "", fail
		}
		data, e = io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if e != nil {
			return "", fail
		}
	}
	if hash(data) != hashes[runtime.GOOS+"-"+runtime.GOARCH] {
		return "", errors.New("中文组件校验失败，已停止。")
	}
	return path, atomic(path, data, 0700)
}
func runZH(path, dir string) error {
	if !verified(path) {
		return errors.New("组件校验失败。")
	}
	home, e := os.MkdirTemp("", "peopleai-zh-*")
	if e != nil {
		return diskErr
	}
	defer os.RemoveAll(home)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--manual", "--no-pause", "--db", dir)
	cmd.Dir = home
	// Explicit cache path and empty home keep account files outside plugin discovery.
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "TEMP=" + home, "TMP=" + home, "TMPDIR=" + home}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	quiet(cmd)
	if cmd.Run() != nil {
		return errors.New("中文组件未完成，请彻底退出客户端，再检查缓存目录权限。")
	}
	return nil
}
func (s settings) localize() (string, error) {
	dirs := caches()
	if len(dirs) == 0 {
		return "", errors.New("未检测到缓存。请先启动一次客户端，再从托盘或菜单彻底退出。")
	}
	path, e := s.plugin()
	if e != nil {
		return "", e
	}
	var done []string
	for _, d := range dirs {
		if e = runZH(path, d); e != nil {
			return "", fmt.Errorf("已完成 %d 个目录。%w", len(done), e)
		}
		done = append(done, d)
	}
	return "已备份并处理以下缓存，请重启客户端并检查界面语言。\n" + strings.Join(done, "\n"), nil
}
