package main

import (
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const bundleID = "cn.404exception.peopleai"

func showProblem(e error) {
	exec.Command("/usr/bin/osascript", "-e", `on run argv
 display dialog (item 1 of argv) buttons {"知道了"} default button 1 with title "人民的AI"
 end run`, e.Error()).Run()
}
func claimInstaller() (func(), bool) {
	dir, e := os.UserCacheDir()
	if e != nil {
		return nil, false
	}
	path := filepath.Join(dir, "PeopleAI")
	if os.MkdirAll(path, 0700) != nil {
		return nil, false
	}
	f, e := os.OpenFile(filepath.Join(path, "setup.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, false
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		f.Close()
		return nil, false
	}
	return func() { f.Close() }, true
}
func focusSetup() {
	exec.Command("/usr/bin/osascript", "-e", `tell application id "cn.404exception.peopleai" to activate`).Run()
}
func legacyRunning() bool { return false }
func bundleVersion(path string) (string, error) {
	info := filepath.Join(path, "Contents", "Info.plist")
	read := func(k string) string {
		b, e := exec.Command("/usr/bin/plutil", "-extract", k, "raw", "-o", "-", info).Output()
		if e != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	if read("CFBundleIdentifier") != bundleID || read("CFBundleExecutable") != "PeopleAI" {
		return "", conflictErr
	}
	return read("CFBundleShortVersionString"), nil
}
func planInstall() (*installer, error) {
	exe, e := os.Executable()
	home, err := os.UserHomeDir()
	if e != nil || err != nil || !strings.HasSuffix(exe, ".app/Contents/MacOS/PeopleAI") {
		return nil, installErr
	}
	src := strings.TrimSuffix(exe, "/Contents/MacOS/PeopleAI")
	apps := filepath.Join(home, "Applications")
	if filepath.Dir(src) == apps || filepath.Dir(src) == "/Applications" {
		return nil, nil
	}
	dst := savedBundle(home)
	if src == dst {
		return nil, nil
	}
	return inspectBundle(src, dst)
}
func inspectBundle(src, dst string) (*installer, error) {
	p := &installer{path: dst}
	if f, e := os.Lstat(dst); os.IsNotExist(e) {
		return p, nil
	} else if e != nil || !f.IsDir() {
		return nil, conflictErr
	}
	var e error
	p.previous, e = bundleVersion(dst)
	if e != nil {
		return nil, e
	}
	cmp, e := compareVersion(p.previous)
	if e != nil || cmp > 0 {
		return nil, conflictErr
	}
	if cmp == 0 && !sameBundle(src, dst) {
		return nil, conflictErr
	}
	return p, nil
}
func registerInstalled() error { return installAt("") }
func openInstalled(path string) error {
	if v, e := bundleVersion(path); e != nil || v != version {
		return conflictErr
	}
	c := exec.Command(filepath.Join(path, "Contents", "MacOS", "PeopleAI"))
	if c.Start() != nil {
		return installErr
	}
	return c.Process.Release()
}
func finishSetup() { <-setupDone; time.Sleep(250 * time.Millisecond); os.Exit(0) }

func currentMatches(string) bool { return true }
