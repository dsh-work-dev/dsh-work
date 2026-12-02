package embeddedbrowser

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/automation/browsernative"
)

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
	host, peer := net.Pipe()
	t.Cleanup(func() { host.Close(); peer.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := peer.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	b := &Broker{conn: host, generation: "fixture", done: make(chan struct{}), closed: make(chan struct{}), controls: map[string]chan controlResult{}}
	go b.receive()
	r := NewPresenterRegistry(b)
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
	host, peer := net.Pipe()
	t.Cleanup(func() { host.Close(); peer.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := peer.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	b := &Broker{conn: host, generation: "fixture", done: make(chan struct{}), closed: make(chan struct{}), controls: map[string]chan controlResult{}}
	go b.receive()
	r := NewPresenterRegistry(b)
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
	host, peer := net.Pipe()
	t.Cleanup(func() { host.Close(); peer.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := peer.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	b := &Broker{conn: host, generation: "fixture", done: make(chan struct{}), closed: make(chan struct{}), controls: map[string]chan controlResult{}}
	go b.receive()
	r := NewPresenterRegistry(b)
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
	host, peer := net.Pipe()
	t.Cleanup(func() { host.Close(); peer.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := peer.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	b := &Broker{conn: host, generation: "fixture", done: make(chan struct{}), closed: make(chan struct{}), controls: map[string]chan controlResult{}}
	go b.receive()
	r := NewPresenterRegistry(b)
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
