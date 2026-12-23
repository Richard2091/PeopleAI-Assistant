package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const appName = "人民的AI"
const protocolPath = "Software\\Classes\\peopleai"
const uninstallPath = "Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\PeopleAI"

type registration struct {
	exe, shortcut       string
	hive                registry.Key
	protocol, uninstall string
}

func localRegistration() (registration, error) {
	dir, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(dir) {
		return registration{}, installErr
	}
	programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, windows.KF_FLAG_CREATE)
	if err != nil || !filepath.IsAbs(programs) {
		return registration{}, installErr
	}
	r := registration{filepath.Join(dir, "Programs", "PeopleAI", "PeopleAI.exe"), filepath.Join(programs, appName+".lnk"), registry.CURRENT_USER, protocolPath, uninstallPath}
	return r.resolveLocation()
}

func (r registration) resolveLocation() (registration, error) {
	k, e := registry.OpenKey(r.hive, r.uninstall, registry.QUERY_VALUE)
	if errors.Is(e, registry.ErrNotExist) {
		return r, nil
	}
	if e != nil {
		return r, installErr
	}
	defer k.Close()
	dir, _, e := k.GetStringValue("InstallLocation")
	if e != nil || !validInstallDir(dir) {
		return r, conflictErr
	}
	r.exe = filepath.Join(dir, "PeopleAI.exe")
	if ok, e := r.ownsUninstall(); e != nil || !ok {
		return r, conflictErr
	}
	return r, nil
}

func (r registration) uninstallCommand() string { return fmt.Sprintf("\"%s\" --uninstall", r.exe) }

// 仅管理固定名称并指向本程序的快捷方式，保留其他应用和用户自定义的入口。
func (r registration) menu(save bool) (bool, error) {
	st, err := os.Lstat(r.shortcut)
	if err != nil && !os.IsNotExist(err) {
		return false, installErr
	}
	if st == nil && !save {
		return false, nil
	}
	if st != nil && !st.Mode().IsRegular() {
		return false, conflictErr
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err = ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
	var status *ole.OleError
	if err != nil && (!errors.As(err, &status) || status.Code() != 1) {
		return false, installErr
	}
	defer ole.CoUninitialize()
	obj, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return false, installErr
	}
	defer obj.Release()
	shell, err := obj.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return false, installErr
	}
	defer shell.Release()
	v, err := oleutil.CallMethod(shell, "CreateShortcut", r.shortcut)
	if err != nil {
		return false, installErr
	}
	defer v.Clear()
	link := v.ToIDispatch()
	if link == nil {
		return false, installErr
	}
	if st != nil {
		target, err := oleutil.GetProperty(link, "TargetPath")
		if err != nil {
			return false, conflictErr
		}
		defer target.Clear()
		args, err := oleutil.GetProperty(link, "Arguments")
		if err != nil {
			return false, conflictErr
		}
		defer args.Clear()
		if !strings.EqualFold(target.ToString(), r.exe) || args.ToString() != "" {
			return false, conflictErr
		}
		if !save {
			return true, nil
		}
	}
	for prop, val := range map[string]string{"TargetPath": r.exe, "WorkingDirectory": filepath.Dir(r.exe), "Description": appName, "IconLocation": r.exe + ",0"} {
		if _, err = oleutil.PutProperty(link, prop, val); err != nil {
			return false, installErr
		}
	}
	if _, err = oleutil.CallMethod(link, "Save"); err != nil {
		return false, installErr
	}
	return true, nil
}

func (r registration) ownsUninstall() (bool, error) {
	key, err := registry.OpenKey(r.hive, r.uninstall, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, installErr
	}
	defer key.Close()
	cmd, _, err := key.GetStringValue("UninstallString")
	if err != nil || !strings.EqualFold(cmd, r.uninstallCommand()) {
		return false, conflictErr
	}
	return true, nil
}

func (r registration) install(src string) error {
	if _, err := r.ownsUninstall(); err != nil {
		return err
	}
	if _, err := r.menu(false); err != nil {
		return err
	}
	if err := installWindows(src, r.exe, r.hive, r.protocol); err != nil {
		return err
	}
	key, _, err := registry.CreateKey(r.hive, r.uninstall, registry.SET_VALUE)
	if err != nil {
		return installErr
	}
	defer key.Close()
	if key.SetStringValue("UninstallString", r.uninstallCommand()) != nil {
		return installErr
	}
	for name, value := range map[string]string{"DisplayName": appName, "DisplayIcon": r.exe + ",0", "DisplayVersion": version, "Publisher": appName, "InstallLocation": filepath.Dir(r.exe)} {
		if key.SetStringValue(name, value) != nil {
			return installErr
		}
	}
	if key.SetDWordValue("NoModify", 1) != nil || key.SetDWordValue("NoRepair", 1) != nil {
		return installErr
	}
	if st, err := os.Stat(r.exe); err == nil {
		_ = key.SetDWordValue("EstimatedSize", uint32((st.Size()+1023)/1024))
	}
	if _, err = r.menu(true); err != nil {
		return err
	}
	return nil
}

func (r registration) unregister() error {
	owned, err := r.ownsUninstall()
	if err != nil || !owned {
		return conflictErr
	}
	if linked, err := r.menu(false); err == nil && linked {
		if err = os.Remove(r.shortcut); err != nil {
			return installErr
		}
	} else if err != nil && err != conflictErr {
		return err
	}
	if ok, err := checkProtocol(r.hive, r.protocol, r.exe); err == nil && ok {
		for _, sub := range []string{"\\shell\\open\\command", "\\shell\\open", "\\shell", ""} {
			if err = registry.DeleteKey(r.hive, r.protocol+sub); err != nil && !errors.Is(err, registry.ErrNotExist) {
				return installErr
			}
		}
	} else if err != nil && err != conflictErr {
		return err
	}
	if registry.DeleteKey(r.hive, r.uninstall) != nil {
		return installErr
	}
	return nil
}

func notice(message string, flags uint32) int32 {
	result, _ := windows.MessageBox(0, windows.StringToUTF16Ptr(message), windows.StringToUTF16Ptr(appName), flags)
	return result
}

func (r registration) uninstallApp(s settings) error {
	src, err := os.Executable()
	if err != nil || !strings.EqualFold(src, r.exe) {
		return conflictErr
	}
	if owned, err := r.ownsUninstall(); err != nil || !owned {
		return conflictErr
	}
	guard, err := net.Listen("tcp4", bridgeAddr)
	if err != nil {
		return errors.New("请先退出正在运行的人民的AI，再重新卸载。")
	}
	defer guard.Close()
	_, err = os.Stat(s.state())
	configured := err == nil
	if !configured && !os.IsNotExist(err) {
		return diskErr
	}
	msg := "确定卸载人民的AI，并移除开始菜单和网页导入入口？"
	if configured {
		msg += "\n\n请先退出 ChatGPT。卸载时将恢复接入前的配置，并移除本助手保存的密钥。"
	}
	const idYes = 6
	if notice(msg, windows.MB_YESNO|windows.MB_DEFBUTTON2|windows.MB_ICONQUESTION) != idYes {
		return nil
	}
	if configured {
		if err := s.restore(); err != nil {
			return err
		}
	}
	if err := r.unregister(); err != nil {
		return err
	}
	return removeAfterExit(r.exe)
}

// 本进程退出后再移除已核对的可执行文件。目录不为空时保留，绝不递归删除。
func removeAfterExit(exe string) error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return installErr
	}
	bin, err := os.ReadFile(exe)
	if err != nil {
		return installErr
	}
	script := `
$ErrorActionPreference='Stop'
$exe=$env:PEOPLEAI_REMOVE_PATH
if (![IO.Path]::IsPathRooted($exe) -or [IO.Path]::GetFileName($exe) -ne 'PeopleAI.exe' -or [IO.Path]::GetFileName([IO.Path]::GetDirectoryName($exe)) -ne 'PeopleAI') {exit 1}
$p=$null
try {$p=[Diagnostics.Process]::GetProcessById([int]$env:PEOPLEAI_REMOVE_PID)} catch [ArgumentException] {}
if ($p -and !$p.WaitForExit(30000)) {exit 1}
$sha=[Security.Cryptography.SHA256]::Create()
try {$actual=[BitConverter]::ToString($sha.ComputeHash([IO.File]::ReadAllBytes($exe))).Replace('-','')} finally {$sha.Dispose()}
if ($actual -ne $env:PEOPLEAI_REMOVE_HASH) {exit 1}
[IO.File]::Delete($exe)
$dir=[IO.Path]::GetDirectoryName($exe)
if ([IO.Directory]::GetFileSystemEntries($dir).Length -eq 0) {[IO.Directory]::Delete($dir,$false)}
`
	cmd := exec.Command(filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "PEOPLEAI_REMOVE_PATH="+exe, "PEOPLEAI_REMOVE_PID="+strconv.Itoa(os.Getpid()), "PEOPLEAI_REMOVE_HASH="+hash(bin))
	quiet(cmd)
	if cmd.Start() != nil {
		return installErr
	}
	return cmd.Process.Release()
}

func manage(s settings) (bool, error) {
	if len(os.Args) != 2 {
		return false, nil
	}
	switch os.Args[1] {

	case "--uninstall":
		r, err := localRegistration()
		if err == nil {
			err = r.uninstallApp(s)
		}
		if err != nil {
			notice(err.Error(), windows.MB_ICONERROR)
		}
		return true, err
	}
	return false, nil
}
