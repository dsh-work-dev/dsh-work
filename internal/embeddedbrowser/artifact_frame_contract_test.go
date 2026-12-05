package embeddedbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/automation/browsernative"
	"github.com/local/dsh-work/internal/supervisor"
)

type retiredArtifactCensus struct{}

func (retiredArtifactCensus) OwnedProcesses(context.Context) ([]supervisor.ProcessLease, error) {
	return nil, errors.New("owned terminating process image unavailable")
}

type rendererExitObservation struct {
	supervisor.ProcessLease
	alive bool
}

func (p *rendererExitObservation) Alive() (bool, error) { return p.alive, nil }

// Deterministic protocol scheduling, not engine acceptance: the native bound
// and revoke ACK arrive only after the Open caller has canceled its context.
func TestCanceledArtifactInitializationConsumesLateACKAndClosesRoot(t *testing.T) {
	host, peer := net.Pipe()
	defer peer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := &Broker{conn: host, generation: "launch", routes: map[string]*route{}, artifacts: map[string]*Artifact{}, done: make(chan struct{}), closed: make(chan struct{}), observe: func(direction, method string) {
		if direction == "artifact" && method == "open-dispatched" {
			cancel()
		}
	}}
	go b.receive()
	retained := make(chan *Artifact, 1)
	peerErr := make(chan error, 1)
	go func() {
		var opened struct{ Kind, Lease, Partition string }
		if err := browsernative.ReadWireMessage(peer, &opened); err != nil {
			peerErr <- err
			return
		}
		b.mu.Lock()
		a := b.artifacts[opened.Lease]
		b.mu.Unlock()
		retained <- a
		var revoked struct{ Kind string }
		if err := browsernative.ReadWireMessage(peer, &revoked); err != nil {
			peerErr <- err
			return
		}
		if revoked.Kind != "artifact.revoke" {
			peerErr <- errors.New("cleanup did not dispatch revoke")
			return
		}
		for _, message := range []map[string]any{
			{"kind": "artifact.bound", "browser": 7},
			{"kind": "artifact.revoked", "closedBrowsers": 1, "closedFrames": 1, "liveFrames": 0, "partitionRetired": true},
		} {
			message["generation"] = "launch"
			message["lease"] = opened.Lease
			message["partition"] = opened.Partition
			if err := browsernative.WriteWireMessage(peer, message); err != nil {
				peerErr <- err
				return
			}
		}
		var stop struct{ Kind string }
		err := browsernative.ReadWireMessage(peer, &stop)
		if err == nil && stop.Kind != "shutdown" {
			err = errors.New("missing owner shutdown")
		}
		peerErr <- err
	}()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "index.html"), []byte("<!doctype html>"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.OpenArtifact(ctx, directory, "index.html"); !errors.Is(err, context.Canceled) {
		t.Fatal("lost caller cancellation", err)
	}
	if b.ArtifactCount() != 0 {
		t.Fatal("failed initializer retained artifact registry")
	}
	a := <-retained
	if a == nil {
		t.Fatal("missing real root owner")
	}
	if _, err := a.root.Open("index.html"); !errors.Is(err, os.ErrClosed) {
		t.Fatal("root remained open after late ACK", err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-peerErr:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("protocol fixture retained owner")
	}
}

func TestLiveJoinExcludesExitedRendererBeforeFault(t *testing.T) {
	process := &rendererExitObservation{alive: true}
	tracker := &rendererTracker{
		revision: 4, complete: true, frames: []FrameRecord{{Child: 7}},
		held: map[uint32]*rendererLease{
			7: {process: process, identity: RendererInstance{Child: 7, PID: 21, Started: 1}},
		},
	}
	if _, _, complete := tracker.snapshot(4, 0); !complete {
		t.Fatal("live renderer should establish the join")
	}
	process.alive = false
	instances, _, complete := tracker.snapshot(4, 0)
	if complete || len(instances) != 1 || !instances[0].Exited || tracker.held[7] == nil {
		t.Fatalf("expected an incomplete live join with retained exit evidence, got %v, %+v", complete, instances)
	}
}

// Deterministic ACK/last-main-event ordering; real chooser/engine evidence is
// TestLiveArtifactProductSelection, not this scheduling contract.
func TestArtifactRetirementRequiresACKAndFinalEmptyGraph(t *testing.T) {
	b := &Broker{done: make(chan struct{}), closed: make(chan struct{}), frames: &frameGraph{revision: 8, frames: map[string]FrameRecord{}, mains: map[frameTab]string{{owner: "artifact", tab: 1}: "old-frame"}}}
	r := &rendererTracker{broker: b, inventory: retiredArtifactCensus{}, held: map[uint32]*rendererLease{}, established: true}
	b.renderers = r
	r.beginArtifactRetirement("artifact")
	r.refresh()
	if b.ControlPaused() || !r.established || !r.joinUncertain {
		t.Fatal("pending retirement was faulted or treated as a reliable census")
	}
	r.finishArtifactRetirement("artifact")
	if !r.established || len(r.artifactRetiring) != 1 {
		t.Fatal("context ACK without final main-frame event reset continuity")
	}
	b.frames.mains = map[frameTab]string{}
	b.frames.revision++
	r.refresh()
	if b.ControlPaused() || r.established || r.complete || !r.joinUncertain || len(r.artifactRetiring) != 0 {
		t.Fatal("fully retired idle scope did not remain pending fresh census")
	}
	// A completed teardown is not an automatic recovery from an earlier fault.
	close(b.done)
	r.established = true
	r.beginArtifactRetirement("old-fault")
	r.finishArtifactRetirement("old-fault")
	if !r.established || !b.ControlPaused() {
		t.Fatal("artifact close cleared an existing fault")
	}
}

func TestFrameGraphRetainsDetachedDocumentAndRejectsMissingEvents(t *testing.T) {
	graph := &frameGraph{}
	frame := "5-00112233445566778899AABBCCDDEEFF"
	revision := uint64(0)
	apply := func(action string, attached bool) {
		t.Helper()
		revision++
		event := frameEvent{Revision: fmt.Sprint(revision), FaultEpoch: "0", Action: action, FrameRecord: FrameRecord{Owner: "own-target", Tab: 1, Browser: 1, Frame: frame, Document: "1", Main: true, Attached: attached}}
		raw, _ := json.Marshal(event)
		if e := graph.apply(raw); e != nil {
			t.Fatal(action, e)
		}
	}
	apply("created", false)
	revision++
	main, _ := json.Marshal(frameEvent{Revision: fmt.Sprint(revision), FaultEpoch: "0", Action: "main-changed", FrameRecord: FrameRecord{Owner: "own-target", Tab: 1, Browser: 1, Frame: frame, Main: true}})
	if e := graph.apply(main); e != nil {
		t.Fatal(e)
	}
	apply("attached", true)
	apply("detached", false)
	if node := graph.frames[frame]; node.Attached || node.Document != "1" || node.Child != 5 {
		t.Fatal("detached document association lost", node)
	}
	apply("attached", true)
	if graph.frames[frame].Document != "1" {
		t.Fatal("reattachment invented a new document")
	}
	before := graph.revision
	malformed, _ := json.Marshal(frameEvent{Revision: fmt.Sprint(before + 2), FaultEpoch: "0", Action: "destroyed", FrameRecord: graph.frames[frame]})
	if graph.apply(malformed) == nil || graph.revision != before || len(graph.frames) != 1 {
		t.Fatal("missing lifecycle event accepted")
	}
	apply("destroyed", false)
	if len(graph.frames) != 0 {
		t.Fatal("actual destruction retained live association")
	}
	revision++
	terminal, _ := json.Marshal(frameEvent{Revision: fmt.Sprint(revision), FaultEpoch: "0", Action: "main-changed", Previous: frame, FrameRecord: FrameRecord{Owner: "own-target", Tab: 1, Browser: 1, Main: true}})
	if e := graph.apply(terminal); e != nil || len(graph.mains) != 0 {
		t.Fatal("final main lifetime not removed", e)
	}
}

func TestFrameGraphTracksEachTabMainIndependently(t *testing.T) {
	graph := &frameGraph{}
	for tab := 1; tab <= 2; tab++ {
		frame := fmt.Sprintf("%X-00112233445566778899AABBCCDDEEFF", tab)
		created, _ := json.Marshal(frameEvent{Revision: fmt.Sprint(2*tab - 1), FaultEpoch: "0", Action: "created", FrameRecord: FrameRecord{Owner: "same-route", Tab: tab, Browser: tab, Frame: frame, Document: fmt.Sprint(tab), Main: true}})
		if err := graph.apply(created); err != nil {
			t.Fatal(err)
		}
		changed, _ := json.Marshal(frameEvent{Revision: fmt.Sprint(2 * tab), FaultEpoch: "0", Action: "main-changed", FrameRecord: FrameRecord{Owner: "same-route", Tab: tab, Browser: tab, Frame: frame, Main: true}})
		if err := graph.apply(changed); err != nil {
			t.Fatalf("tab %d initial main: %v", tab, err)
		}
	}
	if len(graph.mains) != 2 || graph.mains[frameTab{"same-route", 1}] == graph.mains[frameTab{"same-route", 2}] {
		t.Fatalf("two live tab mains missing: %+v", graph.mains)
	}
	wrongPrevious, _ := json.Marshal(frameEvent{Revision: "5", FaultEpoch: "0", Action: "main-changed", Previous: graph.mains[frameTab{"same-route", 1}], FrameRecord: FrameRecord{Owner: "same-route", Tab: 2, Browser: 2, Main: true}})
	if err := graph.apply(wrongPrevious); err == nil || err.Error() != "CEF_GRAPH_PREVIOUS_MAIN_REJECTED" || graph.revision != 4 {
		t.Fatalf("cross-tab previous main accepted: %v", err)
	}
}
