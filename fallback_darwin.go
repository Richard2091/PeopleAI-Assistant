//go:build !cgo

package main

import (
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func runDesktop(s settings, p *installer) {
	if p != nil {
		p.pick = chooseDestination
	}
	serveLocal(s, p, false, desktop)
}

type rect struct{ X, Y, W, H float64 }

func desktop(u string, setup bool) {
	if setup {
		go finishSetup()
	}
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
