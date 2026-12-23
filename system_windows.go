package main

import (
	"bytes"
	"errors"
	web "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func quiet(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func installAt(target string) error {
	r, err := localRegistration()
	if err != nil {
		return installErr
	}
	if target != "" && !strings.EqualFold(target, r.exe) {
		if !validInstallDir(filepath.Dir(target)) || filepath.Base(target) != "PeopleAI.exe" {
			return conflictErr
		}
		if owned, e := r.ownsUninstall(); e != nil || owned {
			return conflictErr
		}
		if _, e := os.Lstat(r.exe); !os.IsNotExist(e) {
			return conflictErr
		}
		r.exe = target
	}
	src, err := os.Executable()
	if err != nil || strings.EqualFold(filepath.Base(src), "peopleai-helper.exe") {
		return installErr
	}
	// 检查系统合并后的协议关联，避免覆盖其他程序。
	if _, err := checkProtocol(registry.CLASSES_ROOT, "peopleai", r.exe); err != nil {
		return err
	}
	if !strings.EqualFold(src, r.exe) {
		prev, e := r.existingVersion()
		if e != nil {
			return e
		}
		if prev != "" {
			if e := validateUpgrade(src, r.exe); e != nil {
				return e
			}
		}
	}
	return r.install(src)
}

const commandKey = `shell\open\command`

func openCommand(dst string) string { return `"` + dst + `" --import "%1"` }

func checkProtocol(hive registry.Key, path, dst string) (bool, error) {
	root, err := registry.OpenKey(hive, path, registry.READ)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, installErr
	}
	defer root.Close()
	name, _, err := root.GetStringValue("")
	if err != nil || name != "URL:人民的AI" {
		return false, conflictErr
	}
	cmd, err := registry.OpenKey(root, commandKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, installErr
	}
	defer cmd.Close()
	v, _, err := cmd.GetStringValue("")
	if err != nil || (!strings.EqualFold(v, openCommand(dst)) && !strings.EqualFold(v, strings.Replace(openCommand(dst), " --import ", " --configure ", 1))) {
		return false, conflictErr
	}
	marker, _, err := root.GetStringValue("URL Protocol")
	return err == nil && marker == "", nil
}

func installWindows(src, dst string, hive registry.Key, path string) error {
	registered, err := checkProtocol(hive, path, dst)
	if err != nil {
		return err
	}
	dir := filepath.Dir(dst)
	if os.MkdirAll(dir, 0700) != nil {
		return installErr
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return installErr
	}
	source, err := os.Stat(src)
	if err != nil || !source.Mode().IsRegular() {
		return installErr
	}
	target, err := os.Lstat(dst)
	if err != nil && !os.IsNotExist(err) {
		return installErr
	}
	if target != nil && !target.Mode().IsRegular() {
		return conflictErr
	}
	if target == nil || !os.SameFile(source, target) {
		bin, err := os.ReadFile(src)
		if err != nil {
			return installErr
		}
		var same bool
		if target != nil && target.Size() == source.Size() {
			old, err := os.ReadFile(dst)
			same = err == nil && bytes.Equal(old, bin)
		}
		if !same {
			if target != nil && !registered {
				return conflictErr
			}
			if atomic(dst, bin, 0700) != nil {
				return installErr
			}
		}
	}

	root, _, err := registry.CreateKey(hive, path, registry.SET_VALUE|registry.CREATE_SUB_KEY)
	if err != nil {
		return installErr
	}
	defer root.Close()
	if root.SetStringValue("", "URL:人民的AI") != nil || root.SetStringValue("URL Protocol", "") != nil {
		return installErr
	}
	cmd, _, err := registry.CreateKey(root, commandKey, registry.SET_VALUE)
	if err != nil {
		return installErr
	}
	defer cmd.Close()
	if cmd.SetStringValue("", openCommand(dst)) != nil {
		return installErr
	}
	if ok, err := checkProtocol(hive, path, dst); err != nil || !ok {
		return installErr
	}
	return nil
}
func launchURL() string {
	if len(os.Args) == 3 && (os.Args[1] == "--import" || os.Args[1] == "--configure") {
		return os.Args[2]
	}
	return ""
}
func desktop(u string, setup bool) {
	title, profile := appName, "View"
	if setup {
		title, profile = "安装人民的AI", "Setup"
	}
	dir, _ := os.UserCacheDir()
	w := web.NewWithOptions(web.WebViewOptions{AutoFocus: true, DataPath: filepath.Join(dir, "PeopleAI", profile), WindowOptions: web.WindowOptions{Title: title, Width: 612, Height: 650, IconId: 1, Center: true}})
	if w == nil {
		windows.MessageBox(0, windows.StringToUTF16Ptr("无法启动窗口，请检查系统网页运行环境。"), windows.StringToUTF16Ptr("人民的AI"), 0)
		return
	}
	defer w.Destroy()
	setupFrame(w)
	if setup {
		installerOwner.Store(uintptr(w.Window()))
		defer installerOwner.Store(0)
		go func() { <-setupDone; w.Dispatch(func() { w.Terminate() }) }()
	} else if startupError == "" {
		done := make(chan struct{})
		defer close(done)
		go func() {
			for {
				select {
				case <-done:
					return
				case <-time.After(400 * time.Millisecond):
					f := signalPath()
					st, e := os.Lstat(f)
					if e != nil || !st.Mode().IsRegular() || st.Size() > 160 {
						continue
					}
					b, e := os.ReadFile(f)
					if e != nil {
						continue
					}
					os.Remove(f)
					if time.Since(st.ModTime()) < 10*time.Second && incoming.launch(string(b)) {
						w.Dispatch(func() {
							hw := uintptr(w.Window())
							dll := windows.NewLazySystemDLL("user32.dll")
							if minimized, _, _ := dll.NewProc("IsIconic").Call(hw); minimized != 0 {
								dll.NewProc("ShowWindow").Call(hw, 9)
							}
							dll.NewProc("SetForegroundWindow").Call(hw)
						})
					}
				}
			}
		}()
	}
	w.Navigate(u)
	w.Run()
}

func signalPath() string { d, _ := os.UserCacheDir(); return filepath.Join(d, "PeopleAI", "request") }
func forward(raw string) bool {
	if raw == "" {
		for i := 0; i < 20; i++ {
			if findAssistant(appName).focus() {
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		return false
	}
	if !launchPattern.MatchString(raw) {
		return false
	}
	return atomic(signalPath(), []byte(raw), 0600) == nil
}
