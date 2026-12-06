package embeddedbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/automation/browsernative"
)

func newFixturePresenter(t *testing.T, timeout time.Duration) (net.Conn, *Broker, *PresenterRegistry, context.Context) {
	t.Helper()
	host, peer := net.Pipe()
	t.Cleanup(func() { host.Close(); peer.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	if err := peer.SetDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatal(err)
	}
	b := &Broker{conn: host, generation: "fixture", done: make(chan struct{}), closed: make(chan struct{}), routes: map[string]*route{}, controls: map[string]chan controlResult{}}
	go b.receive()
	return peer, b, NewPresenterRegistry(b), ctx
}

func TestClipPresenterBounds(t *testing.T) {
	slot := SlotBounds{X: -8, Y: 30.25, Width: 90.75, Height: 70.25}
	const scale = 1.5
	for _, tt := range []struct {
		name  string
		inset float64
		want  PixelBounds
	}{
		{"fixed inset", 40, PixelBounds{X: 0, Y: 46, Width: 110, Height: 94}},
		{"scaled inset", 60, PixelBounds{X: 0, Y: 60, Width: 110, Height: 80}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := clipPresenterBounds(slot, 110, 140, scale, tt.inset); got != tt.want {
				t.Fatalf("native bounds = %+v, want %+v", got, tt.want)
			}
		})
	}
	slot.X = -100
	if got := clipPresenterBounds(slot, 110, 140, scale, 40); got.Width != 0 {
		t.Fatalf("slot fully outside viewport has visible width: %+v", got)
	}
}

func TestPresenterLayoutChangesOnNewDisplayRevision(t *testing.T) {
	bounds := PixelBounds{X: 20, Y: 70, Width: 500, Height: 400}
	p := &presentation{view: ViewState{Bounds: bounds, Visible: true, State: "ready"}}
	if !p.matchesLayout(bounds, true, 0) {
		t.Fatal("same display and bounds should reuse the acknowledged layout")
	}
	if p.matchesLayout(bounds, true, 1) {
		t.Fatal("a new display revision must submit the same bounds to native again")
	}
	p.displayRevision = 1
	p.view.State = "presentationFailed"
	if p.matchesLayout(bounds, true, 1) {
		t.Fatal("a failed native layout cannot be reused")
	}
}

func TestCoverPublishesPreviewOnlyAfterNativeHide(t *testing.T) {
	peer, b, r, ctx := newFixturePresenter(t, 3*time.Second)
	owner := PresenterPeer{PID: 42, Started: 1}
	p := &presentation{peer: owner, surface: "workbench", target: &OwnedTarget{broker: b, owner: "fixture-target"}, epoch: 5,
		view: ViewState{Visible: true, State: "ready", Epoch: "5", Lease: "same-view", Document: "same-document", Frame: "same-frame"}}
	r.views[presentationKey("workbench", "slot")] = p
	respond := func(kind string, result map[string]any, failure string) map[string]any {
		t.Helper()
		var request struct {
			Kind, Request, Route string
			Arguments            map[string]any
		}
		if err := browsernative.ReadWireMessage(peer, &request); err != nil {
			t.Fatal(err)
		}
		if request.Kind != kind || request.Route != "fixture-target" {
			t.Fatalf("unexpected command: %+v", request)
		}
		response := map[string]any{"kind": "target.result", "generation": "fixture", "request": request.Request, "result": result}
		if failure != "" {
			response["error"] = failure
		}
		if err := browsernative.WriteWireMessage(peer, response); err != nil {
			t.Fatal(err)
		}
		return request.Arguments
	}
	for _, attempt := range []struct{ epoch, failure string }{{"6", "CEF_FIXTURE_HIDE_FAILED"}, {"7", ""}} {
		type result struct {
			previews []Preview
			err      error
		}
		out := make(chan result, 1)
		go func() {
			previews, err := r.Cover(ctx, owner, "workbench")
			out <- result{previews, err}
		}()
		shot := respond("target.preview", map[string]any{"data": "fixture-pixels"}, "")
		if shot["view"] != "same-view" || shot["presentation"] != "5" || shot["document"] != "same-document" || shot["frame"] != "same-frame" {
			t.Fatalf("capture lost visible frame identity: %+v", shot)
		}
		if hide := respond("target.hide", nil, attempt.failure); hide["epoch"] != attempt.epoch {
			t.Fatalf("unexpected hide epoch: %+v", hide)
		}
		got := <-out
		if attempt.failure != "" {
			if got.err == nil || len(got.previews) != 0 || !p.view.Visible || p.view.Epoch != "5" {
				t.Fatalf("failed hide published a new state: %+v %+v", got, p.view)
			}
			continue
		}
		if got.err != nil || len(got.previews) != 1 || p.view.Visible || p.view.Epoch != "7" {
			t.Fatalf("acknowledged hide did not publish consistent state: %+v %+v", got, p.view)
		}
		if preview := got.previews[0]; preview.Slot != "slot" || preview.Lease != "same-view" || preview.Document != "same-document" || preview.Frame != "same-frame" {
			t.Fatalf("preview lost hidden view identity: %+v", preview)
		}
	}
}

func TestNativeOcclusionAcknowledgesDisabledPixelsWithoutPreview(t *testing.T) {
	peer, b, r, ctx := newFixturePresenter(t, time.Second)
	owner := PresenterPeer{PID: 42, Started: 1}
	bounds := PixelBounds{X: 120, Y: 80, Width: 480, Height: 300}
	p := &presentation{peer: owner, surface: "workbench", target: &OwnedTarget{broker: b, owner: "fixture-target"}, epoch: 5,
		view: ViewState{Visible: true, State: "ready", Epoch: "5", Bounds: bounds}}
	r.views[presentationKey("workbench", "slot")] = p
	for _, mode := range []struct {
		live  bool
		epoch string
	}{{true, "6"}, {false, "7"}} {
		done := make(chan error, 1)
		go func() {
			if mode.live {
				done <- r.OccludeNative(ctx, owner, "workbench")
			} else {
				done <- r.Hide(ctx, owner, "workbench")
			}
		}()
		var request struct {
			Kind, Request, Route string
			Arguments            map[string]any
		}
		if err := browsernative.ReadWireMessage(peer, &request); err != nil {
			t.Fatal(err)
		}
		if request.Kind != "target.hide" || request.Route != "fixture-target" || request.Arguments["epoch"] != mode.epoch ||
			(request.Arguments["keepPixels"] == true) != mode.live {
			t.Fatalf("unexpected native occlusion message: %+v", request)
		}
		response := map[string]any{"kind": "target.result", "generation": "fixture", "request": request.Request, "result": map[string]any{}}
		if err := browsernative.WriteWireMessage(peer, response); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if p.view.Visible || p.view.Epoch != mode.epoch || p.view.RetainedPixels != mode.live {
			t.Fatalf("incorrect state after native acknowledgement: %+v", p.view)
		}
		if p.matchesLayout(bounds, false, 0) == mode.live {
			t.Fatal("invisible cached geometry must not skip physically hiding retained pixels")
		}
	}
}

func TestUnderlayRetiresUnacknowledgedGuestBeforeReplacement(t *testing.T) {
	peer, b, r, ctx := newFixturePresenter(t, time.Second)
	r.liveUnderlay = true
	owner := PresenterPeer{PID: 42, Started: 1}
	old := &presentation{peer: owner, surface: "workbench", parent: 3, target: &OwnedTarget{broker: b, owner: "old"}, epoch: 1}
	current := &presentation{peer: owner, surface: "workbench", parent: 3, target: &OwnedTarget{broker: b, owner: "current"}, epoch: 1}
	r.views[presentationKey("workbench", "old")] = old
	r.views[presentationKey("workbench", "current")] = current
	exchange := func(kind, route, failure string) {
		t.Helper()
		var m struct{ Kind, Request, Route string }
		if err := browsernative.ReadWireMessage(peer, &m); err != nil {
			t.Fatal(err)
		}
		if m.Kind != kind || m.Route != route {
			t.Fatalf("wanted %s %s; got %+v", kind, route, m)
		}
		response := map[string]any{"kind": "target.result", "request": m.Request, "generation": "fixture"}
		if failure != "" {
			response["error"] = failure
		} else {
			response["result"] = map[string]any{}
		}
		if err := browsernative.WriteWireMessage(peer, response); err != nil {
			t.Fatal(err)
		}
	}
	bounds := PixelBounds{X: 60, Y: 70, Width: 500, Height: 400}
	result := make(chan error, 1)
	go func() { _, err := r.presentLocked(ctx, old, bounds, true, map[string]any{}); result <- err }()
	exchange("target.present", "old", "fixture-present-no-ack")
	if err := <-result; err == nil || old.view.Visible || !old.uncertainNative {
		t.Fatalf("failed Present lost its possible physical occupant: %v %+v", err, old.view)
	}
	go func() { result <- r.retireOverlapping(ctx, current, bounds) }()
	exchange("target.hide", "old", "fixture-hide-no-ack")
	if err := <-result; err == nil || !old.uncertainNative {
		t.Fatal("failed Hide released the slot")
	}
	go func() { result <- r.retireOverlapping(ctx, current, bounds) }()
	exchange("target.hide", "old", "")
	if err := <-result; err != nil || old.uncertainNative {
		t.Fatal("acknowledged Hide did not release the slot", err)
	}
}

func TestScopedUnderlayHideLeavesDisjointPaneAvailable(t *testing.T) {
	peer, b, r, ctx := newFixturePresenter(t, time.Second)
	owner := PresenterPeer{PID: 42, Started: 1}
	a := &presentation{peer: owner, parent: 6, surface: "workbench", epoch: 2, target: &OwnedTarget{broker: b, owner: "a"}, view: ViewState{Visible: true, Epoch: "2"}}
	bPane := &presentation{peer: owner, parent: 6, surface: "workbench", epoch: 7, target: &OwnedTarget{broker: b, owner: "b"}, view: ViewState{Visible: true, Epoch: "7"}}
	r.views[presentationKey("workbench", "a")] = a
	r.views[presentationKey("workbench", "b")] = bPane
	result := make(chan error, 1)
	go func() { result <- r.hideUnderlaySlots(ctx, owner, "workbench", 6, []string{"a"}) }()
	var command struct{ Kind, Request, Route string }
	if err := browsernative.ReadWireMessage(peer, &command); err != nil {
		t.Fatal(err)
	}
	if command.Kind != "target.hide" || command.Route != "a" {
		t.Fatalf("unrelated pane would lose input: %+v", command)
	}
	if err := browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.result", "generation": "fixture", "request": command.Request, "result": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if a.view.Visible || a.view.Epoch != "3" || !bPane.view.Visible || bPane.view.Epoch != "7" {
		t.Fatalf("unexpected scoped retirement: A=%+v B=%+v", a.view, bPane.view)
	}
}

func TestPausedPresentationHidesObsoleteGuestAndRetainsFailedOwner(t *testing.T) {
	for _, mode := range []string{"unmount", "resize"} {
		t.Run(mode, func(t *testing.T) {
			peer, b, r, ctx := newFixturePresenter(t, time.Second)
			b.invalidate(errors.New("CEF_RENDERER_SCOPE_UNCERTAIN"))
			target := &OwnedTarget{broker: b, owner: "owned"}
			owner := &drainOwner{done: make(chan struct{})}
			originalBounds := PixelBounds{X: 1, Y: 80, Width: 300, Height: 200}
			p := &presentation{target: target, owner: owner, view: ViewState{State: "ready", Visible: true, Lease: "same-lease", Document: "same-document", Bounds: originalBounds}}
			requested := originalBounds
			visible := false
			if mode == "resize" {
				requested.Width = 200
				visible = true
			}
			for attempt := 0; attempt < 2; attempt++ {
				result := make(chan error, 1)
				go func() { _, e := r.pausePresentationLocked(ctx, p, requested, visible); result <- e }()
				var command struct {
					Kind, Generation, Route, Request string
					Arguments                        map[string]any
				}
				if e := browsernative.ReadWireMessage(peer, &command); e != nil {
					t.Fatal(e)
				}
				if command.Kind != "target.hide" || command.Route != "owned" {
					t.Fatal("paused geometry issued control", command)
				}
				// No hide ACK yet: old visible state and owner remain.
				if !p.view.Visible || p.target != target || p.owner != owner {
					t.Fatal("unacknowledged hide claimed success")
				}
				response := map[string]any{"kind": "target.result", "generation": "fixture", "request": command.Request, "result": map[string]any{}}
				if attempt == 0 {
					response["error"] = "CEF_HIDE_INJECTED_FAILURE"
				}
				if e := browsernative.WriteWireMessage(peer, response); e != nil {
					t.Fatal(e)
				}
				e := <-result
				if attempt == 0 {
					if e == nil || !p.view.Visible {
						t.Fatal("failed hide lost actual visibility", e)
					}
				} else if e != nil || p.view.Visible {
					t.Fatal("retry failed", e, p.view)
				}
			}
			if p.view.State != "controlPaused" || p.view.Document != "same-document" || p.view.Lease != "same-lease" || p.view.Bounds != originalBounds || p.target != target || owner.closes.Load() != 0 {
				raw, _ := json.Marshal(p.view)
				t.Fatal("paused hide retired document or fabricated bounds", string(raw))
			}
		})
	}
}

func TestPresenterFrameEvidenceUsesTrustedReadyIdentityAndClearsOnLoad(t *testing.T) {
	peer, b, r, ctx := newFixturePresenter(t, time.Second)
	target := &OwnedTarget{broker: b, owner: "owned", nativeClosed: make(chan struct{})}
	p := &presentation{target: target, view: ViewState{Failure: "CEF_TARGET_NOT_READY"}}
	served := make(chan error, 1)
	go func() {
		for i, kind := range []string{"target.navigation", "target.state", "target.navigation"} {
			var command struct{ Kind, Request string }
			if err := browsernative.ReadWireMessage(peer, &command); err != nil {
				served <- err
				return
			}
			if command.Kind != kind {
				served <- fmt.Errorf("unexpected command %s", command.Kind)
				return
			}
			var result any = map[string]any{"url": "http://fixture.test/", "loading": i == 2}
			if kind == "target.state" {
				result = map[string]any{"brokerGeneration": "fixture", "target": "1", "frame": "5-TRUSTED-CEF-FRAME", "document": "2", "url": "http://fixture.test/", "viewVisible": true, "scopeEpoch": "1", "frameScopeReady": true}
			}
			if err := browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.result", "generation": "fixture", "request": command.Request, "result": result}); err != nil {
				served <- err
				return
			}
		}
		served <- nil
	}()
	if err := r.refreshLocked(ctx, p); err != nil || p.view.State != "ready" || p.view.Failure != "" || p.view.Frame != "5-TRUSTED-CEF-FRAME" {
		t.Fatal("trusted frame not projected", p.view, err)
	}
	if err := r.refreshLocked(ctx, p); err != nil || p.view.State != "loading" || p.view.Frame != "" {
		t.Fatal("loading view retained old frame", p.view, err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func TestPresenterUpdateKeepsNativeFailureAfterAcknowledgedGeometry(t *testing.T) {
	for _, test := range []struct {
		name           string
		navigation     map[string]any
		state, failure string
		visible        bool
	}{
		{
			name:       "native dialog restore failed",
			navigation: map[string]any{"result": map[string]string{"presentationFailure": "CEF_DIALOG_RESTORE_FAILED"}},
			state:      "presentationFailed", failure: "CEF_DIALOG_RESTORE_FAILED",
		},
		{
			name:       "navigation still unavailable",
			navigation: map[string]any{"error": "CEF_TARGET_NOT_READY"},
			state:      "loading", failure: "CEF_TARGET_NOT_READY", visible: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			peer, b, r, ctx := newFixturePresenter(t, time.Second)
			p := &presentation{
				epoch: 2, target: &OwnedTarget{broker: b, owner: "owned"},
				view: ViewState{Lease: "lease", State: "ready", URL: "https://fixture.test/", Frame: "old-frame",
					Visible: true, Epoch: "1", Popup: &WebPopup{}, Dialog: &WebDialog{}, PopupVisible: true, DialogVisible: true},
			}
			served := make(chan error, 1)
			go func() {
				for _, kind := range []string{"target.present", "target.navigation"} {
					var command struct {
						Kind, Route, Request string
						Arguments            struct {
							Epoch   string
							Bounds  PixelBounds
							Visible bool
						}
					}
					if err := browsernative.ReadWireMessage(peer, &command); err != nil {
						served <- err
						return
					}
					if command.Kind != kind || command.Route != "owned" {
						served <- fmt.Errorf("unexpected command %s for %s", command.Kind, command.Route)
						return
					}
					if kind == "target.present" && (!command.Arguments.Visible || command.Arguments.Epoch != "2" || command.Arguments.Bounds != (PixelBounds{Width: 400, Height: 300})) {
						served <- fmt.Errorf("invalid presentation arguments: %+v", command.Arguments)
						return
					}
					response := map[string]any{"kind": "target.result", "generation": "fixture", "request": command.Request}
					if kind == "target.navigation" {
						for key, value := range test.navigation {
							response[key] = value
						}
					}
					if err := browsernative.WriteWireMessage(peer, response); err != nil {
						served <- err
						return
					}
				}
				served <- nil
			}()
			bounds := PixelBounds{Width: 400, Height: 300}
			view, err := r.presentLocked(ctx, p, bounds, true, map[string]any{})
			if wireErr := <-served; wireErr != nil {
				t.Fatal(wireErr)
			}
			if err != nil || view.State != test.state || view.Failure != test.failure || view.Visible != test.visible ||
				view.Epoch != "2" || view.Bounds != bounds || view.URL != "https://fixture.test/" || view.Lease != "lease" || view.Frame != "" {
				t.Fatalf("wrong state after native presentation acknowledgement: %+v (%v)", view, err)
			}
			if view.Popup != nil || view.Dialog != nil || view.PopupVisible || view.DialogVisible {
				t.Fatal("failed presentation retained an interactive overlay")
			}
		})
	}
}

// Registry ordering qualification; actual HWND/CEF evidence remains a separate gate.
func TestWindowRetirementSerializesTargetCreation(t *testing.T) {
	peer := PresenterPeer{PID: 7, Started: 9}
	w := &presenterWindow{peer: peer, parent: 11, lease: "window-lease", done: make(chan struct{})}
	r := &PresenterRegistry{windows: map[string]*presenterWindow{"workspace": w}, views: map[string]*presentation{}}
	locked, e := r.lockWindow(peer, "workspace", 11, "window-lease")
	if e != nil {
		t.Fatal(e)
	}
	started, finished := make(chan struct{}), make(chan error, 1)
	go func() { close(started); finished <- r.CloseWindow(context.Background(), peer, "workspace") }()
	<-started
	select {
	case e := <-finished:
		t.Fatalf("retired while creation owned serial: %v", e)
	default:
	}
	p := &presentation{peer: peer, surface: "workspace", view: ViewState{State: "ready"}}
	r.mu.Lock()
	r.views["workspace/slot"] = p
	r.mu.Unlock()
	locked.serial.Unlock()
	select {
	case e := <-finished:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("retirement blocked")
	}
	if p.view.State != "NeedsReload" || !p.cleaned {
		t.Fatal("retirement missed newly created view")
	}
	if _, e := r.Update(context.Background(), peer, "workspace", 11, "window-lease", "late", "https://example.test", SlotBounds{}, 1, true, 0); e == nil {
		t.Fatal("retired window accepted late Update")
	}
	if r.get("workspace", "late") != nil {
		t.Fatal("late Update created target owner")
	}
	w.closed = false
	w.lease = "new-lease"
	if _, e := r.lockWindow(peer, "workspace", 11, "window-lease"); e == nil {
		t.Fatal("old actual window lease accepted")
	}
}

// Controlled registry-state negatives; actual OS/native acceptance remains the
// separately recorded live presenter gate.
func TestOwnedWindowViewSelectionRejectsForeignAndRetiredLease(t *testing.T) {
	peer := PresenterPeer{PID: 7, Started: 9}
	broker := &Broker{}
	target := &OwnedTarget{broker: broker}
	w := &presenterWindow{peer: peer, parent: 11, lease: "window"}
	p := &presentation{peer: peer, view: ViewState{Lease: "view", Visible: true, State: "ready"}, target: target}
	views := &PresenterRegistry{windows: map[string]*presenterWindow{"workspace": w}, views: map[string]*presentation{"workspace/slot": p}}
	i := &instancePresenter{peer: peer, views: views, broker: broker}
	r := &InstancePresenterRegistry{surfaces: map[string]*instancePresenter{"workspace": i}}
	if got, err := r.OwnedWindowViewTarget(peer, "workspace", 11, "window", "slot", "view"); err != nil || got != target {
		t.Fatal(got, err)
	}
	for _, test := range []struct {
		name         string
		peer         PresenterPeer
		surface      string
		parent       uintptr
		window, view string
	}{
		{"other UI", PresenterPeer{PID: 8, Started: 9}, "workspace", 11, "window", "view"},
		{"PID reused", PresenterPeer{PID: 7, Started: 10}, "workspace", 11, "window", "view"},
		{"foreign surface", peer, "workspace-other", 11, "window", "view"},
		{"old window", peer, "workspace", 11, "retired-window", "view"},
		{"wrong HWND", peer, "workspace", 12, "window", "view"},
		{"old view", peer, "workspace", 11, "window", "retired-view"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := r.OwnedWindowViewTarget(test.peer, test.surface, test.parent, test.window, "slot", test.view); err == nil {
				t.Fatal("selection admitted")
			}
		})
	}
	p.view.Visible = false
	if _, err := r.OwnedWindowViewTarget(peer, "workspace", 11, "window", "slot", "view"); err == nil {
		t.Fatal("hidden target admitted")
	}
	p.view.Visible = true
	w.closed = true
	if _, err := r.OwnedWindowViewTarget(peer, "workspace", 11, "window", "slot", "view"); err == nil {
		t.Fatal("retired native window admitted")
	}
}
