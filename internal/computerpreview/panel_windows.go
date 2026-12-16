package computerpreview

import (
	"image"
	"math"
	"os"
	"strings"
	"sync"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// DWM draws after WM_PAINT. The pointer must therefore be its own click-through
// layered popup, owned by (and always above) the *non-topmost* preview.
var (
	dwm           = windows.NewLazySystemDLL("dwmapi.dll")
	register      = dwm.NewProc("DwmRegisterThumbnail")
	unregister    = dwm.NewProc("DwmUnregisterThumbnail")
	sourceSize    = dwm.NewProc("DwmQueryThumbnailSourceSize")
	setThumbnail  = dwm.NewProc("DwmUpdateThumbnailProperties")
	className     = windows.StringToUTF16Ptr("DSHWorkComputerPreview")
	panels        sync.Map // HWND -> *Panel, UI-thread callbacks only
	registerClass = sync.OnceValue(func() bool {
		var c w32.WNDCLASSEX
		c.Size = uint32(unsafe.Sizeof(c))
		c.ClassName = className
		c.Instance = w32.GetModuleHandle("")
		c.Cursor = w32.LoadCursorWithResourceID(0, w32.IDC_ARROW)
		c.WndProc = windows.NewCallback(panelProc)
		return w32.RegisterClassEx(&c) != 0
	})
)

type thumbnailProperties struct {
	flags               uint32
	dst, src            w32.RECT
	opacity             byte
	visible, clientOnly int32
}

type platform struct {
	hwnd, owner, cursor w32.HWND
	thumb               uintptr
	pid                 uint32
	shape               image.Point
	box, content        image.Rectangle // screen pixels
	crop                image.Rectangle // DWM source pixels
	header              int
	scale, edge         float64
	offset              image.Point // logical workspace coordinates
	moved, mapped, live bool
	start, initialImage image.Point
	initial             image.Rectangle
	drag                string
	drawn               marker
}

func popup(owner w32.HWND, extra uint) w32.HWND {
	h := w32.CreateWindowEx(w32.WS_EX_NOACTIVATE|w32.WS_EX_TOOLWINDOW|extra, className, nil, w32.WS_POPUP,
		0, 0, 1, 1, owner, 0, w32.GetModuleHandle(""), nil)
	if h != 0 {
		w32.SetWindowDisplayAffinity(uintptr(h), w32.WDA_EXCLUDEFROMCAPTURE)
	}
	return h
}

func (p *Panel) update() {
	n := &p.native
	if n.hwnd == 0 {
		n.owner = w32.HWND(uintptr(p.owner.NativeWindow()))
		if n.owner == 0 || !registerClass() {
			return
		}
		n.hwnd = popup(n.owner, 0)
		if n.hwnd == 0 {
			return
		}
		panels.Store(n.hwnd, p)
		n.edge = 360
	}
	n.pid = p.state.PID
	if n.pid == uint32(os.Getpid()) {
		n.pid = 0
	}
	w32.SetWindowText(n.hwnd, copyFor(p.state.Locale).title)
	// Follow the owner and check window identity; DWM itself streams pixels.
	w32.SetTimer(n.hwnd, 1, 120, 0)
	p.layout(true)
}

func (n *platform) detach() {
	if n.thumb != 0 {
		unregister.Call(n.thumb)
		n.thumb = 0
	}
	n.live = false
	n.hideMarker()
}

func (p *Panel) hide() {
	n := &p.native
	if n.hwnd == 0 {
		return
	}
	w32.KillTimer(n.hwnd, 1)
	n.detach()
	n.drag = ""
	if w32.GetCapture() == n.hwnd {
		w32.ReleaseCapture()
	}
	w32.ShowWindow(n.hwnd, w32.SW_HIDE)
	n.pid = 0
	n.box = image.Rectangle{}
}

func (p *Panel) close() {
	n := &p.native
	if n.hwnd != 0 {
		panels.Delete(n.hwnd)
		if n.cursor != 0 {
			w32.DestroyWindow(n.cursor)
		}
		w32.DestroyWindow(n.hwnd)
		*n = platform{}
	}
}

func fromRect(r *w32.RECT) image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}

func rect(r image.Rectangle) w32.RECT {
	return w32.RECT{Left: int32(r.Min.X), Top: int32(r.Min.Y), Right: int32(r.Max.X), Bottom: int32(r.Max.Y)}
}

func (n *platform) px(dip float64) int { return int(math.Round(dip * n.scale)) }

func (n *platform) remember(origin, at image.Point) {
	n.offset = image.Pt(int(math.Round(float64(at.X-origin.X)/n.scale)), int(math.Round(float64(at.Y-origin.Y)/n.scale)))
	n.moved = true
}

// DWM can report the extended frame or the full window (including invisible
// resize margins). Crop only if the space is unambiguous. Never guess a point
// across different source and compositor generations.
func (n *platform) bind(h w32.HWND) (crop image.Rectangle, mapped bool) {
	if n.thumb == 0 {
		var t uintptr
		hr, _, _ := register.Call(uintptr(n.hwnd), uintptr(h), uintptr(unsafe.Pointer(&t)))
		if int32(hr) < 0 {
			return
		}
		n.thumb = t
	}
	var size w32.SIZE
	hr, _, _ := sourceSize.Call(n.thumb, uintptr(unsafe.Pointer(&size)))
	if int32(hr) < 0 || size.CX <= 0 || size.CY <= 0 {
		n.detach()
		return
	}
	full := image.Rect(0, 0, int(size.CX), int(size.CY))
	r := w32.GetWindowRect(h)
	outer, visible := fromRect(r), fromRect(r)
	if w32.DwmGetWindowAttribute(h, w32.DWMWA_EXTENDED_FRAME_BOUNDS, unsafe.Pointer(r), unsafe.Sizeof(*r)) == 0 {
		visible = fromRect(r)
	}
	if visible.Size() == full.Size() {
		return full, true
	}
	if outer.Size() == full.Size() && !visible.Empty() && visible.In(outer) {
		return visible.Sub(outer.Min), true
	}
	return full, false
}

func (p *Panel) layout(force bool) {
	n := &p.native
	if p.state.WindowID == 0 || p.closed {
		return
	}
	if !w32.IsWindow(n.owner) || !w32.IsWindowVisible(n.owner) || !w32.IsWindowEnabled(n.owner) || w32.IsWindowMinimised(uintptr(n.owner)) {
		n.detach()
		w32.ShowWindow(n.hwnd, w32.SW_HIDE)
		n.box = image.Rectangle{}
		return
	}
	n.scale = max(1, float64(w32.GetDpiForWindow(n.owner))/96) * p.state.Zoom
	x, y := w32.ClientToScreen(n.owner, 0, 0)
	area := fromRect(w32.GetClientRect(n.owner)).Add(image.Pt(x, y))
	room := area.Inset(n.px(12))
	room.Min.Y += n.px(40)
	room.Max.Y -= min(n.px(108), room.Dy()/4)
	target := w32.HWND(p.state.WindowID)
	_, pid := w32.GetWindowThreadProcessId(target)
	if n.pid == 0 || n.pid != uint32(pid) || !w32.IsWindowVisible(target) || w32.IsWindowMinimised(uintptr(target)) {
		p.Hide()
		if p.action != nil {
			p.action("lost")
		}
		return
	}
	crop, mapped := n.bind(target)
	shape := crop.Size()
	if crop.Empty() {
		shape = image.Pt(16, 9)
	}
	n.header = n.px(36)
	factor := min(float64(n.px(n.edge))/float64(max(shape.X, shape.Y)), .6*float64(room.Dx())/float64(shape.X), .6*float64(room.Dy())/float64(shape.Y))
	w, h := max(1, int(float64(shape.X)*factor)), max(1, int(float64(shape.Y)*factor))
	size := image.Pt(min(max(n.px(200), w+2), room.Dx()), max(n.px(46), h)+n.header+1)
	at := image.Pt(room.Max.X-size.X, room.Min.Y)
	if n.moved {
		at = area.Min.Add(image.Pt(n.px(float64(n.offset.X)), n.px(float64(n.offset.Y))))
	}
	// Anchor each corner drag at the original opposite corner, after fitting
	// the video. Do not display an intermediate resize at the old origin.
	if len(n.drag) == 2 {
		at = n.initial.Min
		if n.drag[1] == 'w' {
			at.X = n.initial.Max.X - size.X
		}
		if n.drag[0] == 'n' {
			at.Y = n.initial.Max.Y - size.Y
		}
		n.remember(area.Min, at)
	}
	at.X = max(room.Min.X, min(at.X, room.Max.X-size.X))
	at.Y = max(room.Min.Y, min(at.Y, room.Max.Y-size.Y))
	box := image.Rectangle{Min: at, Max: at.Add(size)}
	if box.Empty() || room.Empty() {
		n.detach()
		w32.ShowWindow(n.hwnd, w32.SW_HIDE)
		n.box = image.Rectangle{}
		return
	}
	origin := at.Add(image.Pt((size.X-w)/2, n.header+(size.Y-n.header-h)/2))
	content := image.Rectangle{Min: origin, Max: origin.Add(image.Pt(w, h))}
	if !force && box == n.box && content == n.content && crop == n.crop && mapped == n.mapped && n.live == !crop.Empty() && w32.IsWindowVisible(n.hwnd) {
		return
	}
	n.box, n.content, n.shape, n.crop, n.mapped = box, content, shape, crop, mapped
	w32.SetWindowPos(n.hwnd, 0, at.X, at.Y, size.X, size.Y, w32.SWP_NOACTIVATE|w32.SWP_NOZORDER|w32.SWP_SHOWWINDOW)
	if !crop.Empty() {
		// RECTDESTINATION | RECTSOURCE | VISIBLE
		props := thumbnailProperties{flags: 1 | 2 | 8, src: rect(crop), dst: rect(content.Sub(at)), visible: 1}
		hr, _, _ := setThumbnail.Call(n.thumb, uintptr(unsafe.Pointer(&props)))
		if int32(hr) < 0 {
			n.detach()
		} else {
			n.live = true
		}
	}
	w32.InvalidateRect(n.hwnd, nil, false)
	p.moveMarker()
}

func (p *Panel) moveMarker() {
	icon := p.icon
	if p.state.pressed {
		icon.Width *= .86
		icon.Height *= .86
		icon.Hotspot.X *= .86
		icon.Hotspot.Y *= .86
	}
	p.native.markerFor(p.state, icon)
}

func panelProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	h := w32.HWND(hwnd)
	value, ok := panels.Load(h)
	if !ok {
		return w32.DefWindowProc(h, msg, wp, lp)
	}
	p := value.(*Panel)
	n := &p.native
	switch msg {
	case w32.WM_MOUSEACTIVATE:
		return 3 // MA_NOACTIVATE
	case w32.WM_TIMER:
		p.layout(false)
	case w32.WM_PAINT:
		p.paint()
	case w32.WM_CLOSE:
		if p.action != nil {
			p.action("dismiss")
		}
	case w32.WM_SETCURSOR:
		x, y, _ := w32.GetCursorPos()
		var cursor uint16
		switch n.hit(image.Pt(x, y)) {
		case "nw", "se":
			cursor = w32.IDC_SIZENWSE
		case "ne", "sw":
			cursor = w32.IDC_SIZENESW
		case "move":
			cursor = w32.IDC_SIZEALL
		case "dismiss", "observe":
			cursor = w32.IDC_HAND
		default:
			return w32.DefWindowProc(h, msg, wp, lp)
		}
		w32.SetCursor(w32.LoadCursorWithResourceID(0, cursor))
		return 1
	case w32.WM_LBUTTONDOWN:
		x, y, ok := w32.GetCursorPos()
		if ok {
			n.start = image.Pt(x, y)
			n.initial = n.box
			n.initialImage = n.content.Size()
			n.drag = n.hit(n.start)
			w32.SetCapture(h)
		}
	case w32.WM_LBUTTONUP:
		d := n.drag
		n.drag = ""
		if w32.GetCapture() == h {
			w32.ReleaseCapture()
		}
		x, y, ok := w32.GetCursorPos()
		if ok && (d == "dismiss" || d == "observe") && d == n.hit(image.Pt(x, y)) && p.action != nil {
			p.action(d)
		}
	case w32.WM_CAPTURECHANGED:
		n.drag = ""
	case w32.WM_MOUSEMOVE:
		if n.drag != "" && w32.GetCapture() == h {
			p.pointerMoved()
		}
	default:
		return w32.DefWindowProc(h, msg, wp, lp)
	}
	return 0
}

func (n *platform) hit(pt image.Point) string {
	if !pt.In(n.box) {
		return ""
	}
	var side, corner string
	if pt.Y < n.box.Min.Y+n.px(8) {
		side = "n"
	} else if pt.Y >= n.box.Max.Y-n.px(12) {
		side = "s"
	}
	if pt.X < n.box.Min.X+n.px(12) {
		corner = "w"
	} else if pt.X >= n.box.Max.X-n.px(12) {
		corner = "e"
	}
	if side != "" && corner != "" {
		return side + corner
	}
	if pt.Y < n.box.Min.Y+n.header {
		if pt.X >= n.box.Max.X-n.px(36) {
			return "dismiss"
		}
		if pt.X >= n.box.Max.X-n.px(100) {
			return "observe"
		}
	}
	return "move"
}

func (p *Panel) pointerMoved() {
	n := &p.native
	x, y, ok := w32.GetCursorPos()
	if !ok {
		return
	}
	delta := image.Pt(x, y).Sub(n.start)
	ox, oy := w32.ClientToScreen(n.owner, 0, 0)
	origin := image.Pt(ox, oy)
	switch n.drag {
	case "move":
		n.remember(origin, n.initial.Min.Add(delta))
	case "nw", "sw", "ne", "se":
		if n.drag[1] == 'w' {
			delta.X = -delta.X
		}
		if n.drag[0] == 'n' {
			delta.Y = -delta.Y
		}
		dx, dy := float64(n.shape.X), float64(n.shape.Y)
		ratio := (dx*float64(n.initialImage.X+delta.X) + dy*float64(n.initialImage.Y+delta.Y)) / (dx*dx + dy*dy)
		n.edge = max(240, min(720, ratio*max(dx, dy)/n.scale))
	default:
		return
	}
	p.layout(false)
}

func (p *Panel) paint() {
	n := &p.native
	var ps w32.PAINTSTRUCT
	dc := w32.BeginPaint(n.hwnd, &ps)
	defer w32.EndPaint(n.hwnd, &ps)
	r := w32.GetClientRect(n.hwnd)
	w32.FillRect(dc, r, w32.GetSysColorBrush(w32.COLOR_WINDOW))
	w32.FrameRect(dc, r, w32.GetSysColorBrush(w32.COLOR_3DSHADOW))
	var lf w32.LOGFONT
	lf.Height = -int32(n.px(13))
	lf.Weight = 500
	copy(lf.FaceName[:], windows.StringToUTF16("Segoe UI"))
	font := w32.CreateFontIndirect(&lf)
	prev := w32.SelectObject(dc, w32.HGDIOBJ(font))
	defer func() { w32.SelectObject(dc, prev); w32.DeleteObject(w32.HGDIOBJ(font)) }()
	w32.SetBkMode(dc, w32.TRANSPARENT)
	label := func(s string, box image.Rectangle, color int, align uint32) {
		text := windows.StringToUTF16(strings.ReplaceAll(s, "\x00", ""))
		dst := rect(box)
		w32.SetTextColor(dc, w32.GetSysColor(color))
		w32.DrawText(dc, text, -1, &dst, w32.DT_VCENTER|w32.DT_SINGLELINE|w32.DT_NOPREFIX|w32.DT_END_ELLIPSIS|align)
	}
	c := copyFor(p.state.Locale)
	width := n.box.Dx()
	label(p.state.App, image.Rect(n.px(12), 0, width-n.px(100), n.header), w32.COLOR_WINDOWTEXT, 0)
	label(c.observe, image.Rect(width-n.px(100), 0, width-n.px(36), n.header), w32.COLOR_HIGHLIGHT, w32.DT_CENTER)
	label("✕", image.Rect(width-n.px(36), 0, width, n.header), w32.COLOR_WINDOWTEXT, w32.DT_CENTER)
	if !n.live {
		label(c.unavailable, image.Rect(1, n.header, width, n.box.Dy()), w32.COLOR_WINDOWTEXT, w32.DT_CENTER)
	}
}
