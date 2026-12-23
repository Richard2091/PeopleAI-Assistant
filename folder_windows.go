package main

import (
	"errors"
	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	syncatomic "sync/atomic"
)

var installerOwner syncatomic.Uintptr

func displayFolder(path string) string { return filepath.Dir(path) }
func validInstallDir(dir string) bool {
	return filepath.IsAbs(dir) && len(filepath.VolumeName(dir)) == 2 && filepath.Clean(dir) == dir && strings.EqualFold(filepath.Base(dir), "PeopleAI")
}
func windowsDestination(parent string) (string, error) {
	dir := filepath.Clean(parent)
	if !strings.EqualFold(filepath.Base(dir), "PeopleAI") {
		dir = filepath.Join(dir, "PeopleAI")
	}
	if !validInstallDir(dir) {
		return "", errors.New("请选择本机磁盘上的文件夹。")
	}
	if f, e := os.Lstat(dir); e == nil && (!f.IsDir() || f.Mode()&os.ModeSymlink != 0) {
		return "", conflictErr
	} else if e != nil && !os.IsNotExist(e) {
		return "", installErr
	}
	dst := filepath.Join(dir, "PeopleAI.exe")
	if _, e := os.Lstat(dst); !os.IsNotExist(e) {
		return "", errors.New("此目录已有同名程序，请选择其他目录。")
	}
	return dst, nil
}
func chooseDestination() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var status *ole.OleError
	if e := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); e != nil && (!errors.As(e, &status) || status.Code() != 1) {
		return "", installErr
	}
	defer ole.CoUninitialize()
	obj, e := oleutil.CreateObject("Shell.Application")
	if e != nil {
		return "", installErr
	}
	defer obj.Release()
	shell, e := obj.QueryInterface(ole.IID_IDispatch)
	if e != nil {
		return "", installErr
	}
	defer shell.Release()
	folder, e := oleutil.CallMethod(shell, "BrowseForFolder", int32(installerOwner.Load()), "请选择安装位置，助手会自动使用独立的 PeopleAI 文件夹。", int32(0x51))
	if e != nil {
		return "", errors.New("无法打开文件夹选择窗口，请重试。")
	}
	defer folder.Clear()
	if folder.ToIDispatch() == nil {
		return "", nil
	}
	self, e := oleutil.GetProperty(folder.ToIDispatch(), "Self")
	if e != nil {
		return "", installErr
	}
	defer self.Clear()
	if self.ToIDispatch() == nil {
		return "", installErr
	}
	path, e := oleutil.GetProperty(self.ToIDispatch(), "Path")
	if e != nil {
		return "", installErr
	}
	defer path.Clear()
	return windowsDestination(path.ToString())
}
