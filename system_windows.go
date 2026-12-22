package main

import (
	"fmt"
	web "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func quiet(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func install() error {
	dir, e := os.UserCacheDir()
	if e != nil {
		return diskErr
	}
	dir = filepath.Join(dir, "Programs", "PeopleAI")
	if os.MkdirAll(dir, 0700) != nil {
		return diskErr
	}
	dst := filepath.Join(dir, "PeopleAI.exe")
	src, e := os.Executable()
	if e != nil {
		return diskErr
	}
	if src != dst {
		bin, e := os.ReadFile(src)
		if e != nil {
			return diskErr
		}
		if atomic(dst, bin, 0700) != nil {
			return diskErr
		}
	}
	const root = `Software\Classes\peopleai`
	k, _, e := registry.CreateKey(registry.CURRENT_USER, root, registry.SET_VALUE|registry.CREATE_SUB_KEY)
	if e != nil {
		return diskErr
	}
	defer k.Close()
	if k.SetStringValue("", "URL:人民的AI") != nil || k.SetStringValue("URL Protocol", "") != nil {
		return diskErr
	}
	cmd, _, e := registry.CreateKey(k, `shell\open\command`, registry.SET_VALUE)
	if e != nil {
		return diskErr
	}
	defer cmd.Close()
	return cmd.SetStringValue("", `"`+dst+`" --configure "%1"`)
}
func launchURL() string {
	if len(os.Args) == 3 && os.Args[1] == "--configure" {
		return os.Args[2]
	}
	return ""
}
func desktop(u string) {
	dir, _ := os.UserCacheDir()
	w := web.NewWithOptions(web.WebViewOptions{AutoFocus: true, DataPath: filepath.Join(dir, "PeopleAI", "View"), WindowOptions: web.WindowOptions{Title: "人民的AI", Width: 620, Height: 700, Center: true}})
	if w == nil {
		windows.MessageBox(0, windows.StringToUTF16Ptr("无法启动窗口，请检查系统网页运行环境。"), windows.StringToUTF16Ptr("人民的AI"), 0)
		return
	}
	defer w.Destroy()
	if startupError == "" {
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
							dll.NewProc("ShowWindow").Call(hw, 9)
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
	if !launchPattern.MatchString(raw) {
		return false
	}
	return atomic(signalPath(), []byte(raw), 0600) == nil
}
func installed() bool {
	k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\peopleai\shell\open\command`, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer k.Close()
	v, _, e := k.GetStringValue("")
	dir, _ := os.UserCacheDir()
	dst := filepath.Join(dir, "Programs", "PeopleAI", "PeopleAI.exe")
	_, statErr := os.Stat(dst)
	return e == nil && statErr == nil && v == fmt.Sprintf(`"%s" --configure "%%1"`, dst)
}
