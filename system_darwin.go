package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"golang.org/x/sys/unix"
)

func quiet(c *exec.Cmd)             {}
func manage(settings) (bool, error) { return false, nil }
func launchURL() string             { return "" }

// 保留系统的隔离属性。应用已经在应用程序目录内时直接注册，不替换其他副本。
func installAt(dst string) error {
	exe, err := os.Executable()
	if err != nil || !strings.HasSuffix(exe, ".app/Contents/MacOS/PeopleAI") {
		return installErr
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return installErr
	}
	source := strings.TrimSuffix(exe, "/Contents/MacOS/PeopleAI")
	apps := filepath.Join(home, "Applications")
	if dst == "" && (filepath.Dir(source) == apps || filepath.Dir(source) == "/Applications" || source == savedBundle(home)) {
		return registerBundle(source)
	}
	if !filepath.IsAbs(dst) || filepath.Base(dst) != "人民的AI.app" || dst == source {
		return conflictErr
	}
	apps = filepath.Dir(dst)
	if os.MkdirAll(apps, 0755) != nil {
		return installErr
	}
	plan, e := inspectBundle(source, dst)
	if e != nil || plan == nil || plan.path != dst {
		return conflictErr
	}
	if plan.previous == version {
		return registerDestination(home, dst)
	}
	tmp, err := os.MkdirTemp(apps, ".peopleai-")
	if err != nil {
		return installErr
	}
	cleanup := true
	defer func() {
		if cleanup {
			os.RemoveAll(tmp)
		}
	}()
	staged := filepath.Join(tmp, filepath.Base(dst))
	if exec.Command("/usr/bin/ditto", source, staged).Run() != nil || !sameBundle(source, staged) {
		return installErr
	}
	if plan.previous != "" {
		if unix.RenamexNp(staged, dst, unix.RENAME_SWAP) != nil {
			return installErr
		}
		if err = registerDestination(home, dst); err != nil {
			if unix.RenamexNp(staged, dst, unix.RENAME_SWAP) != nil {
				cleanup = false
			}
			return err
		}
		return nil
	}
	if unix.RenamexNp(staged, dst, unix.RENAME_EXCL) != nil {
		return installErr
	}
	return registerDestination(home, dst)
}

func sameBundle(src, dst string) bool {
	for _, file := range []string{"Contents/Info.plist", "Contents/MacOS/PeopleAI", "Contents/Resources/PeopleAI.icns"} {
		a, err := os.ReadFile(filepath.Join(src, file))
		if err != nil || len(a) == 0 {
			return false
		}
		b, err := os.ReadFile(filepath.Join(dst, file))
		if err != nil || !bytes.Equal(a, b) {
			return false
		}
	}
	return true
}

func registerBundle(path string) error {
	if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		return installErr
	}
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return installErr
	}
	symbol, err := purego.Dlsym(lib, "LSRegisterURL")
	if err != nil {
		return installErr
	}
	var register func(objc.ID, bool) int32
	purego.RegisterFunc(&register, symbol)
	sel := objc.RegisterName
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	name := objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), path)
	url := objc.ID(objc.GetClass("NSURL")).Send(sel("fileURLWithPath:"), name)
	if url == 0 || register(url, true) != 0 {
		return installErr
	}
	return nil
}

func watchLaunch(<-chan struct{}, func()) {}
func forward(string) bool                 { focusSetup(); return true }
