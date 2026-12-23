//go:build windows || (darwin && cgo)

package main

import (
	"context"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
	"os"
	"path/filepath"
	"runtime"
)

func runDesktop(s settings, p *installer) {
	var ctx context.Context
	ready := make(chan struct{})
	title, profile := "人民的AI", "View"
	if p != nil {
		title, profile = "安装人民的AI", "Setup"
	}
	dir, _ := os.UserCacheDir()
	if p != nil {
		p.pick = func() (string, error) {
			select {
			case <-ready:
			default:
				return "", busyErr
			}
			folder, e := wr.OpenDirectoryDialog(ctx, wr.OpenDialogOptions{Title: "请选择安装位置", CanCreateDirectories: true})
			if e != nil {
				return "", installErr
			}
			if folder == "" {
				return "", nil
			}
			return selectedFolder(folder)
		}
	}

	done := make(chan struct{})
	defer close(done)
	activate := func() {
		select {
		case <-ready:
			wr.WindowUnminimise(ctx)
			wr.WindowShow(ctx)
		default:
		}
	}
	err := wails.Run(&options.App{
		Title: title, Width: 612, Height: 650, MinWidth: 384, MinHeight: 440,
		Frameless:        runtime.GOOS == "windows",
		BackgroundColour: options.NewRGBA(0, 0, 0, 0),
		Windows:          &windows.Options{WebviewUserDataPath: filepath.Join(dir, "PeopleAI", profile), WebviewIsTransparent: true, WindowIsTranslucent: true, DisableFramelessWindowDecorations: true, DisablePinchZoom: true},
		Mac: &mac.Options{TitleBar: mac.TitleBarHidden(), OnUrlOpen: func(url string) {
			if p == nil && incoming.launch(url) {
				activate()
			}
		}},
		AssetServer: &assetserver.Options{Assets: assets()},
		Bind:        []interface{}{&Desktop{s: s, setup: p}},
		OnStartup: func(c context.Context) {
			ctx = c
			close(ready)
			if p != nil {
				go func() {
					select {
					case <-setupDone:
						wr.Quit(c)
					case <-done:
					}
				}()
			} else {
				go watchLaunch(done, activate)
			}
		},
	})
	if err != nil {
		showProblem(err)
	}
}
