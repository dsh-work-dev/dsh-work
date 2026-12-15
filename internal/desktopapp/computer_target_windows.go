//go:build windows

package desktopapp

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

var visualUser = windows.NewLazySystemDLL("user32.dll")
var visualDWM = windows.NewLazySystemDLL("dwmapi.dll")

func visualFrame(id uint64) (frame, bool) {
	h := uintptr(id)
	var pid uint32
	visualUser.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return frame{}, false
	}
	if v, _, _ := visualUser.NewProc("IsWindowVisible").Call(h); v == 0 {
		return frame{}, false
	}
	if v, _, _ := visualUser.NewProc("IsIconic").Call(h); v != 0 {
		return frame{}, false
	}
	var r windows.Rect
	if hr, _, _ := visualDWM.NewProc("DwmGetWindowAttribute").Call(h, 9, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); hr != 0 {
		if ok, _, _ := visualUser.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&r))); ok == 0 {
			return frame{}, false
		}
	}
	return frame{pid, int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top)}, r.Right > r.Left && r.Bottom > r.Top
}

func revealComputerTarget(id uint64) bool {
	r, _, _ := visualUser.NewProc("SetForegroundWindow").Call(uintptr(id))
	return r != 0
}

func uncovered(id uint64, x, y int) bool {
	if unsafe.Sizeof(uintptr(0)) < 8 {
		return false
	}
	h, _, _ := visualUser.NewProc("WindowFromPoint").Call(uintptr(uint32(x)) | uintptr(uint64(uint32(y))<<32))
	root, _, _ := visualUser.NewProc("GetAncestor").Call(h, 2)
	return uint64(root) == id
}
