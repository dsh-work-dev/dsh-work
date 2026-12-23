package computerpreview

import (
	"math"
	"os"
	"runtime"
	"testing"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// Exercise the real DWM and layered HWNDs entirely outside the virtual
// desktop. No input, focus, screen reads, application or external window.
func TestPreviewNativeLifecycle(t *testing.T) {
	var enabled int32
	if hr, _, _ := dwm.NewProc("DwmIsCompositionEnabled").Call(uintptr(unsafe.Pointer(&enabled))); int32(hr) < 0 || enabled == 0 {
		t.Skip("DWM is unavailable in this desktop session")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	setDPI := windows.NewLazySystemDLL("user32.dll").NewProc("SetThreadDpiAwarenessContext")
	// Match the Work manifest (DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2).
	prev, _, _ := setDPI.Call(^uintptr(3))
	defer setDPI.Call(prev)
	if !registerClass() {
		t.Fatal("register preview class")
	}
	origin := w32.GetSystemMetrics(w32.SM_XVIRTUALSCREEN) - 4000
	window := func(w, h int) w32.HWND {
		hwnd := w32.CreateWindowEx(w32.WS_EX_NOACTIVATE|w32.WS_EX_TOOLWINDOW, className, nil, w32.WS_POPUP, origin, 0, w, h, 0, 0, w32.GetModuleHandle(""), nil)
		if hwnd == 0 {
			t.Fatal("create off-screen fixture")
		}
		w32.ShowWindow(hwnd, w32.SW_SHOWNOACTIVATE)
		return hwnd
	}
	target := window(1200, 800)
	defer w32.DestroyWindow(target)
	owner := window(1440, 1080)
	defer w32.DestroyWindow(owner)
	var action string
	p := &Panel{action: func(name string) { action = name }, state: State{WindowID: uint64(target), PID: uint32(os.Getpid()), App: "Fixture", HasPoint: true, X: 600, Y: 400, Zoom: 1}}
	// Production admits only external windows. The controlled source in this
	// test is intentionally ours; it is covered by our workspace fixture.
	n := &p.native
	n.pid, n.owner, n.hwnd, n.edge = p.state.PID, owner, popup(owner, 0), 360
	if n.hwnd == 0 {
		t.Fatal("create preview")
	}
	panels.Store(n.hwnd, p)
	defer p.Close()
	p.icon.Width, p.icon.Height = 45, 43.2
	p.icon.Hotspot.X, p.icon.Hotspot.Y = 7.2, 7.2
	dwm.NewProc("DwmFlush").Call()
	for _, zoom := range []float64{1, 1.5} {
		p.state.Zoom = zoom
		p.layout(true)
		w32.UpdateWindow(n.hwnd)
		if !n.live || !w32.IsWindowVisible(n.hwnd) || !w32.IsWindowVisible(n.cursor) {
			t.Fatalf("expected DWM and pointer: live=%t, source=%v, mapped=%t, panel=%v, cursor=%d", n.live, n.shape, n.mapped, n.box, n.cursor)
		}
		frame := fromRect(w32.GetWindowRect(n.hwnd))
		cursor := fromRect(w32.GetWindowRect(n.cursor))
		if !cursor.In(frame) || frame.Max.X >= origin+1441 {
			t.Fatalf("misplaced frame/marker %v, %v", frame, cursor)
		}
		if math.Abs(float64(cursor.Min.X+n.px(7.2))-float64(frame.Min.X+frame.Max.X)/2) > 1 || math.Abs(float64(cursor.Min.Y+n.px(7.2))-float64(frame.Min.Y+n.px(36)+frame.Max.Y)/2) > 1 {
			t.Fatalf("misaligned hotspot at zoom %g: %v, %v", zoom, frame, cursor)
		}
	}
	// Resizing a covered source should change the displayed aspect ratio.
	w32.SetWindowPos(target, 0, origin, 0, 640, 640, w32.SWP_NOACTIVATE|w32.SWP_NOZORDER)
	dwm.NewProc("DwmFlush").Call()
	p.layout(false)
	if !n.live || n.content.Dx() != n.content.Dy() {
		t.Fatalf("preview did not follow a covered source resize: %v", n.content)
	}
	w32.ShowWindow(owner, w32.SW_HIDE)
	p.layout(false)
	if w32.IsWindowVisible(n.hwnd) || w32.IsWindowVisible(n.cursor) || n.thumb != 0 {
		t.Fatal("hidden owner kept a preview")
	}
	w32.ShowWindow(owner, w32.SW_SHOWNOACTIVATE)
	p.layout(false)
	if !w32.IsWindowVisible(n.hwnd) || !n.live {
		t.Fatal("owner restore lost preview")
	}
	n.pid++
	p.layout(false)
	if action != "lost" || n.live || n.thumb != 0 || w32.IsWindowVisible(n.cursor) {
		t.Fatal("changed source owner retained preview")
	}
	h, c := n.hwnd, n.cursor
	p.Close()
	if w32.IsWindow(h) || w32.IsWindow(c) {
		t.Fatal("preview windows leaked")
	}
}
