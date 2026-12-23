//go:build darwin && arm64 && cgo && nativefixture && !server

package desktopapp

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/animator"
	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/dshinteraction"
	"github.com/local/dsh-work/internal/settings"
)

// The source is an independent, offscreen AppKit application. Only visual
// events are supplied by the test. No tool input or recording request is sent.
func TestLiveMacComputerViews(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	dir := t.TempDir()
	pid, window, clicks := openAUVButtonFixture(t, ctx, dir, true)
	// AppKit publishes its window number before WindowServer necessarily
	// lists that window as ordered on the current Space.
	f, ok := visualFrame(window)
	for deadline := time.Now().Add(2 * time.Second); !ok && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		f, ok = visualFrame(window)
	}
	if !ok || f.pid != pid || f.left+f.width >= 0 || f.width != 320 || f.height != 200 {
		t.Fatalf("unexpected source: %+v", f)
	}
	target, err := automation.InspectComputerTarget(pid, window)
	if err != nil || target.Level != "full" || target.PID != pid || target.WindowID != window {
		t.Fatalf("offscreen source not eligible: %+v %v", target, err)
	}
	t.Run("panel", func(t *testing.T) {
		path := buildMacPreview(t, ctx)
		out, err := exec.CommandContext(ctx, path, fmt.Sprint(pid), fmt.Sprint(window), "../animator/agent-pointer.png").CombinedOutput()
		if err != nil {
			t.Fatalf("preview: %v\n%s", err, out)
		}
		t.Logf("%s", out)
	})
	for _, engine := range []string{"official", "auv"} {
		t.Run(engine, func(t *testing.T) {
			prefs, err := settings.New(settings.Config{Path: filepath.Join(t.TempDir(), "settings.json")})
			if err != nil {
				t.Fatal(err)
			}
			pages := dshinteraction.New()
			if err := pages.Report("workspace", dshinteraction.Report{Instance: "page", Current: "owned", Visible: true}); err != nil {
				t.Fatal(err)
			}
			var stopped []string
			c := &computerViews{
				pages: pages, preferred: func() string { return "workspace" }, prefs: prefs, animator: animator.New(),
				turns: map[string]*visualTurn{}, dismissed: map[viewTarget]bool{}, updates: make(chan struct{}, 1),
				cancelTurn: func(_ context.Context, session, turn string) error {
					stopped = append(stopped, session+"/"+turn)
					return nil
				},
				stopUse: func(session, life string) error { stopped = append(stopped, session+"/"+life); return nil },
			}
			defer c.animator.Close()
			defer c.visual(ctx, automation.VisualEvent{Generation: "g", Kind: "reset"})
			backend := automation.New(prefs, nil)
			defer backend.Close()
			binding := app.NewAutomationService(backend)
			app.SetComputerViews(binding, c)
			controller := app.LocalClientContext(ctx, "computer-control")
			view := func() app.ComputerView {
				t.Helper()
				panel, err := binding.GetComputerControl(controller)
				if err != nil {
					t.Fatal(err)
				}
				return panel.View
			}
			service := &computerWindowService{views: c}
			workspace := app.LocalClientContext(ctx, "workspace")
			current := func() computerDisplay {
				t.Helper()
				d, err := service.Current(workspace)
				if err != nil {
					t.Fatal(err)
				}
				return d
			}
			action := func(d computerDisplay, action string) {
				t.Helper()
				if err := service.Action(workspace, d.ID, d.Revision, action); err != nil {
					t.Fatal(action, err)
				}
			}
			control := func(id, action string) {
				t.Helper()
				if err := binding.ComputerViewAction(controller, id, action); err != nil {
					t.Fatal(action, err)
				}
			}
			e := automation.VisualEvent{
				Generation: "g", Session: "owned", Turn: "turn", Engine: engine,
				WindowID: window, Kind: "access", Sequence: 1, Action: "scroll",
			}
			wantStop := "owned/next"
			if engine == "auv" {
				e.PID, e.Lifetime = pid, "lease"
				wantStop = "owned/lease"
			}
			c.visual(ctx, e)
			d := current()
			if !d.Preview || d.WindowID != window || d.PID != pid || d.ID == "" {
				t.Fatalf("preview missing: %+v", d)
			}
			if other, err := service.Current(app.LocalClientContext(ctx, "workspace-2")); err != nil || other != (computerDisplay{}) {
				t.Fatalf("another workspace received target: %+v %v", other, err)
			}
			if err := binding.ComputerViewAction(workspace, d.ID, "stop"); err == nil {
				t.Fatal("workspace used a control-only action")
			}
			e.Kind, e.X, e.Y = "point", 160, 100
			e.Gesture = []byte(`{"kind":"move"}`)
			if engine == "auv" {
				e.WindowX, e.WindowY = float64(f.left)+5, float64(f.top)+10
				e.X, e.Y = 155, 90
			}
			c.visual(ctx, e)
			if d := current(); !d.Point || d.X != 160 || d.Y != 100 {
				t.Fatalf("pointer not in window coordinates: %+v", d)
			}
			e.Kind = "settled"
			c.visual(ctx, e)
			if view().Action != "" || !current().Preview {
				t.Fatal("settled operation did not keep its preview")
			}
			action(d, "dismiss")
			if current().Preview || !view().Dismissed {
				t.Fatal("dismiss kept preview")
			}
			control(d.ID, "expand")
			if !current().Preview {
				t.Fatal("reopen lost preview")
			}
			action(current(), "observe")
			token := view().ReadyToken
			if token == "" || current().Phase != "entering" || current().Preview {
				t.Fatal("workspace should wait for controls")
			}
			control(token, "ready")
			if current().Phase != "hiding" || !errors.Is(binding.ComputerViewAction(controller, token, "ready"), automation.ErrRevoked) {
				t.Fatal("expected single-use ready acknowledgement")
			}
			action(current(), "hidden")
			control(d.ID, "fold")
			if current().Phase != "observing" || !view().Collapsed {
				t.Fatal("fold lost watch")
			}
			control(d.ID, "return")
			if d := current(); !d.Preview || !d.Focus || view().Collapsed {
				t.Fatalf("return did not restore preview: %+v", d)
			}
			action(current(), "observe")
			pending := view().ReadyToken
			if err := pages.Report("workspace", dshinteraction.Report{Instance: "page", SessionID: "owned", Kind: "approval", Key: "request"}); err != nil {
				t.Fatal(err)
			}
			c.pageChanged("workspace", true)
			if view().Observing || current().Preview || !current().Focus || !errors.Is(binding.ComputerViewAction(controller, pending, "ready"), automation.ErrRevoked) {
				t.Fatal("pending approval did not interrupt handoff")
			}
			if err := pages.Report("workspace", dshinteraction.Report{Instance: "page", SessionID: "owned"}); err != nil {
				t.Fatal(err)
			}
			c.pageChanged("workspace", false)
			if _, err := prefs.SetComputerView(ctx, "observe"); err != nil {
				t.Fatal(err)
			}
			if !current().Preview {
				t.Fatal("default changed current turn")
			}
			e.Turn, e.Kind, e.Gesture = "next", "access", nil
			c.visual(ctx, e)
			next := current()
			if next.Phase != "entering" || next.ID == d.ID || !errors.Is(binding.ComputerViewAction(controller, d.ID, "stop"), automation.ErrRevoked) {
				t.Fatal("new turn did not replace previous controls")
			}
			control(view().ReadyToken, "ready")
			action(current(), "hidden")
			control(next.ID, "stop")
			if len(stopped) != 1 || stopped[0] != wantStop || current().Preview || view().Observing {
				t.Fatalf("stop did not restore workspace or targeted wrong operation: %v", stopped)
			}
			e.Kind = "ended"
			c.visual(ctx, e)
			if current().ID != "" || view().ID != "" {
				t.Fatal("stopped turn kept controls")
			}
		})
	}
	if clicks(t) != 0 {
		t.Fatal("preview delivered input")
	}
}

func buildMacPreview(t *testing.T, ctx context.Context) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "preview")
	cmd := exec.CommandContext(ctx, "clang", "-fobjc-arc", "-fblocks",
		"-framework", "Cocoa", "-framework", "QuartzCore", "-framework", "AVFoundation",
		"-framework", "ScreenCaptureKit", "-framework", "CoreMedia", "-framework", "CoreVideo",
		"testdata/computer-preview.m", "-o", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build preview: %v\n%s", err, out)
	}
	return path
}
