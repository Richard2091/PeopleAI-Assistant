package main

import (
	"unsafe"

	web "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// 沿用系统窗口的缩放边框、任务栏和键盘行为，网页只绘制标题与控制按钮。
func setupFrame(w web.WebView) {
	hwnd := uintptr(w.Window())
	user := windows.NewLazySystemDLL("user32.dll")
	w.SetSize(384, 440, web.HintMin)
	const styleIndex = ^uintptr(15) // GWL_STYLE
	const caption = 0x00C00000
	style, _, _ := user.NewProc("GetWindowLongPtrW").Call(hwnd, styleIndex)
	if style == 0 {
		return
	}
	prev, _, _ := user.NewProc("SetWindowLongPtrW").Call(hwnd, styleIndex, style&^caption)
	if prev == 0 {
		return
	}
	post := user.NewProc("PostMessageW")
	zoomed := user.NewProc("IsZoomed")
	err := w.Bind("windowAction", func(action string) bool {
		max, _, _ := zoomed.Call(hwnd)
		switch action {
		case "min":
			post.Call(hwnd, 0x112, 0xF020, 0)
		case "max":
			cmd := uintptr(0xF030)
			if max != 0 {
				cmd = 0xF120
			}
			post.Call(hwnd, 0x112, cmd, 0)
		case "close":
			post.Call(hwnd, 0x10, 0, 0)
		case "drag":
			// 网页触发后由系统跟踪鼠标，仍可拖到屏幕边缘贴靠。
			down, _, _ := user.NewProc("GetAsyncKeyState").Call(1)
			if down&0x8000 != 0 {
				user.NewProc("ReleaseCapture").Call()
				pos, _, _ := user.NewProc("GetMessagePos").Call()
				post.Call(hwnd, 0xA1, 2, pos)
			}
		}
		return max != 0
	})
	if err != nil {
		user.NewProc("SetWindowLongPtrW").Call(hwnd, styleIndex, style)
	}
	user.NewProc("SetWindowPos").Call(hwnd, 0, 0, 0, 0, 0, 0x37) // SWP_FRAMECHANGED，不激活窗口
	if err == nil {
		roundFrame(hwnd)
	}
}

var (
	frameUser     = windows.NewLazySystemDLL("user32.dll")
	frameGDI      = windows.NewLazySystemDLL("gdi32.dll")
	frameControls = windows.NewLazySystemDLL("comctl32.dll")
	setRegion     = frameUser.NewProc("SetWindowRgn")
	windowRect    = frameUser.NewProc("GetWindowRect")
	getDPI        = frameUser.NewProc("GetDpiForWindow")
	makeRound     = frameGDI.NewProc("CreateRoundRectRgn")
	deleteRegion  = frameGDI.NewProc("DeleteObject")
	nextMessage   = frameControls.NewProc("DefSubclassProc")
	subclass      = frameControls.NewProc("SetWindowSubclass")
	unsubclass    = frameControls.NewProc("RemoveWindowSubclass")
	cornerProc    uintptr
)

// 新系统由窗口管理器处理贴靠和最大化。旧系统按窗口实际大小裁剪外框。
func roundFrame(hwnd uintptr) {
	const cornerPreference, round = 33, 2
	preference := uint32(round)
	attr := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	if attr.Find() == nil {
		hr, _, _ := attr.Call(hwnd, cornerPreference, uintptr(unsafe.Pointer(&preference)), unsafe.Sizeof(preference))
		if hr == 0 {
			return
		}
	}
	useCornerRegion(hwnd)
}

func useCornerRegion(hwnd uintptr) {
	if cornerProc == 0 {
		cornerProc = windows.NewCallback(cornerMessage)
	}
	if ok, _, _ := subclass.Call(hwnd, cornerProc, 1, 0); ok != 0 {
		max, _, _ := frameUser.NewProc("IsZoomed").Call(hwnd)
		refreshCorners(hwnd, max != 0)
	}
}

func cornerMessage(hwnd, msg, wp, lp, id, data uintptr) uintptr {
	const wmSize, wmNcDestroy, wmDpiChanged = 5, 0x82, 0x2e0
	if msg == wmNcDestroy {
		unsubclass.Call(hwnd, cornerProc, id)
	}
	result, _, _ := nextMessage.Call(hwnd, msg, wp, lp)
	switch msg {
	case wmSize:
		if wp == 0 || wp == 2 {
			refreshCorners(hwnd, wp == 2)
		}
	case wmDpiChanged:
		max, _, _ := frameUser.NewProc("IsZoomed").Call(hwnd)
		refreshCorners(hwnd, max != 0)
	}
	return result
}

func refreshCorners(hwnd uintptr, max bool) {
	if max {
		setRegion.Call(hwnd, 0, 1)
		return
	}
	var r windows.Rect
	if ok, _, _ := windowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	// 可缩放窗口在客户区之外还有系统边框，把隐藏边宽计入圆角半径。
	diameter := uintptr(28)
	if getDPI.Find() == nil {
		if dpi, _, _ := getDPI.Call(hwnd); dpi > 0 {
			diameter = diameter * dpi / 96
		}
	}
	var client windows.Rect
	if ok, _, _ := frameUser.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&client))); ok != 0 {
		if padding := r.Right - r.Left - client.Right; padding > 0 && padding < 96 {
			diameter += uintptr(padding) * 2
		}
	}
	region, _, _ := makeRound.Call(0, 0, uintptr(r.Right-r.Left)+1, uintptr(r.Bottom-r.Top)+1, diameter, diameter)
	if region != 0 {
		// 成功后区域归系统所有。
		if ok, _, _ := setRegion.Call(hwnd, region, 1); ok == 0 {
			deleteRegion.Call(region)
		}
	}
}
