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
func TestVisibleCorners(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	h, _, _ := frameUser.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0x800f0000, 0, 0, 612, 650, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal("创建失败")
	}
	defer frameUser.NewProc("DestroyWindow").Call(h)
	roundFrame(h)
	region, _, _ := frameGDI.NewProc("CreateRectRgn").Call(0, 0, 0, 0)
	defer deleteRegion.Call(region)
	for _, width := range []uintptr{612, 770} {
		frameUser.NewProc("SetWindowPos").Call(h, 0, 0, 0, width, 650, 0x16)
		var r, c windows.Rect
		var pt struct{ X, Y int32 }
		windowRect.Call(h, uintptr(unsafe.Pointer(&r)))
		frameUser.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&c)))
		frameUser.NewProc("ClientToScreen").Call(h, uintptr(unsafe.Pointer(&pt)))
		x, y := pt.X-r.Left, pt.Y-r.Top
		if x != 0 || y != 0 || c.Right != r.Right-r.Left || c.Bottom != r.Bottom-r.Top {
			t.Fatalf("客户区没有铺满窗口 %d %d %v %v", x, y, c, r)
		}
		frameUser.NewProc("GetWindowRgn").Call(h, region)
		for _, side := range [][4]int32{{x, y, 1, 1}, {x + c.Right - 1, y, -1, 1}, {x, y + c.Bottom - 1, 1, -1}, {x + c.Right - 1, y + c.Bottom - 1, -1, -1}} {
			n := int32(0)
			for ; n < 64; n++ {
				ok, _, _ := frameGDI.NewProc("PtInRegion").Call(region, uintptr(side[0]+side[2]*n), uintptr(side[1]))
				if ok != 0 {
					break
				}
			}
			t.Log("边框", x, y, "首行裁掉", n)
			if n < 9 || n >= 64 {
				t.Fatal("可见圆角过小或过大")
			}
		}
	}
}
func TestArcCoverage(t *testing.T) {
	for _, n := range []int32{22, 28, 33, 44, 66} {
		edge, a := arcMask(n)
		levels := map[uint32]bool{}
		for i, v := range a {
			x, y := int32(i)%n, int32(i)/n
			if v != a[x*n+y] || v > 255 {
				t.Fatal("圆角不对称")
			}
			if v != 0 && v != 255 {
				levels[v] = true
			}
			if x >= edge[y] && v != 0 {
				t.Fatal("半透明边缘覆盖了窗口内部")
			}
		}
		if len(levels) < 8 {
			t.Fatal("缺少边缘过渡")
		}
		t.Log(n, len(levels))
	}
}
