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
	regions  []underlaySwitchPixels
	active   map[string]*underlayPaneFence
	press    uint64
	covered  bool
}

type underlayPaneFence struct {
	pane  embeddedbrowser.PixelBounds
	held  []embeddedbrowser.PixelBounds
	slots map[string]struct{}
	press uint64
	claim string
}
type underlayReceipt struct {
	id       uint64
	x, y     int
	pane     string
	clientID string
}
type underlaySwitchPixels struct {
	control, pane embeddedbrowser.PixelBounds
	key           string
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
	fence := &underlayFence{shield: shield, ack: map[string]embeddedbrowser.PixelBounds{}, proposed: map[string]embeddedbrowser.PixelBounds{}, active: map[string]*underlayPaneFence{}}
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
					if !fence.arm(r, x, y) {
						return 0
					}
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

func underlayOverlaps(a, b embeddedbrowser.PixelBounds) bool {
	return a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height
}

func (p *underlayPaneFence) guardSlot(slot string, b embeddedbrowser.PixelBounds) {
	if b.Width <= 0 || b.Height <= 0 {
		return
	}
	_, known := p.slots[slot]
	if !known && !underlayOverlaps(p.pane, b) {
		return
	}
	p.slots[slot] = struct{}{}
	for _, existing := range p.held {
		if existing == b {
			return
		}
	}
	p.held = append(p.held, b)
}

func (f *underlayFence) arm(r underlaySwitchPixels, x, y int) bool {
	if len(f.pending) >= 128 {
		return false
	}
	previous := f.active[r.key]
	p := &underlayPaneFence{pane: r.pane, slots: map[string]struct{}{}}
	if previous != nil {
		for slot := range previous.slots {
			p.slots[slot] = struct{}{}
		}
		p.held = append(p.held, previous.held...)
	}
	for slot, b := range f.ack {
		p.guardSlot(slot, b)
	}
	for slot, b := range f.proposed {
		p.guardSlot(slot, b)
	}
	if len(p.held) == 0 {
		return true
	}
	f.active[r.key] = p
	if !f.show("") {
		if previous == nil {
			delete(f.active, r.key)
		} else {
			f.active[r.key] = previous
		}
		// Restore the previous native region if an install failed midway.
		f.show("")
		return false
	}
	f.press++
	p.press = f.press
	f.pending = append(f.pending, underlayReceipt{id: p.press, x: x, y: y, pane: r.key})
	return true
}

func (f *underlayFence) blocks(slot string) bool {
	for _, p := range f.active {
		if _, ok := p.slots[slot]; ok {
			return true
		}
	}
	return false
}

func (f *underlayFence) guardSlot(slot string, b embeddedbrowser.PixelBounds) bool {
	changed := false
	for _, p := range f.active {
		before := len(p.held)
		p.guardSlot(slot, b)
		changed = changed || len(p.held) != before
	}
	return changed
}

func (f *underlayFence) show(exclude string) bool {
	var held []embeddedbrowser.PixelBounds
	for key, p := range f.active {
		if key != exclude {
			held = append(held, p.held...)
		}
	}
	if len(held) == 0 {
		// SWP_HIDEWINDOW | SWP_NOACTIVATE | SWP_NOZORDER | SWP_NOMOVE | SWP_NOSIZE
		ok, _, _ := underlayUser32.NewProc("SetWindowPos").Call(f.shield, 0, 0, 0, 0, 0, 0x0097)
		return ok != 0
	}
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
	for _, b := range held {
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

func (f *underlayFence) release(press uint64) (bool, error) {
	key, p := f.retirementPane(press)
	if p == nil {
		return false, nil
	}
	if !f.show(key) {
		return false, errUnderlayRelease
	}
	delete(f.active, key)
	for slot := range p.slots {
		delete(f.ack, slot)
		delete(f.proposed, slot)
	}
	next := f.pending[:0]
	for _, r := range f.pending {
		if r.pane != key {
			next = append(next, r)
		}
	}
	f.pending = next
	return true, nil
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
			if r.Key == "" || len(r.Key) > 256 {
				return errors.New("CEF_INPUT_FENCE_PANE_INVALID")
			}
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
			result = append(result, underlaySwitchPixels{control: c, pane: p, key: r.Key})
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
		// Include any possible overlap before native Present. Other panes can
		// still resize/navigate without inheriting this pane's revoked input.
		if f.guardSlot(slot, b) && !f.show("") {
			return errors.New("CEF_INPUT_FENCE_REGION_FAILED")
		}
		if f.blocks(slot) {
			return errors.New("CEF_PRESENTATION_LAYOUT_STALE")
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
		if (state.Visible || state.RetainedPixels) && f.guardSlot(slot, state.Bounds) && !f.show("") {
			return errors.New("CEF_INPUT_FENCE_REGION_FAILED")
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
		return ok && entry.(*underlayFence).blocks(slot)
	})
}

func (f *underlayFence) claim(x, y int, clientID string) uint64 {
	for _, r := range f.pending {
		if r.clientID == clientID {
			return r.id
		}
	}
	for i, r := range f.pending {
		// Fractional CSS coordinates can differ by a physical pixel.
		if r.clientID != "" || absUnderlay(r.x-x) > 2 || absUnderlay(r.y-y) > 2 {
			continue
		}
		f.pending[i].clientID = clientID
		if p := f.active[r.pane]; p != nil && p.press == r.id {
			p.claim = clientID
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

func claimUnderlayPress(window application.Window, parent uint64, x, y float64, clientID string) UnderlayPressClaim {
	return application.InvokeSyncWithResult(func() UnderlayPressClaim {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok || uintptr(window.NativeWindow()) != uintptr(parent) || math.IsNaN(x) || math.IsNaN(y) || x < 0 || y < 0 || x > 1e6 || y > 1e6 {
			return UnderlayPressClaim{}
		}
		scale := underlayScale(uintptr(parent), window.GetZoom())
		if math.IsNaN(scale) || scale <= 0 || scale > 40 {
			return UnderlayPressClaim{}
		}
		f := entry.(*underlayFence)
		id := f.claim(int(math.Round(x*scale)), int(math.Round(y*scale)), clientID)
		for _, r := range f.pending {
			if r.id == id {
				return UnderlayPressClaim{Press: id, Pane: r.pane}
			}
		}
		return UnderlayPressClaim{}
	})
}

func (f *underlayFence) retirementPane(press uint64) (string, *underlayPaneFence) {
	if press == 0 {
		return "", nil
	}
	for key, p := range f.active {
		if p.press == press && p.claim != "" {
			return key, p
		}
	}
	return "", nil
}

func (f *underlayFence) retirement(press uint64) []string {
	_, p := f.retirementPane(press)
	if p == nil {
		return nil
	}
	slots := make([]string, 0, len(p.slots))
	for slot := range p.slots {
		slots = append(slots, slot)
	}
	sort.Strings(slots)
	return slots
}

func underlayRetirement(parent, press uint64) *UnderlayRetirement {
	return application.InvokeSyncWithResult(func() *UnderlayRetirement {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return nil
		}
		f := entry.(*underlayFence)
		key, _ := f.retirementPane(press)
		slots := f.retirement(press)
		if slots == nil {
			return nil
		}
		return &UnderlayRetirement{Pane: key, Slots: slots}
	})
}

func releaseUnderlayPress(parent, press uint64) (bool, error) {
	return application.InvokeSyncWithResultAndError(func() (bool, error) {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return false, nil
		}
		return entry.(*underlayFence).release(press)
	})
}

func resetUnderlayInput(parent uint64) {
	application.InvokeSync(func() {
		entry, ok := underlayFences.Load(uintptr(parent))
		if !ok {
			return
		}
		f := entry.(*underlayFence)
		clear(f.active)
		f.show("")
		clear(f.ack)
		clear(f.proposed)
		f.regions = nil
		f.pending = nil
		f.covered = false
	})
}
