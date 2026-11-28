//go:build windows

package desktopclient

import (
	"errors"
	"math"
	"sync"
	"syscall"
	"unsafe"

	"github.com/local/dsh-work/internal/embeddedbrowser"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

var (
	underlayUser32   = windows.NewLazySystemDLL("user32.dll")
	underlayGDI      = windows.NewLazySystemDLL("gdi32.dll")
	underlayControls = windows.NewLazySystemDLL("comctl32.dll")
	underlayKernel   = windows.NewLazySystemDLL("kernel32.dll")

	underlaySetSubclass    = underlayControls.NewProc("SetWindowSubclass")
	underlayRemoveSubclass = underlayControls.NewProc("RemoveWindowSubclass")
	underlayDefSubclass    = underlayControls.NewProc("DefSubclassProc")
	underlayParentProc     uintptr
	underlayShieldProc     uintptr

	// Callback entries are keyed by our own top-level HWND. State inside each
	// entry lives on that HWND's GUI thread, including Present acknowledgements.
	underlayFences sync.Map
)

func init() {
	underlayParentProc = syscall.NewCallback(underlayParentMessage)
	underlayShieldProc = syscall.NewCallback(underlayShieldMessage)
}

const (
	underlaySubclassID           = 1
	underlayWMLButtonDown        = 0x0201
	underlayWMLButtonDoubleClick = 0x0203
	underlayWMNCDestroy          = 0x0082
)

// underlayFence owns a nonpainting input child above the CEF children. It
// neither waits for the broker on the GUI thread nor holds global capture.
// The native press that arms it still goes to the original Wails handler.
type underlayFence struct {
	ack      map[string]embeddedbrowser.PixelBounds
	proposed map[string]embeddedbrowser.PixelBounds
	pending  []uint64
	shield   uintptr
	held     []embeddedbrowser.PixelBounds
	strips   []embeddedbrowser.PixelBounds
	slots    []embeddedbrowser.PixelBounds
	press    uint64
	armed    bool
	covered  bool
}

func installUnderlayFence(parent uintptr) (*underlayFence, error) {
	owner, _, _ := underlayUser32.NewProc("GetWindowThreadProcessId").Call(parent, 0)
	thread, _, _ := underlayKernel.NewProc("GetCurrentThreadId").Call()
	if owner == 0 || owner != thread {
		return nil, errors.New("CEF_INPUT_FENCE_WINDOW_THREAD")
	}
	if found, ok := underlayFences.Load(parent); ok {
		return found.(*underlayFence), nil
	}

	// WS_CHILD, WS_EX_NOREDIRECTIONBITMAP and WS_EX_NOPARENTNOTIFY.
	// The shield has no drawing surface, but its region participates in hit testing.
	class, _ := windows.UTF16PtrFromString("STATIC")
	shield, _, _ := underlayUser32.NewProc("CreateWindowExW").Call(
		0x00200004, uintptr(unsafe.Pointer(class)), 0, 0x40000000, 0, 0, 0, 0, parent, 0, 0, 0,
	)
	if shield == 0 {
		return nil, errors.New("CEF_INPUT_FENCE_CREATE_FAILED")
	}
	destroy := underlayUser32.NewProc("DestroyWindow")
	if ok, _, _ := underlaySetSubclass.Call(shield, underlayShieldProc, underlaySubclassID, 0); ok == 0 {
		destroy.Call(shield)
		return nil, errors.New("CEF_INPUT_FENCE_CHILD_SUBCLASS_FAILED")
	}
	if ok, _, _ := underlaySetSubclass.Call(parent, underlayParentProc, underlaySubclassID, 0); ok == 0 {
		destroy.Call(shield)
		return nil, errors.New("CEF_INPUT_FENCE_PARENT_SUBCLASS_FAILED")
	}
	fence := &underlayFence{shield: shield, ack: map[string]embeddedbrowser.PixelBounds{}, proposed: map[string]embeddedbrowser.PixelBounds{}}
	underlayFences.Store(parent, fence)
	return fence, nil
}

func underlayParentMessage(hwnd, msg, wparam, lparam, id, _ uintptr) uintptr {
	switch msg {
	case underlayWMNCDestroy:
		underlayFences.Delete(hwnd)
		underlayRemoveSubclass.Call(hwnd, underlayParentProc, id)
	case underlayWMLButtonDown, underlayWMLButtonDoubleClick:
		if entry, ok := underlayFences.Load(hwnd); ok {
			fence := entry.(*underlayFence)
			x, y := int(int16(lparam)), int(int16(lparam>>16))
			if !fence.covered && (fence.armed || len(fence.slots) != 0 || len(fence.proposed) != 0) && underlayContains(fence.strips, x, y) {
				if !fence.armed {
					fence.held = append(fence.held[:0], fence.slots...)
					for _, b := range fence.proposed {
						fence.held = append(fence.held, b)
					}
				}
				if !fence.show() {
					// Do not dispatch a tab activation without a physical barrier.
					return 0
				}
				fence.press++
				fence.pending = append(fence.pending, fence.press)
				fence.armed = true
			}
		}
	}
	result, _, _ := underlayDefSubclass.Call(hwnd, msg, wparam, lparam)
	return result
}

func underlayShieldMessage(hwnd, msg, wparam, lparam, id, _ uintptr) uintptr {
	switch msg {
	case underlayWMNCDestroy:
		underlayRemoveSubclass.Call(hwnd, underlayShieldProc, id)
	case 0x0084: // WM_NCHITTEST
		return 1 // HTCLIENT; STATIC otherwise lets the point through.
	case 0x0021: // WM_MOUSEACTIVATE
		return 4 // MA_NOACTIVATEANDEAT
	case 0x000F: // WM_PAINT
		underlayUser32.NewProc("ValidateRect").Call(hwnd, 0)
		return 0
	case 0x0014: // WM_ERASEBKGND
		return 1
	}
	if (msg >= 0x0200 && msg <= 0x020e) || (msg >= 0x0240 && msg <= 0x024f) {
		return 0
	}
	result, _, _ := underlayDefSubclass.Call(hwnd, msg, wparam, lparam)
	return result
}

func underlayContains(rects []embeddedbrowser.PixelBounds, x, y int) bool {
	for _, b := range rects {
		if x >= b.X && y >= b.Y && x-b.X < b.Width && y-b.Y < b.Height {
			return true
		}
	}
	return false
}

func (f *underlayFence) show() bool {
	create := underlayGDI.NewProc("CreateRectRgn")
	free := underlayGDI.NewProc("DeleteObject")
	combine := underlayGDI.NewProc("CombineRgn")
	region, _, _ := create.Call(0, 0, 0, 0)
	if region == 0 {
		return false
	}
	owned := true
	defer func() {
		if owned {
			free.Call(region)
		}
	}()
	var width, height int
	for _, b := range f.held {
		right, bottom := b.X+b.Width, b.Y+b.Height
		area, _, _ := create.Call(uintptr(b.X), uintptr(b.Y), uintptr(right), uintptr(bottom))
		if area == 0 {
			return false
		}
		kind, _, _ := combine.Call(region, region, area, 2) // RGN_OR
		free.Call(area)
		if kind == 0 {
			return false
		}
		width, height = max(width, right), max(height, bottom)
	}
	if ok, _, _ := underlayUser32.NewProc("SetWindowRgn").Call(f.shield, region, 0); ok == 0 {
		return false
	}
	owned = false // Windows now owns the region.
	// HWND_TOP | SWP_NOACTIVATE | SWP_SHOWWINDOW. Keep DSH controls outside
	// the union operable while this child consumes presses on stale content.
	ok, _, _ := underlayUser32.NewProc("SetWindowPos").Call(f.shield, 0, 0, 0, uintptr(width), uintptr(height), 0x0050)
	return ok != 0
}

func (f *underlayFence) release(press uint64) bool {
	if !f.armed || press != f.press {
		return false
	}
	// SWP_HIDEWINDOW | SWP_NOACTIVATE | SWP_NOZORDER | SWP_NOMOVE | SWP_NOSIZE
	if ok, _, _ := underlayUser32.NewProc("SetWindowPos").Call(f.shield, 0, 0, 0, 0, 0, 0x0097); ok == 0 {
		return false
	}
	f.armed = false
	f.held = nil
	return true
}

func configureUnderlayInput(window application.Window, parent uint64, strips []embeddedbrowser.SlotBounds) error {
	if len(strips) > 16 {
		return errors.New("CEF_INPUT_FENCE_STRIP_LIMIT")
	}
	return application.InvokeSyncWithResult(func() error {
		if uintptr(window.NativeWindow()) != uintptr(parent) {
			return errors.New("CEF_PRESENTER_WINDOW_CHANGED")
		}
		f, err := installUnderlayFence(uintptr(parent))
		if err != nil {
			return err
		}
		zoom := window.GetZoom()
		dpi, _, _ := underlayUser32.NewProc("GetDpiForWindow").Call(uintptr(parent))
		scale := float64(dpi) / 96 * zoom
		if math.IsNaN(scale) || scale <= 0 || scale > 40 {
			return errors.New("CEF_INPUT_FENCE_SCALE_INVALID")
		}
		areas := make([]embeddedbrowser.PixelBounds, 0, len(strips))
		for _, b := range strips {
			for _, v := range []float64{b.X, b.Y, b.Width, b.Height} {
				if math.IsNaN(v) || v < 0 || v > 1e6 {
					return errors.New("CEF_INPUT_FENCE_STRIP_INVALID")
				}
			}
			if b.Width == 0 || b.Height == 0 {
				continue
			}
			left, top := int(math.Floor(b.X*scale)), int(math.Floor(b.Y*scale))
			right, bottom := int(math.Ceil((b.X+b.Width)*scale)), int(math.Ceil((b.Y+b.Height)*scale))
			areas = append(areas, embeddedbrowser.PixelBounds{X: left, Y: top, Width: right - left, Height: bottom - top})
		}
		f.strips = areas
		return nil
	})
}

// Register the possible physical rectangle before the broker can move or show
// it. Keep it until an acknowledgement or a later hard-hide barrier.
func prepareUnderlaySlot(parent uint64, slot string, bounds embeddedbrowser.SlotBounds, zoom float64) error {
	return application.InvokeSyncWithResult(func() error {
		f, err := installUnderlayFence(uintptr(parent))
		if err != nil {
			return err
		}
		dpi, _, _ := underlayUser32.NewProc("GetDpiForWindow").Call(uintptr(parent))
		scale := float64(dpi) / 96 * zoom
		if math.IsNaN(scale) || scale <= 0 || scale > 40 {
			return errors.New("CEF_INPUT_FENCE_SCALE_INVALID")
		}
		for _, v := range []float64{bounds.X, bounds.Y, bounds.Width, bounds.Height} {
			if math.IsNaN(v) || v < 0 || v > 1e6 {
				return errors.New("CEF_INPUT_FENCE_RECT_INVALID")
			}
		}
		if f.armed {
			return errors.New("CEF_PRESENTATION_LAYOUT_STALE")
		}
		left, top := int(math.Floor(bounds.X*scale)), int(math.Floor(bounds.Y*scale))
		right, bottom := int(math.Ceil((bounds.X+bounds.Width)*scale)), int(math.Ceil((bounds.Y+bounds.Height)*scale))
		f.proposed[slot] = embeddedbrowser.PixelBounds{X: left, Y: top, Width: right - left, Height: bottom - top}
		return nil
	})
}

func acknowledgeUnderlaySlot(parent uint64, slot string, state embeddedbrowser.ViewState) error {
	return application.InvokeSyncWithResult(func() error {
		f, err := installUnderlayFence(uintptr(parent))
		if err != nil {
			return err
		}
		delete(f.proposed, slot)
		if state.Visible || state.RetainedPixels {
			f.ack[slot] = state.Bounds
		} else {
			delete(f.ack, slot)
		}
		f.slots = f.slots[:0]
		for _, bounds := range f.ack {
			f.slots = append(f.slots, bounds)
		}
		if f.armed && (state.Visible || state.RetainedPixels) {
			// An already in-flight Present may ACK after the strip press.
			// Add its new bounds to the protected union through hard hide.
			f.held = append(f.held, state.Bounds)
			if !f.show() {
				return errors.New("CEF_INPUT_FENCE_REGION_FAILED")
			}
		}
		return nil
	})
}

func setUnderlayCovered(parent uint64, blocked bool) {
	application.InvokeSync(func() {
		if entry, ok := underlayFences.Load(uintptr(parent)); ok {
			entry.(*underlayFence).covered = blocked
		}
	})
}

func underlayPressActive(parent uint64) bool {
	return application.InvokeSyncWithResult(func() bool {
		entry, ok := underlayFences.Load(uintptr(parent))
		return ok && entry.(*underlayFence).armed
	})
}

func takeUnderlayPress(parent uint64) (uint64, bool) {
	press := application.InvokeSyncWithResult(func() uint64 {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return 0
		}
		f := entry.(*underlayFence)
		if len(f.pending) == 0 {
			return 0
		}
		first := f.pending[0]
		if first != f.press || !f.armed {
			f.pending = f.pending[1:]
			return 0
		}
		// The current press stays queued until Hide and release both ACK.
		return first
	})
	return press, press != 0
}

func discardUnderlayPress(parent uint64) {
	application.InvokeSync(func() {
		if entry, ok := underlayFences.Load(uintptr(parent)); ok {
			f := entry.(*underlayFence)
			if len(f.pending) > 0 && f.pending[0] < f.press {
				f.pending = f.pending[1:]
			}
		}
	})
}

func releaseUnderlayPress(parent, press uint64) bool {
	return application.InvokeSyncWithResult(func() bool {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return false
		}
		f := entry.(*underlayFence)
		if !f.release(press) {
			return false
		}
		clear(f.ack)
		clear(f.proposed)
		f.slots = nil
		f.pending = nil
		return true
	})
}

func resetUnderlayInput(parent uint64) {
	application.InvokeSync(func() {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return
		}
		f := entry.(*underlayFence)
		f.release(f.press)
		clear(f.ack)
		clear(f.proposed)
		f.slots = nil
		f.strips = nil
		f.pending = nil
		f.covered = false
	})
}
