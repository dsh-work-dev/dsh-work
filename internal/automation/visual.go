package automation

import (
	"context"
	"encoding/json"
	"time"
)

// VisualEvent describes an engine-authorized operation, never an input request.
// Official points use the provider's window coordinates; for AUV add WindowX/Y
// to recover the desktop point before converting to the native visible frame.
type VisualEvent struct {
	Generation       string
	Session          string
	ActorSession     string
	Turn             string
	Lifetime         string
	Engine           string
	Kind             string
	App              string
	Action           string
	Title            string
	Summary          string
	WindowID         uint64
	PID              uint32
	Sequence         uint64
	X, Y             float64
	WindowX, WindowY float64
	Gesture          json.RawMessage
	ReducedMotion    bool
	PreviewBlocked   bool
}

// OnVisual registers a daemon-local observer. Only point may wait, until the
// context expires. The UI never supplies a target or approves delivery.
func (s *Service) OnVisual(f func(context.Context, VisualEvent)) {
	s.mu.Lock()
	s.visual = f
	s.mu.Unlock()
}

func (s *Service) showVisual(ctx context.Context, event VisualEvent) {
	s.mu.Lock()
	f := s.visual
	active := s.state.Generation == event.Generation && s.state.ComputerEngine == event.Engine &&
		s.state.CanChange && s.state.GatewayConnected && s.slots[Computer].state.Enabled
	if event.Engine == "auv" {
		g := s.computer
		active = active && g != nil && g.runCtx != nil && g.runCtx.Err() == nil &&
			g.owner.Session == event.Session && g.owner.Lifetime == event.Lifetime
		if active {
			turn := g.sessions[event.Session]
			active = turn == nil || turn.turn == event.Turn && turn.life == event.Lifetime && !turn.stopped
		}
	}
	s.mu.Unlock()
	if f == nil || ctx.Err() != nil || (!active && event.Kind != "reset" && event.Kind != "ended") {
		return
	}
	if event.Kind == "point" {
		bounded, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
		defer cancel()
		f(bounded, event)
		return
	}
	f(ctx, event)
}

func (s *Service) resetVisual(generation string) {
	if generation != "" {
		s.showVisual(context.Background(), VisualEvent{Kind: "reset", Generation: generation})
	}
}

// The adapter supplies only geometry. The permit owns identity and gesture.
type ComputerPoint struct {
	X, Y             float64
	WindowX, WindowY float64
}

type pointingResource interface {
	ExecuteWithPoint(context.Context, string, map[string]any, func(context.Context, ComputerPoint) error) (any, error)
}

func (s *Service) auvPointer(r Request, target ComputerTarget, visual VisualEvent) func(context.Context, ComputerPoint) error {
	return func(ctx context.Context, p ComputerPoint) error {
		visual.Kind = "access"
		s.showVisual(ctx, visual)
		visual.Kind = "point"
		visual.X, visual.Y, visual.WindowX, visual.WindowY = p.X, p.Y, p.WindowX, p.WindowY
		visual.Gesture = json.RawMessage(`{"kind":"move"}`)
		if r.Tool == "computer_click" {
			visual.Gesture = json.RawMessage(`{"kind":"click","count":1,"holdMs":0}`)
		}
		s.showVisual(ctx, visual)
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := s.inspectComputerTarget(target.PID, target.WindowID)
		if err != nil || current != target {
			return ErrRevoked
		}
		s.mu.Lock()
		valid := s.computerValidLocked(r) && sameComputerOwner(s.computer.owner, r)
		s.mu.Unlock()
		if !valid {
			return ErrRevoked
		}
		return ctx.Err()
	}
}
