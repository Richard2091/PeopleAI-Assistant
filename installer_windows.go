package main

import (
	"bytes"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"strings"
	"unsafe"
)

func showProblem(e error) { notice(e.Error(), windows.MB_ICONERROR) }
func claimInstaller() (func(), bool) {
	h, e := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr("Local\\PeopleAI.Setup"))
	release := func() {
		if h != 0 {
			windows.CloseHandle(h)
		}
	}
	if e != nil {
		release()
		return nil, false
	}
	return release, true
}
func fileVersion(path string) (string, error) {
	n, e := windows.GetFileVersionInfoSize(path, nil)
	if e != nil || n == 0 || n > 1<<20 {
		return "", conflictErr
	}
	data := make([]byte, n)
	if windows.GetFileVersionInfo(path, 0, n, unsafe.Pointer(&data[0])) != nil {
		return "", conflictErr
	}
	var info *windows.VS_FIXEDFILEINFO
	if windows.VerQueryValue(unsafe.Pointer(&data[0]), "\\", unsafe.Pointer(&info), &n) != nil || n < uint32(unsafe.Sizeof(*info)) || info.Signature != 0xfeef04bd {
		return "", conflictErr
	}
	return fmt.Sprintf("%d.%d.%d", info.FileVersionMS>>16, info.FileVersionMS&65535, info.FileVersionLS>>16), nil
}
func (r registration) existingVersion() (string, error) {
	f, e := os.Lstat(r.exe)
	if os.IsNotExist(e) {
		return "", nil
	}
	if e != nil || !f.Mode().IsRegular() {
		return "", conflictErr
	}
	ok, e := checkProtocol(r.hive, r.protocol, r.exe)
	if e != nil || !ok {
		return "", conflictErr
	}
	return fileVersion(r.exe)
}
func planInstall() (*installer, error) {
	r, e := localRegistration()
	if e != nil {
		return nil, e
	}
	src, e := os.Executable()
	if e != nil {
		return nil, installErr
	}
	if strings.EqualFold(src, r.exe) {
		return nil, nil
	}
	prev, e := r.existingVersion()
	if e != nil {
		return nil, e
	}
	if prev != "" {
		if e := validateUpgrade(src, r.exe); e != nil {
			return nil, e
		}
	}
	return &installer{path: r.exe, previous: prev}, nil
}
func registerInstalled() error {
	r, e := localRegistration()
	if e != nil {
		return e
	}
	if currentMatches(r.exe) {
		if v, e := r.existingVersion(); e == nil && v == version {
			return nil
		}
	}
	return installAt("")
}
func openInstalled(path string) error {
	r, e := localRegistration()
	if e != nil || !strings.EqualFold(path, r.exe) {
		return conflictErr
	}
	if v, e := r.existingVersion(); e != nil || v != version {
		return conflictErr
	}
	cmd := exec.Command(path)
	if cmd.Start() != nil {
		return installErr
	}
	return cmd.Process.Release()
}
func validateUpgrade(src, dst string) error {
	v, e := fileVersion(dst)
	if e != nil {
		return e
	}
	cmp, e := compareVersion(v)
	if e != nil || cmp > 0 {
		return fmt.Errorf("已安装 %s，不能用旧版覆盖。请从开始菜单打开已安装的助手。", v)
	}
	if cmp == 0 {
		a, e := os.ReadFile(src)
		if e != nil {
			return installErr
		}
		b, e := os.ReadFile(dst)
		if e != nil || !bytes.Equal(a, b) {
			return conflictErr
		}
	}
	return nil
}

type windowSearch struct {
	title string
	hwnd  uintptr
	pid   uint32
}

var searchWindow = windows.NewCallback(func(h uintptr, param unsafe.Pointer) uintptr {
	s := (*windowSearch)(param)
	var title [64]uint16
	frameUser.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&title[0])), 64)
	if windows.UTF16ToString(title[:]) != s.title {
		return 1
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
	if pid == uint32(os.Getpid()) {
		return 1
	}
	proc, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return 1
	}
	defer windows.CloseHandle(proc)
	var buf [1024]uint16
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) != nil {
		return 1
	}
	path := windows.UTF16ToString(buf[:n])
	if _, e = fileVersion(path); e != nil {
		return 1
	}
	s.hwnd, s.pid = h, pid
	return 0
})

func findAssistant(title string) windowSearch {
	s := windowSearch{title: title}
	windows.EnumWindows(searchWindow, unsafe.Pointer(&s))
	return s
}
func legacyRunning() bool { return findAssistant(appName).hwnd != 0 }
func (s windowSearch) focus() bool {
	if s.hwnd == 0 {
		return false
	}
	if mini, _, _ := frameUser.NewProc("IsIconic").Call(s.hwnd); mini != 0 {
		frameUser.NewProc("ShowWindowAsync").Call(s.hwnd, 9)
	}
	frameUser.NewProc("SetForegroundWindow").Call(s.hwnd)
	return true
}
func focusSetup() { findAssistant("安装人民的AI").focus() }

func currentMatches(path string) bool {
	r, e := localRegistration()
	if e != nil || r.exe != path {
		return false
	}
	ok, e := r.ownsUninstall()
	if !ok || e != nil {
		return false
	}
	key, e := registry.OpenKey(r.hive, r.uninstall, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer key.Close()
	if value, _, e := key.GetStringValue("DisplayVersion"); e != nil || value != version {
		return false
	}
	linked, e := r.menu(false)
	return e == nil && linked
}

var frameUser = windows.NewLazySystemDLL("user32.dll")
