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
		if len(action) == 5 && action[:4] == "size" && action[4] >= '1' && action[4] <= '8' && max == 0 {
			if down, _, _ := user.NewProc("GetAsyncKeyState").Call(1); down&0x8000 != 0 {
				user.NewProc("ReleaseCapture").Call()
				pos, _, _ := user.NewProc("GetMessagePos").Call()
				post.Call(hwnd, 0xA1, uintptr(10+action[4]-'1'), pos)
			}
			return false
		}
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

// 使用一致的可见圆角，避免系统默认的小圆角或隐藏边框吃掉半径。
func roundFrame(hwnd uintptr) { useCornerRegion(hwnd) }

func useCornerRegion(hwnd uintptr) {
	if cornerProc == 0 {
		cornerProc = windows.NewCallback(cornerMessage)
	}
	if ok, _, _ := subclass.Call(hwnd, cornerProc, 1, 0); ok != 0 {
		surfaces[hwnd] = new(roundSurface)
		frameUser.NewProc("SetWindowPos").Call(hwnd, 0, 0, 0, 0, 0, 0x37)
		max, _, _ := frameUser.NewProc("IsZoomed").Call(hwnd)
		refreshCorners(hwnd, max != 0)
	}
}

func cornerMessage(hwnd, msg, wp, lp, id, data uintptr) uintptr {
	const wmSize, wmNcDestroy, wmDpiChanged = 5, 0x82, 0x2e0
	// 普通窗口由网页铺满整个外框。最大化时交给系统处理工作区边界。
	if msg == 0x83 {
		if max, _, _ := frameUser.NewProc("IsZoomed").Call(hwnd); max == 0 {
			return 0
		}
	}
	if msg == wmNcDestroy {
		delete(surfaces, hwnd)
		unsubclass.Call(hwnd, cornerProc, id)
	}
	result, _, _ := nextMessage.Call(hwnd, msg, wp, lp)
	switch msg {
	case 0x47:
		if s := surfaces[hwnd]; s != nil {
			s.move(hwnd)
		}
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
	s := surfaces[hwnd]
	if s == nil {
		return
	}
	if max {
		s.hide()
		setRegion.Call(hwnd, 0, 1)
		return
	}
	var r windows.Rect
	if ok, _, _ := windowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	radius := int32(22)
	if getDPI.Find() == nil {
		if dpi, _, _ := getDPI.Call(hwnd); dpi > 0 {
			radius = int32((22*dpi + 48) / 96)
		}
	}
	width, height := r.Right-r.Left, r.Bottom-r.Top
	var region uintptr
	if radius > 0 && radius <= 132 && width > 2*radius && height > 2*radius && s.prepare(hwnd, radius) {
		region = s.region(width, height)
	}
	if region == 0 {
		s.hide()
		s.radius = 0
		region, _, _ = makeRound.Call(0, 0, uintptr(width+1), uintptr(height+1), uintptr(2*radius), uintptr(2*radius))
	}
	if region == 0 {
		return
	}
	if ok, _, _ := setRegion.Call(hwnd, region, 1); ok == 0 {
		deleteRegion.Call(region)
		s.hide()
		return
	}
	s.move(hwnd)
}
