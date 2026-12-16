package desktopapp

import (
	"context"
	"io/fs"
	"sync/atomic"
	"time"

	"github.com/local/dsh-work/internal/computerpreview"
	"github.com/local/dsh-work/internal/daemon"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// One presenter per native workspace. The stream carries invalidations only;
// the view model never goes through the sandboxed document.
type workspaceComputerView struct {
	client    *daemon.Client
	surface   string
	app       *application.App
	assets    fs.FS
	window    *application.WebviewWindow
	panel     *computerpreview.Panel
	current   computerDisplay
	hide      func()
	restore   func(bool)
	hiddenID  string
	covered   bool
	returning bool
	wake      chan struct{}
	intent    atomic.Uint64
	closing   func() bool
}

func (p *workspaceComputerView) refresh() {
	p.intent.Add(1)
	select {
	case p.wake <- struct{}{}:
	default:
	}
}
func (p *workspaceComputerView) send(d computerDisplay, action string) {
	if d.ID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := p.client.Call(ctx, "ComputerWindowService", "Action", p.surface, []any{d.ID, d.Revision, action}, nil); err != nil {
			p.refresh()
		}
	}()
}
func (p *workspaceComputerView) watch(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.wake:
		}
		seq := p.intent.Load()
		read, cancel := context.WithTimeout(ctx, 2*time.Second)
		var d computerDisplay
		err := p.client.Call(read, "ComputerWindowService", "Current", p.surface, nil, &d)
		cancel()
		if err != nil {
			d = computerDisplay{}
		}
		application.InvokeAsync(func() {
			if ctx.Err() == nil && !p.closing() && p.intent.Load() == seq {
				p.apply(d)
			}
		})
	}
}

// The tray, a link or a second launch is an explicit return, even if it races a
// pending hide. Never navigate or create a second WebView during a handoff.
func (p *workspaceComputerView) userOpened() {
	p.intent.Add(1)
	application.InvokeAsync(func() {
		if p.closing() {
			return
		}
		p.hiddenID = ""
		p.returning = true
		p.refresh()
	})
}
func (p *workspaceComputerView) apply(d computerDisplay) {
	if p.window == nil {
		return
	}
	p.current = d
	if d.Phase == "preview" || d.ID == "" {
		p.returning = false
	}
	if p.hiddenID != "" && (p.hiddenID != d.ID || d.Phase == "preview") {
		p.hiddenID = ""
		p.restore(d.Focus)
	}
	if (!d.Preview || p.covered) && p.panel != nil {
		p.panel.Hide()
	}
	if d.ID == "" {
		return
	}
	if d.Phase != "preview" && (p.covered || p.returning) {
		p.send(d, "returned")
		return
	}
	f, exists := visualFrame(d.WindowID)
	if !exists || f.pid != d.PID {
		if p.panel != nil {
			p.panel.Hide()
		}
		if d.Preview || d.Phase != "preview" {
			p.send(d, "lost")
		}
		return
	}
	if d.Phase == "hiding" {
		if p.hiddenID == "" {
			if !p.window.IsVisible() || p.window.IsMinimised() {
				p.send(d, "returned")
				return
			}
			p.hiddenID = d.ID
			p.hide()
		}
		p.send(d, "hidden")
	} else if d.Phase == "observing" && p.hiddenID != d.ID {
		p.send(d, "returned")
	} else if d.Preview && !p.covered && p.window.IsVisible() && !p.window.IsMinimised() {
		if p.panel == nil {
			p.panel = computerpreview.New(p.app, p.window, p.assets, func(action string) { p.send(p.current, action) })
		}
		p.panel.Update(computerpreview.State{WindowID: d.WindowID, PID: d.PID, X: d.X, Y: d.Y, HasPoint: d.Point, Motion: d.Motion, Locale: d.Locale, App: d.App})
	}
}
