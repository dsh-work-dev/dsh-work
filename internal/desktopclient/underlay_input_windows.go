//go:build windows

package desktopclient

import (
	"errors"
	"math"
	"sort"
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
	pending  []underlayReceipt
	shield   uintptr
	held     []embeddedbrowser.PixelBounds
	regions  []underlaySwitchPixels
	panes    []embeddedbrowser.PixelBounds
	affected map[string]struct{}
	claimed  uint64
	press    uint64
	armed    bool
	covered  bool
}

type underlayReceipt struct {
	id   uint64
	x, y int
}
type underlaySwitchPixels struct{ control, pane embeddedbrowser.PixelBounds }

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
	fence := &underlayFence{shield: shield, ack: map[string]embeddedbrowser.PixelBounds{}, proposed: map[string]embeddedbrowser.PixelBounds{}, affected: map[string]struct{}{}}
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
			if !fence.covered {
				for _, r := range fence.regions {
					if !underlayContains(r.control, x, y) {
						continue
					}
					fence.panes = append(fence.panes, r.pane)
					for slot, b := range fence.ack {
						fence.guardSlot(slot, b)
					}
					for slot, b := range fence.proposed {
						fence.guardSlot(slot, b)
					}
					if len(fence.held) == 0 {
						fence.panes = nil
						break
					}
					if !fence.show() {
						// Do not dispatch tab activation without a physical barrier.
						return 0
					}
					fence.press++
					fence.pending = append(fence.pending, underlayReceipt{fence.press, x, y})
					fence.armed = true
					break
				}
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

func underlayContains(b embeddedbrowser.PixelBounds, x, y int) bool {
	return x >= b.X && y >= b.Y && x-b.X < b.Width && y-b.Y < b.Height
}

func (f *underlayFence) guardSlot(slot string, b embeddedbrowser.PixelBounds) {
	if b.Width <= 0 || b.Height <= 0 {
		return
	}
	_, relevant := f.affected[slot]
	for _, pane := range f.panes {
		if pane.X < b.X+b.Width && b.X < pane.X+pane.Width && pane.Y < b.Y+b.Height && b.Y < pane.Y+pane.Height {
			relevant = true
			break
		}
	}
	if !relevant {
		return
	}
	f.affected[slot] = struct{}{}
	for _, existing := range f.held {
		if existing == b {
			return
		}
	}
	f.held = append(f.held, b)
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
	f.panes = nil
	return true
}

func underlayScale(parent uintptr, zoom float64) float64 {
	dpi, _, _ := underlayUser32.NewProc("GetDpiForWindow").Call(parent)
	return float64(dpi) / 96 * zoom
}

func underlayRoundBounds(b embeddedbrowser.SlotBounds, scale float64) (embeddedbrowser.PixelBounds, error) {
	for _, v := range []float64{b.X, b.Y, b.Width, b.Height} {
		if math.IsNaN(v) || v < 0 || v > 1e6 {
			return embeddedbrowser.PixelBounds{}, errors.New("CEF_INPUT_FENCE_RECT_INVALID")
		}
	}
	left, top := int(math.Floor(b.X*scale)), int(math.Floor(b.Y*scale))
	right, bottom := int(math.Ceil((b.X+b.Width)*scale)), int(math.Ceil((b.Y+b.Height)*scale))
	return embeddedbrowser.PixelBounds{X: left, Y: top, Width: right - left, Height: bottom - top}, nil
}

func configureUnderlayInput(window application.Window, parent uint64, regions []UnderlaySwitchRegion) error {
	if len(regions) > 128 {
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
		scale := underlayScale(uintptr(parent), window.GetZoom())
		if math.IsNaN(scale) || scale <= 0 || scale > 40 {
			return errors.New("CEF_INPUT_FENCE_SCALE_INVALID")
		}
		result := make([]underlaySwitchPixels, 0, len(regions))
		for _, r := range regions {
			if r.Control.Width == 0 || r.Control.Height == 0 || r.Pane.Width == 0 || r.Pane.Height == 0 {
				continue
			}
			c, err := underlayRoundBounds(r.Control, scale)
			if err != nil {
				return err
			}
			p, err := underlayRoundBounds(r.Pane, scale)
			if err != nil {
				return err
			}
			result = append(result, underlaySwitchPixels{control: c, pane: p})
		}
		f.regions = result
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
		scale := underlayScale(uintptr(parent), zoom)
		if math.IsNaN(scale) || scale <= 0 || scale > 40 {
			return errors.New("CEF_INPUT_FENCE_SCALE_INVALID")
		}
		b, err := underlayRoundBounds(bounds, scale)
		if err != nil {
			return err
		}
		if f.armed {
			// This call entered before a new press, or belongs to a disjoint
			// pane. Include any possible overlap before native Present.
			before := len(f.held)
			f.guardSlot(slot, b)
			if len(f.held) != before && !f.show() {
				return errors.New("CEF_INPUT_FENCE_REGION_FAILED")
			}
			if _, blocked := f.affected[slot]; blocked {
				return errors.New("CEF_PRESENTATION_LAYOUT_STALE")
			}
		}
		f.proposed[slot] = b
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
		if f.armed && (state.Visible || state.RetainedPixels) {
			before := len(f.held)
			f.guardSlot(slot, state.Bounds)
			if len(f.held) != before && !f.show() {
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

func underlayPressBlocks(parent uint64, slot string) bool {
	return application.InvokeSyncWithResult(func() bool {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return false
		}
		_, hit := entry.(*underlayFence).affected[slot]
		return hit
	})
}

func (f *underlayFence) claim(x, y int) uint64 {
	for i, r := range f.pending {
		// Fractional CSS coordinates and native integer coordinates can differ
		// by a pixel at fractional zoom. Equal positions retain FIFO order.
		if absUnderlay(r.x-x) > 2 || absUnderlay(r.y-y) > 2 {
			continue
		}
		f.pending = append(f.pending[:i], f.pending[i+1:]...)
		if r.id == f.press && f.armed {
			f.claimed = r.id
		}
		return r.id
	}
	return 0
}

func absUnderlay(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func claimUnderlayPress(window application.Window, parent uint64, x, y float64) uint64 {
	return application.InvokeSyncWithResult(func() uint64 {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok || uintptr(window.NativeWindow()) != uintptr(parent) || math.IsNaN(x) || math.IsNaN(y) || x < 0 || y < 0 || x > 1e6 || y > 1e6 {
			return 0
		}
		scale := underlayScale(uintptr(parent), window.GetZoom())
		if math.IsNaN(scale) || scale <= 0 || scale > 40 {
			return 0
		}
		return entry.(*underlayFence).claim(int(math.Round(x*scale)), int(math.Round(y*scale)))
	})
}

func (f *underlayFence) retirement(press uint64) []string {
	if !f.armed || press == 0 || press != f.press || press != f.claimed {
		return nil
	}
	slots := make([]string, 0, len(f.affected))
	for slot := range f.affected {
		slots = append(slots, slot)
	}
	sort.Strings(slots)
	return slots
}

func underlayRetirement(parent, press uint64) ([]string, bool) {
	slots := application.InvokeSyncWithResult(func() []string {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return nil
		}
		return entry.(*underlayFence).retirement(press)
	})
	return slots, slots != nil
}

func releaseUnderlayPress(parent, press uint64) (bool, error) {
	return application.InvokeSyncWithResultAndError(func() (bool, error) {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return false, nil
		}
		f := entry.(*underlayFence)
		if f.retirement(press) == nil {
			return false, nil
		}
		if !f.release(press) {
			return false, errUnderlayRelease
		}
		for slot := range f.affected {
			delete(f.ack, slot)
			delete(f.proposed, slot)
		}
		clear(f.affected)
		f.pending = nil
		f.claimed = 0
		return true, nil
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
		clear(f.affected)
		f.regions = nil
		f.pending = nil
		f.claimed = 0
		f.covered = false
	})
}
