package main

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

// 窗口区域只能表示全透明和全不透明。主体仅包含完全覆盖的像素，
// 四个不接收输入的小型分层窗口补齐圆弧上部分覆盖的像素。
type roundSurface struct {
	handles [4]uintptr
	radius  int32
	inset   []int32
}

var surfaces = map[uintptr]*roundSurface{} // 只在窗口消息线程使用

func arcMask(n int32) ([]int32, []uint32) {
	edges := make([]int32, n)
	pixels := make([]uint32, n*n)
	const grid int32 = 8
	r := n * grid * 2
	for y := int32(0); y < n; y++ {
		for x := int32(0); x < n; x++ {
			if (n-x)*(n-x)+(n-y)*(n-y) <= n*n {
				break
			}
			edges[y]++
			if (n-x-1)*(n-x-1)+(n-y-1)*(n-y-1) >= n*n {
				continue
			}
			var count uint32
			for i := int32(1); i < grid*2; i += 2 {
				for j := int32(1); j < grid*2; j += 2 {
					a, b := r-2*x*grid-i, r-2*y*grid-j
					if a*a+b*b <= r*r {
						count++
					}
				}
			}
			pixels[y*n+x] = (count*255 + 32) / 64
		}
	}
	return edges, pixels
}
func paintArc(h uintptr, n int32, corner int, alpha []uint32) bool {
	dc, _, _ := frameGDI.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		return false
	}
	defer frameGDI.NewProc("DeleteDC").Call(dc)
	// BITMAPINFOHEADER，负高度表示从上到下存放像素。
	header := [11]int32{40, n, -n, 1 | 32<<16}
	var addr *uint32
	bm, _, _ := frameGDI.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&addr)), 0, 0)
	if bm == 0 {
		return false
	}
	defer deleteRegion.Call(bm)
	data := unsafe.Slice(addr, n*n)
	red, green, blue := uint32(238), uint32(249), uint32(246)
	if corner >= 2 {
		red, green, blue = 246, 248, 248
	}
	for k, a := range alpha {
		x, y := int32(k)%n, int32(k)/n
		if corner&1 != 0 {
			x = n - 1 - x
		}
		if corner&2 != 0 {
			y = n - 1 - y
		}
		data[y*n+x] = a<<24 | ((red*a+127)/255)<<16 | ((green*a+127)/255)<<8 | (blue*a+127)/255
	}
	selectObj := frameGDI.NewProc("SelectObject")
	old, _, _ := selectObj.Call(dc, bm)
	defer selectObj.Call(dc, old)
	size := [2]int32{n, n}
	origin := [2]int32{}
	blend := [4]byte{0, 0, 255, 1}
	ok, _, _ := frameUser.NewProc("UpdateLayeredWindow").Call(h, 0, 0, uintptr(unsafe.Pointer(&size)), dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	return ok != 0
}
func (s *roundSurface) prepare(owner uintptr, n int32) bool {
	if s.radius == n {
		return true
	}
	edges, alpha := arcMask(n)
	for i, h := range s.handles {
		if h == 0 {
			class := windows.StringToUTF16Ptr("STATIC")
			// WS_EX_NOACTIVATE | LAYERED | TOOLWINDOW | TRANSPARENT
			h, _, _ = frameUser.NewProc("CreateWindowExW").Call(0x080800a0, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 0, 0, 1, 1, owner, 0, 0, 0)
			s.handles[i] = h
		}
		if h == 0 || !paintArc(h, n, i, alpha) {
			s.hide()
			s.radius = 0
			return false
		}
	}
	s.radius, s.inset = n, edges
	return true
}
func (s *roundSurface) hide() {
	for _, h := range s.handles {
		if h != 0 {
			frameUser.NewProc("ShowWindow").Call(h, 0)
		}
	}
}
func (s *roundSurface) move(owner uintptr) {
	if s.radius == 0 {
		return
	}
	visible, _, _ := frameUser.NewProc("IsWindowVisible").Call(owner)
	mini, _, _ := frameUser.NewProc("IsIconic").Call(owner)
	max, _, _ := frameUser.NewProc("IsZoomed").Call(owner)
	if visible == 0 || mini != 0 || max != 0 {
		s.hide()
		return
	}
	var rect windows.Rect
	windowRect.Call(owner, uintptr(unsafe.Pointer(&rect)))
	for i, h := range s.handles {
		x, y := rect.Left, rect.Top
		if i&1 != 0 {
			x = rect.Right - s.radius
		}
		if i&2 != 0 {
			y = rect.Bottom - s.radius
		}
		frameUser.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(y), 0, 0, 0x255)
	}
}
func (s *roundSurface) region(w, h int32) uintptr {
	// RGNDATAHEADER 后接从上到下的不重叠矩形。
	rows := []int32{32, 1, 0, 0, 0, 0, w, h}
	for y, d := range s.inset {
		rows = append(rows, d, int32(y), w-d, int32(y)+1)
	}
	rows = append(rows, 0, s.radius, w, h-s.radius)
	for y := s.radius - 1; y >= 0; y-- {
		d := s.inset[y]
		rows = append(rows, d, h-y-1, w-d, h-y)
	}
	rows[2] = int32(len(rows)-8) / 4
	rows[3] = rows[2] * 16
	region, _, _ := frameGDI.NewProc("ExtCreateRegion").Call(0, uintptr(len(rows)*4), uintptr(unsafe.Pointer(&rows[0])))
	return region
}
