package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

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

func selectedFolder(dir string) (string, error) { return windowsDestination(dir) }
