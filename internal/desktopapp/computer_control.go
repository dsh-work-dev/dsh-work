package desktopapp

import (
	"encoding/json"
	"io/fs"
	"runtime"

	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/logging"
	"github.com/local/dsh-work/internal/nativeui"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type computerControlWindow struct {
	views                           *computerViews
	lastID                          string
	compact, placed                 bool
	dockedX, dockedY                int
	avoiding                        bool
	app                             *application.App
	control, pointer                *application.WebviewWindow
	revision                        uint64
	quitting                        func() bool
	hotspot                         struct{ X, Y float64 }
	pointerEnabled                  bool
	rendering                       bool
	pending                         uint64
	latest                          automation.Snapshot
	pointerSession, pointerLifetime string
	pointerTarget                   automation.ComputerTarget
	pointKnown                      bool
	pointX, pointY                  float64
}

func newComputerControlWindow(app *application.App, assets fs.FS, quitting func() bool) *computerControlWindow {
	p := &computerControlWindow{app: app, quitting: quitting}
	data, e := fs.ReadFile(assets, "frontend/dist/branding/agent-pointer.json")
	var meta struct{ Hotspot struct{ X, Y float64 } }
	if e == nil {
		e = json.Unmarshal(data, &meta)
	}
	if e != nil {
		logging.Module(logging.ModSettings).Error("computer pointer asset unavailable", "err", e)
		return p
	}
	p.hotspot = meta.Hotspot
	p.pointerEnabled = true
	return p
}
func (p *computerControlWindow) update(s automation.Snapshot) {
	application.InvokeAsync(func() {
		if p.quitting != nil && p.quitting() || s.Revision < p.revision {
			return
		}
		p.revision = s.Revision
		p.rememberLocation(s.ComputerAccess)
		p.latest = s
		p.pending++
		// WebView creation pumps native messages and may re-enter this callback.
		// Keep one creator and render the newest snapshot after creation returns.
		if p.rendering {
			return
		}
		p.rendering = true
		defer func() { p.rendering = false }()
		for {
			pending := p.pending
			p.render(p.latest, pending)
			if pending == p.pending {
				return
			}
		}
	})
}
func (p *computerControlWindow) render(s automation.Snapshot, pending uint64) {
	use := s.ComputerAccess
	var showing visualTurn
	if p.views != nil {
		p.views.mu.Lock()
		if v := p.views.selected; v != nil && !v.finished {
			showing = *v
		}
		p.views.mu.Unlock()
	}
	if showing.control.ID == "" && (use == nil || use.Use == nil) {
		p.pointKnown = false
		p.placed = false
		if p.control != nil {
			p.control.Hide()
		}
		if p.pointer != nil {
			p.pointer.Hide()
		}
		return
	}
	if p.control == nil {
		p.control = p.app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "computer-control", Title: "DSH Work computer controls", URL: "/computer-control.html", Width: 460, Height: 72, Frameless: true, AlwaysOnTop: true, Hidden: true, DisableResize: true, Windows: application.WindowsWindow{HiddenOnTaskbar: true, DisableFramelessWindowDecorations: true}})
		p.control.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
			if p.quitting != nil && p.quitting() {
				return
			}
			e.Cancel()
			if p.views != nil {
				p.views.returnToWorkspace()
			}
		})
	}
	if p.pointerEnabled && p.pointer == nil {
		p.pointer = p.app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "computer-pointer", Title: "DSH Work agent pointer", URL: "/computer-pointer.html", Width: 56, Height: 56, Frameless: true, AlwaysOnTop: true, Hidden: true, IgnoreMouseEvents: true, DisableResize: true, BackgroundType: application.BackgroundTypeTransparent, BackgroundColour: application.NewRGBA(0, 0, 0, 0), Windows: application.WindowsWindow{HiddenOnTaskbar: true, DisableFramelessWindowDecorations: true}})
	}
	if pending != p.pending {
		return
	}
	p.placeControl(showing)
	if showing.control.ID != "" {
		if p.pointer == nil {
			return
		}
		d := showing.display
		if !showing.fallback || !d.Point || showing.control.Stopping {
			p.pointer.Hide()
			return
		}
		f, ok := visualFrame(d.WindowID)
		x, y := float64(f.left)+d.X, float64(f.top)+d.Y
		if ok && f.pid == d.PID && uncovered(d.WindowID, int(x), int(y)) {
			nativeui.ShowComputerPointer(p.pointer, x, y, d.WindowID, p.hotspot.X, p.hotspot.Y)
		} else {
			p.pointer.Hide()
		}
		return
	}
	u := use.Use
	if p.views != nil && u.Engine == "auv" {
		p.pointKnown = false
	}
	if !p.pointerEnabled || !p.pointKnown || u.Stopping {
		if p.pointer != nil {
			p.pointer.Hide()
		}
		return
	}
	nativeui.ShowComputerPointer(p.pointer, p.pointX, p.pointY, p.pointerTarget.WindowID, p.hotspot.X, p.hotspot.Y)
}

func (p *computerControlWindow) placeControl(v visualTurn) {
	compact := !v.control.Observing || v.control.Collapsed
	width, height := 460, 72
	if !compact {
		width, height = 348, 196
	}
	center := application.Point{X: v.frame.left + v.frame.width/2, Y: v.frame.top + v.frame.height/2}
	screen := p.app.Screen.ScreenNearestDipPoint(center)
	pt := application.Point{X: v.frame.left + int(v.display.X), Y: v.frame.top + int(v.display.Y)}
	if runtime.GOOS == "windows" {
		screen = p.app.Screen.ScreenNearestPhysicalPoint(center)
		pt = p.app.Screen.PhysicalToDipPoint(pt)
	}
	area := screen.WorkArea
	x, y := p.control.Position()
	if !p.placed || p.lastID != v.control.ID || p.compact != compact {
		p.control.SetSize(width, height)
		x, y = area.X+24, area.Y+24
		if v.control.Observing {
			x, y = area.X+area.Width-width-16, area.Y+area.Height-height-16
		}
		p.lastID, p.compact, p.placed, p.avoiding = v.control.ID, compact, true, false
		p.control.SetPosition(x, y)
		at := application.Point{X: x, Y: y}
		if runtime.GOOS == "windows" {
			at = p.app.Screen.DipToPhysicalPoint(at)
		}
		nativeui.ShowComputerOverlay(p.control, at.X, at.Y, false)
	}
	if !p.avoiding {
		p.dockedX, p.dockedY = x, y
	}
	dx, dy := pt.X-p.dockedX, pt.Y-p.dockedY
	conflict := v.display.Point && dx >= -16 && dy >= -16 && dx < width+16 && dy < height+16
	if conflict && !p.avoiding {
		x = area.X + 16
		if pt.X < x+width+16 {
			x = area.X + area.Width - width - 16
		}
		p.control.SetPosition(x, area.Y+area.Height-height-16)
		p.avoiding = true
	} else if !conflict && p.avoiding {
		p.control.SetPosition(p.dockedX, p.dockedY)
		p.avoiding = false
	}
}
func (p *computerControlWindow) rememberLocation(s *automation.ComputerSnapshot) {
	if s == nil || s.Use == nil {
		p.pointKnown = false
		return
	}
	u := s.Use
	target := automation.ComputerTarget{}
	if u.Target != nil {
		target = *u.Target
	}
	if p.pointerSession != u.Session || p.pointerLifetime != u.Lifetime || p.pointerTarget != target {
		p.pointKnown = false
		p.pointerSession, p.pointerLifetime, p.pointerTarget = u.Session, u.Lifetime, target
	}
	if u.Stopping {
		p.pointKnown = false
	}
	if !u.Stopping && u.Running && u.Rect != nil && target.WindowID != 0 {
		x, xok := u.Rect["x"].(float64)
		y, yok := u.Rect["y"].(float64)
		if xok && yok {
			p.pointX, p.pointY, p.pointKnown = x, y, true
		}
	}
}
