package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func quiet(c *exec.Cmd)             {}
func manage(settings) (bool, error) { return false, nil }
func launchURL() string             { return "" }

// 保留系统的隔离属性。应用已经在应用程序目录内时直接注册，不替换其他副本。
func install() error {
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
	if filepath.Dir(source) == apps || filepath.Dir(source) == "/Applications" {
		return registerBundle(source)
	}
	if os.MkdirAll(apps, 0755) != nil {
		return installErr
	}
	dst := filepath.Join(apps, "人民的AI.app")
	if st, err := os.Lstat(dst); err == nil {
		if !st.IsDir() || !sameBundle(source, dst) {
			return conflictErr
		}
	} else if os.IsNotExist(err) {
		tmp, err := os.MkdirTemp(apps, ".peopleai-")
		if err != nil {
			return installErr
		}
		defer os.RemoveAll(tmp)
		staged := filepath.Join(tmp, filepath.Base(dst))
		if exec.Command("/usr/bin/ditto", source, staged).Run() != nil || !sameBundle(source, staged) {
			return installErr
		}
		if os.Rename(staged, dst) != nil {
			return installErr
		}
	} else {
		return installErr
	}
	return registerBundle(dst)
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

type rect struct{ X, Y, W, H float64 }

func desktop(u string) {
	for _, f := range []string{"AppKit", "WebKit"} {
		if _, e := purego.Dlopen("/System/Library/Frameworks/"+f+".framework/"+f, purego.RTLD_LAZY|purego.RTLD_GLOBAL); e != nil {
			return
		}
	}
	sel := objc.RegisterName
	cls := func(n string) objc.ID { return objc.ID(objc.GetClass(n)) }
	str := func(s string) objc.ID { return cls("NSString").Send(sel("stringWithUTF8String:"), s) }
	pool := cls("NSAutoreleasePool").Send(sel("new"))
	defer pool.Send(sel("drain"))
	app := cls("NSApplication").Send(sel("sharedApplication"))
	app.Send(sel("setActivationPolicy:"), 0)
	var win objc.ID
	d, e := objc.RegisterClass("PeopleAIWindowDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("applicationShouldTerminateAfterLastWindowClosed:"), Fn: func(self objc.ID, cmd objc.SEL, a objc.ID) bool { return true }},
		{Cmd: sel("application:openURLs:"), Fn: func(self objc.ID, cmd objc.SEL, a, urls objc.ID) {
			raw := urls.Send(sel("firstObject")).Send(sel("absoluteString"))
			if raw != 0 && incoming.launch(objc.Send[string](raw, sel("UTF8String"))) {
				win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
				app.Send(sel("activateIgnoringOtherApps:"), true)
			}
		}},
	})
	if e != nil {
		return
	}
	delegate := objc.ID(d).Send(sel("new"))
	app.Send(sel("setDelegate:"), delegate)
	frame := rect{0, 0, 560, 650}
	win = cls("NSWindow").Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"), frame, uintptr(15|1<<15), uintptr(2), false)
	win.Send(sel("setTitleVisibility:"), uintptr(1))
	win.Send(sel("setTitlebarAppearsTransparent:"), true)
	win.Send(sel("setTitle:"), str("人民的AI"))
	win.Send(sel("center"))
	config := cls("WKWebViewConfiguration").Send(sel("new"))
	view := cls("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), frame, config)
	win.Send(sel("setContentView:"), view)
	url := cls("NSURL").Send(sel("URLWithString:"), str(u))
	view.Send(sel("loadRequest:"), cls("NSURLRequest").Send(sel("requestWithURL:"), url))
	win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	app.Send(sel("activateIgnoringOtherApps:"), true)
	app.Send(sel("run"))
}

func forward(string) bool { return false }
