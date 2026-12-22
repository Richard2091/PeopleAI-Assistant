package main

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 在隐藏窗口上检查系统实际裁剪区域，不会切换桌面焦点。
func TestCornerRegion(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := frameUser.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 0, 0, 612, 650, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer frameUser.NewProc("DestroyWindow").Call(hwnd)
	useCornerRegion(hwnd)
	region, _, _ := frameGDI.NewProc("CreateRectRgn").Call(0, 0, 0, 0)
	if region == 0 {
		t.Fatal("创建区域失败")
	}
	defer deleteRegion.Call(region)
	get := frameUser.NewProc("GetWindowRgn")
	contains := func(x, y uintptr) bool { ok, _, _ := frameGDI.NewProc("PtInRegion").Call(region, x, y); return ok != 0 }
	verify := func(w, h uintptr) {
		t.Helper()
		if kind, _, _ := get.Call(hwnd, region); kind != 3 || contains(0, 0) || contains(w-1, h-1) || !contains(w-2, h/2) || !contains(w/2, h-2) || contains(w, h) {
			t.Fatalf("圆角区域不匹配 %dx%d 类型 %v", w, h, kind)
		}
	}
	verify(612, 650)
	frameUser.NewProc("SetWindowPos").Call(hwnd, 0, 0, 0, 740, 680, 0x16)
	verify(740, 680)
	send := frameUser.NewProc("SendMessageW")
	send.Call(hwnd, 5, 2, 0)
	if kind, _, _ := get.Call(hwnd, region); kind != 0 {
		t.Fatal("最大化仍保留圆角")
	}
	send.Call(hwnd, 5, 0, 0)
	verify(740, 680)
}
