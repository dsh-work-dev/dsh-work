package desktopapp

import (
	"context"
	"crypto/rand"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/local/dsh-work/internal/animator"
	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/daemon"
	"github.com/local/dsh-work/internal/dshinteraction"
	"github.com/local/dsh-work/internal/settings"
)

// The daemon owns controls even if the workspace renderer goes away. Only
// native workspace clients receive window identifiers, never a JS binding.
type computerDisplay struct {
	ID, Phase, Locale, App string
	Revision               uint64
	WindowID               uint64
	PID                    uint32
	X, Y                   float64
	Point, Preview, Focus  bool
	Motion                 *animator.Cursor
}
type frame struct {
	pid                      uint32
	left, top, width, height int
}
type viewTarget struct {
	generation, session string
	window, created     uint64
	pid                 uint32
}
type visualTurn struct {
	event                       automation.VisualEvent
	control                     app.ComputerView
	display                     computerDisplay
	surface, instance           string
	frame                       frame
	created                     uint64
	fallback, finished, expired bool
	idle, handoff, pointer      *time.Timer
	watch                       *animator.Watch
}

func (v *visualTurn) target() viewTarget {
	return viewTarget{v.event.Generation, v.event.Session, v.display.WindowID, v.created, v.display.PID}
}

type computerViews struct {
	mu         sync.Mutex
	pages      *dshinteraction.Store
	preferred  func() string
	prefs      *settings.Manager
	cancelTurn func(context.Context, string, string) error
	stopUse    func(string, string) error
	animator   *animator.Client
	turns      map[string]*visualTurn
	selected   *visualTurn
	dismissed  map[viewTarget]bool
	updates    chan struct{}
}

func (c *computerViews) changed() {
	select {
	case c.updates <- struct{}{}:
	default:
	}
}
func (c *computerViews) bindLocked(v *visualTurn) {
	if v.surface != "" {
		return
	}
	for _, s := range []string{c.preferred(), "workspace", "workspace-2"} {
		i, current, visible, ok := c.pages.Page(s)
		if ok && visible && current == v.event.Session {
			v.surface = s
			v.instance = i
			v.control.CanSwitch = !v.expired
			return
		}
	}
}
func (c *computerViews) Control() app.ComputerView {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.selected; v != nil && !v.finished {
		return v.control
	}
	return app.ComputerView{}
}

type computerWindowService struct{ views *computerViews }

func (s *computerWindowService) Current(ctx context.Context) (computerDisplay, error) {
	c := s.views
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.selected
	if v == nil || v.surface == "" || v.surface != daemon.SurfaceFrom(ctx) {
		return computerDisplay{}, nil
	}
	d := v.display
	i, current, visible, _ := c.pages.Page(v.surface)
	if i != v.instance || current != v.event.Session {
		return computerDisplay{}, nil
	}
	d.Preview = visible && d.Phase == "preview" && !v.control.Dismissed && !v.event.PreviewBlocked && !v.expired && !v.control.Stopping && !c.pages.Pending(v.surface)
	return d, nil
}
func (s *computerWindowService) Action(ctx context.Context, id string, revision uint64, action string) error {
	c := s.views
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.selected
	if v == nil || v.surface == "" || v.surface != daemon.SurfaceFrom(ctx) || v.control.ID != id || v.display.Revision != revision {
		return automation.ErrRevoked
	}
	if i, current, _, ok := c.pages.Page(v.surface); !ok || current != v.event.Session || i != v.instance {
		return automation.ErrRevoked
	}
	switch action {
	case "hidden":
		if v.display.Phase != "hiding" {
			return automation.ErrRevoked
		}
		c.phaseLocked(v, "observing", false)
	case "returned":
		c.phaseLocked(v, "preview", false)
	case "dismiss":
		v.control.Dismissed = true
		c.dismissed[v.target()] = true
	case "lost":
		c.lostLocked(v)
	case "observe":
		if v.finished || !v.control.CanSwitch || v.control.Stopping || c.pages.Pending(v.surface) {
			return automation.ErrRevoked
		}
		c.phaseLocked(v, "entering", false)
	default:
		return automation.ErrRevoked
	}
	c.changed()
	return nil
}

func (c *computerViews) lostLocked(v *visualTurn) {
	v.expired = true
	v.control.CanSwitch = false
	c.clearCursorLocked(v)
	c.phaseLocked(v, "preview", false)
}

func (c *computerViews) clearCursorLocked(v *visualTurn) {
	c.animator.Unwatch(v.watch)
	v.watch = nil
	v.display.Motion = nil
	v.display.Point = false
	v.fallback = false
	if v.pointer != nil {
		v.pointer.Stop()
		v.pointer = nil
	}
}

func (c *computerViews) watchCursorLocked(v *visualTurn, owner, window string) {
	if v.watch.Active() {
		return
	}
	v.watch = c.animator.Watch(owner, window, func(w *animator.Watch, cue *animator.Cursor) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if v.watch != w || v.control.Stopping {
			return
		}
		if cue != nil && (cue.X != v.display.X || cue.Y != v.display.Y) {
			return
		}
		v.display.Motion = cue
		v.display.Point = cue != nil
		c.changed()
	})
}

// While observing there is no live thumbnail to notify us if the target
// disappears. Keep this check local and stop it on every phase transition.
func (c *computerViews) watchTargetLocked(v *visualTurn) {
	d := v.display
	v.handoff = time.AfterFunc(600*time.Millisecond, func() {
		f, ok := visualFrame(d.WindowID)
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.selected != v || v.display.Revision != d.Revision {
			return
		}
		if !ok || f.pid != d.PID {
			c.lostLocked(v)
			c.changed()
			return
		}
		c.watchTargetLocked(v)
	})
}

// A fresh controller must have rendered its return and stop actions before we
// hide the workspace. An old acknowledgement can never hide a later session.
func (c *computerViews) phaseLocked(v *visualTurn, phase string, focus bool) {
	if v.handoff != nil {
		v.handoff.Stop()
		v.handoff = nil
	}
	v.display.Phase = phase
	v.display.Focus = focus
	v.display.Revision++
	v.control.Observing = phase != "preview"
	v.control.ReadyToken = ""
	if phase == "entering" {
		v.control.ReadyToken = rand.Text()
	}
	v.control.Collapsed = false
	if phase == "observing" {
		c.watchTargetLocked(v)
	}
	if phase == "entering" || phase == "hiding" {
		rev := v.display.Revision
		v.handoff = time.AfterFunc(3*time.Second, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.selected == v && v.display.Revision == rev {
				c.phaseLocked(v, "preview", false)
				c.changed()
			}
		})
	}
}
func (c *computerViews) Act(ctx context.Context, id, action string) error {
	c.mu.Lock()
	v := c.selected
	if v == nil || v.finished || id == "" || (action == "ready" && id != v.control.ReadyToken) || (action != "ready" && id != v.control.ID) {
		c.mu.Unlock()
		return automation.ErrRevoked
	}
	e := v.event
	switch action {
	case "stop":
		if v.control.Stopping {
			c.mu.Unlock()
			return nil
		}
		v.control.Stopping = true
		c.phaseLocked(v, "preview", false)
		c.changed()
		c.mu.Unlock()
		var err error
		if e.Engine == "official" {
			err = c.cancelTurn(ctx, e.Session, e.Turn)
		} else {
			err = c.stopUse(e.Session, e.Lifetime)
		}
		if err != nil {
			c.mu.Lock()
			v.control.Stopping = false
			c.changed()
			c.mu.Unlock()
		}
		return err
	case "observe":
		if !v.control.CanSwitch || v.control.Stopping || v.control.Observing || c.pages.Pending(v.surface) {
			c.mu.Unlock()
			return automation.ErrRevoked
		}
		c.phaseLocked(v, "entering", false)
	case "ready":
		if v.display.Phase != "entering" || c.pages.Pending(v.surface) {
			c.mu.Unlock()
			return nil
		}
		c.phaseLocked(v, "hiding", false)
	case "return":
		c.phaseLocked(v, "preview", true)
	case "expand":
		v.control.Dismissed = false
		delete(c.dismissed, v.target())
		v.expired = false
	case "fold":
		v.control.Collapsed = !v.control.Collapsed
	case "reveal":
		d := v.display
		c.mu.Unlock()
		if f, ok := visualFrame(d.WindowID); !ok || f.pid != d.PID || !revealComputerTarget(d.WindowID) {
			return errors.New("target unavailable")
		}
		return nil
	default:
		c.mu.Unlock()
		return automation.ErrRevoked
	}
	c.changed()
	c.mu.Unlock()
	return nil
}

func (c *computerViews) returnToWorkspace() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.selected; v != nil && v.control.Observing {
		c.phaseLocked(v, "preview", true)
		c.changed()
	}
}

func (c *computerViews) pageChanged(surface string, approval bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	instance, current, visible, ok := c.pages.Page(surface)
	for _, v := range c.turns {
		if v.surface != surface {
			continue
		}
		if !ok || current != v.event.Session || instance != v.instance {
			c.phaseLocked(v, "preview", false)
			v.surface = ""
			v.control.CanSwitch = false
			v.control.ID = rand.Text()
			v.display.ID = v.control.ID
			c.bindLocked(v)
		} else if approval && v.control.Observing {
			c.phaseLocked(v, "preview", true)
		}
	}
	if visible && (c.selected == nil || !c.selected.control.Observing) {
		if next := c.turns[current]; next != nil && !next.finished {
			c.bindLocked(next)
			c.selected = next
		}
	}
	if c.selected != nil {
		c.changed()
	}
}

func (c *computerViews) removeLocked(v *visualTurn) {
	for _, t := range []*time.Timer{v.idle, v.handoff, v.pointer} {
		if t != nil {
			t.Stop()
		}
	}
	delete(c.turns, v.event.Session)
	if c.selected == v {
		c.selected = nil
		for _, next := range c.turns {
			if !next.finished {
				c.selected = next
				break
			}
		}
	}
	c.changed()
}
func (c *computerViews) finishLocked(v *visualTurn, tail bool) {
	c.clearCursorLocked(v)
	c.animator.Post(map[string]any{"method": "clear", "owner": v.event.Generation + "/" + v.event.Session + "/" + v.event.Turn})
	if !tail || v.control.Stopping || v.control.Observing || v.expired {
		c.removeLocked(v)
		return
	}
	v.finished = true
	if v.idle != nil {
		v.idle.Stop()
	}
	v.idle = time.AfterFunc(10*time.Second, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.turns[v.event.Session] == v {
			c.removeLocked(v)
		}
	})
	c.changed()
}

func (c *computerViews) visual(ctx context.Context, e automation.VisualEvent) {
	if e.Kind == "reset" {
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, v := range c.turns {
			if v.event.Generation == e.Generation {
				c.finishLocked(v, false)
			}
		}
		for k := range c.dismissed {
			if k.generation == e.Generation {
				delete(c.dismissed, k)
			}
		}
		return
	}
	if e.Session == "" || e.Turn == "" {
		return
	}
	owner := e.Generation + "/" + e.Session + "/" + e.Turn
	var f frame
	var ok bool
	if e.Kind == "access" || e.Kind == "point" {
		f, ok = visualFrame(e.WindowID)
		if !ok || e.PID != 0 && e.PID != f.pid {
			return
		}
	}
	c.mu.Lock()
	v := c.turns[e.Session]
	if v != nil && (v.event.Generation != e.Generation || v.event.Turn != e.Turn || v.event.Lifetime != e.Lifetime) {
		if e.Kind != "access" {
			c.mu.Unlock()
			return
		}
		c.finishLocked(v, false)
		v = nil
	}
	if e.Kind == "ended" {
		if v != nil {
			c.finishLocked(v, e.Engine == "official")
		}
		c.mu.Unlock()
		return
	}
	if v != nil && v.finished {
		c.mu.Unlock()
		return
	}
	if e.Kind == "access" {
		c.mu.Unlock()
		// Validate ownership against the OS. A renderer cannot select a window.
		target, err := automation.InspectComputerTarget(f.pid, e.WindowID)
		if err != nil || target.Level == "blocked" {
			return
		}
		prefs, _ := c.prefs.Snapshot(ctx)
		c.mu.Lock()
		if c.turns[e.Session] != v || v != nil && (v.finished || v.control.Stopping) || ctx.Err() != nil {
			c.mu.Unlock()
			return
		}
		first := v == nil
		if first {
			id := rand.Text()
			v = &visualTurn{control: app.ComputerView{ID: id, Official: e.Engine == "official"}, display: computerDisplay{ID: id, Phase: "preview", Locale: string(prefs.Locale)}}
			c.turns[e.Session] = v
		}
		if e.Sequence > 0 && e.Sequence < v.event.Sequence {
			c.mu.Unlock()
			return
		}
		if v.display.WindowID != e.WindowID || v.display.PID != f.pid || v.created != target.Created {
			c.clearCursorLocked(v)
			v.created = target.Created
			v.display.WindowID = e.WindowID
			v.display.PID = f.pid
			collapsed := v.control.Collapsed
			c.phaseLocked(v, v.display.Phase, false)
			v.control.Collapsed = collapsed
		}
		if v.idle != nil {
			v.idle.Stop()
			v.idle = nil
		}
		v.event = e
		v.frame = f
		v.expired = false
		v.control.App = e.App
		if v.control.App == "" {
			v.control.App = target.App
		}
		v.display.App = v.control.App
		v.control.Action = e.Action
		if e.Title != "" {
			v.control.Title = e.Title
		}
		v.control.Dismissed = c.dismissed[v.target()]
		c.bindLocked(v)
		v.control.CanSwitch = v.surface != ""
		if c.selected == nil || c.selected.finished || (!c.selected.control.Observing && v.surface != "") {
			c.selected = v
		}
		if first && c.selected == v && v.surface != "" && !c.pages.Pending(v.surface) && prefs.Automation.Computer.DefaultView == "observe" {
			c.phaseLocked(v, "entering", false)
		}
		c.animator.Post(map[string]any{"method": "configure", "reducedMotion": e.ReducedMotion})
		c.changed()
		c.mu.Unlock()
		return
	}
	if v == nil || v.control.Stopping {
		c.mu.Unlock()
		return
	}
	if e.Kind == "status" {
		if e.Title != "" {
			v.control.Title = e.Title
		}
		if e.Summary != "" {
			v.control.Summary = e.Summary
		}
		v.event.PreviewBlocked = e.PreviewBlocked
		if v.event.ReducedMotion != e.ReducedMotion {
			v.event.ReducedMotion = e.ReducedMotion
			c.animator.Post(map[string]any{"method": "configure", "reducedMotion": e.ReducedMotion})
		}
		c.changed()
		c.mu.Unlock()
		return
	}
	if v.display.WindowID != e.WindowID || e.Sequence > 0 && e.Sequence < v.event.Sequence {
		c.mu.Unlock()
		return
	}
	window := strconv.FormatUint(e.WindowID, 10)
	if e.Kind == "settled" {
		if v.idle != nil {
			v.idle.Stop()
		}
		rev := v.event.Sequence
		v.idle = time.AfterFunc(time.Minute, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.turns[e.Session] == v && !v.finished && v.event.Sequence == rev {
				v.expired = true
				c.changed()
			}
		})
		v.control.Action = ""
		c.animator.Post(map[string]any{"method": "settle", "owner": owner, "window": window})
		c.changed()
		c.mu.Unlock()
		return
	}
	if e.Kind != "point" || v.display.PID != f.pid {
		c.mu.Unlock()
		return
	}
	x, y := e.X, e.Y
	if e.Engine == "auv" {
		x += e.WindowX - float64(f.left)
		y += e.WindowY - float64(f.top)
	}
	if !(x >= 0 && y >= 0 && x < float64(f.width) && y < float64(f.height)) {
		c.mu.Unlock()
		return
	}
	v.frame = f
	v.display.X = x
	v.display.Y = y
	c.watchCursorLocked(v, owner, window)
	v.display.Motion = nil
	v.display.Point = true
	v.fallback = false
	if v.pointer != nil {
		v.pointer.Stop()
	}
	var expiry *time.Timer
	expiry = time.AfterFunc(30*time.Second, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if v.pointer != expiry {
			return
		}
		c.clearCursorLocked(v)
		c.changed()
	})
	v.pointer = expiry
	c.mu.Unlock()
	err := c.animator.Send(ctx, map[string]any{"method": "point", "owner": owner, "window": window, "timeoutMs": 350, "pointer": map[string]any{"x": x, "y": y, "gesture": e.Gesture}})
	c.mu.Lock()
	defer c.mu.Unlock()
	if v.pointer == expiry && v.display.Motion == nil {
		v.fallback = err != nil && !errors.Is(err, animator.ErrPending)
		c.changed()
	}
}
