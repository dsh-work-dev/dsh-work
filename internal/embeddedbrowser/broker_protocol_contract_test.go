package embeddedbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/automation/browsernative"
	"github.com/local/dsh-work/internal/supervisor"
)

// Failure injection here checks cleanup error contracts, not engine behavior.
type cleanupWorker struct {
	exited                       chan struct{}
	emptyErr, forceErr, closeErr error
	closed, forced               atomic.Int32
}

func (w *cleanupWorker) Events() <-chan supervisor.OutputEvent { return nil }
func (w *cleanupWorker) Exited() <-chan struct{}               { return w.exited }
func (w *cleanupWorker) ExitResult() supervisor.ExitResult {
	return supervisor.ExitResult{Started: true}
}
func (w *cleanupWorker) RequestStop(context.Context) error   { return nil }
func (w *cleanupWorker) ForceStop(context.Context) error     { w.forced.Add(1); return w.forceErr }
func (w *cleanupWorker) WaitEmpty(context.Context) error     { return w.emptyErr }
func (w *cleanupWorker) Diagnostics() supervisor.Diagnostics { return supervisor.Diagnostics{} }
func (w *cleanupWorker) Close() error                        { w.closed.Add(1); return w.closeErr }

type shutdownDrainWorker struct {
	*cleanupWorker
	waiting chan struct{}
	once    sync.Once
}

func (w *shutdownDrainWorker) Exited() <-chan struct{} {
	w.once.Do(func() { close(w.waiting) })
	return w.cleanupWorker.Exited()
}

func TestCleanupRetainsProcessTreeAndSupervisorErrors(t *testing.T) {
	exited := make(chan struct{})
	close(exited)
	emptyErr, forceErr, closeErr := errors.New("tree query failed"), errors.New("force failed"), errors.New("join failed")
	w := &cleanupWorker{exited: exited, emptyErr: emptyErr, forceErr: forceErr, closeErr: closeErr}
	b := &Broker{worker: w, routes: map[string]*route{}, done: make(chan struct{}), closed: make(chan struct{})}
	err := b.Close()
	for _, want := range []error{emptyErr, forceErr} {
		if !errors.Is(err, want) {
			t.Fatalf("cleanup lost %v: %v", want, err)
		}
	}
	if w.closed.Load() != 0 || w.forced.Load() != 1 || !b.CleanupPending() {
		t.Fatal("unproven tree join disposed its owner")
	}
	w.emptyErr = nil
	if retry := b.Close(); !errors.Is(retry, closeErr) || w.closed.Load() != 1 || !b.CleanupPending() {
		t.Fatal("worker join failure lost owner/history")
	}
	w.closeErr = nil
	if retry := b.Close(); !errors.Is(retry, closeErr) || w.closed.Load() != 2 || b.CleanupPending() {
		t.Fatal("retained supervisor join cannot be retried or lost its failure history")
	}
}

func TestDamagedProtocolTerminatesOwnedBroker(t *testing.T) {
	host, peer := net.Pipe()
	defer peer.Close()
	exited := make(chan struct{})
	close(exited)
	w := &cleanupWorker{exited: exited}
	b := &Broker{conn: host, worker: w, generation: "current", routes: map[string]*route{}, done: make(chan struct{}), closed: make(chan struct{})}
	go b.receive()
	if err := browsernative.WriteWireMessage(peer, map[string]any{"kind": "ready", "generation": "stale", "protocol": 1}); err != nil {
		t.Fatal(err)
	}
	var command struct{ Kind string }
	if err := browsernative.ReadWireMessage(peer, &command); err != nil || command.Kind != "shutdown" {
		t.Fatalf("terminal protocol cleanup: %s %v", command.Kind, err)
	}
	select {
	case <-b.Closed():
	case <-time.After(time.Second):
		t.Fatal("protocol failure retained live owner")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if w.closed.Load() != 1 {
		t.Fatal("protocol failure did not join worker")
	}
}

func TestRendererPauseRetainsOwnerAndAllowsControlRelease(t *testing.T) {
	host, peer := net.Pipe()
	defer peer.Close()
	exited := make(chan struct{})
	close(exited)
	w := &cleanupWorker{exited: exited}
	b := &Broker{conn: host, worker: w, generation: "current", routes: map[string]*route{}, done: make(chan struct{}), closed: make(chan struct{})}
	r := &route{broker: b, id: "owned", messages: make(chan json.RawMessage, 1), done: make(chan struct{})}
	b.routes[r.id] = r
	go b.receive()
	if err := browsernative.WriteWireMessage(peer, map[string]any{"kind": "fault", "generation": "current", "scope": "broker"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.Done():
	case <-time.After(time.Second):
		t.Fatal("pause did not invalidate control")
	}
	if w.closed.Load() != 0 || w.forced.Load() != 0 {
		t.Fatal("renderer uncertainty destroyed broker")
	}
	b.mu.Lock()
	retained := b.routes[r.id] == r
	b.mu.Unlock()
	if !retained {
		t.Fatal("pause dropped resource owner")
	}
	wires := make(chan string, 2)
	go func() {
		for {
			var m struct{ Kind string }
			if browsernative.ReadWireMessage(peer, &m) != nil {
				return
			}
			wires <- m.Kind
		}
	}()
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if got := <-wires; got != "release" {
		t.Fatalf("pause disposal: %s", got)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if got := <-wires; got != "shutdown" {
		t.Fatalf("owner shutdown: %s", got)
	}
}

// Exact protocol scheduling, not an engine substitute. The final native frame
// starts only after Close reaches its process-exit wait: old immediate pipe
// closure deterministically refuses that frame. EOF re-enters Close through the
// normal reader abort path while the first Close still owns closeMu.
func TestShutdownKeepsReaderUntilNativeExit(t *testing.T) {
	host, peer := net.Pipe()
	defer peer.Close()
	worker := &shutdownDrainWorker{cleanupWorker: &cleanupWorker{exited: make(chan struct{})}, waiting: make(chan struct{})}
	b := &Broker{conn: host, worker: worker, generation: "shutdown", routes: map[string]*route{}, done: make(chan struct{}), closed: make(chan struct{})}
	target := &OwnedTarget{broker: b, owner: "last-native-target"}
	target.register()
	go b.receive()
	native := make(chan error, 1)
	go func() {
		defer close(worker.exited)
		var command struct{ Kind string }
		if err := browsernative.ReadWireMessage(peer, &command); err != nil {
			native <- err
			return
		}
		if command.Kind != "shutdown" {
			native <- errors.New("shutdown was not dispatched")
			return
		}
		select {
		case <-b.done:
		default:
			native <- errors.New("shutdown preceded Agent invalidation")
			return
		}
		<-worker.waiting
		err := browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.closed", "generation": "shutdown", "owner": target.owner})
		native <- err
		peer.Close() // actual native exit closes its pipe; reader abort must not deadlock.
	}()
	finished := make(chan error, 1)
	go func() { finished <- b.Close() }()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown/receive EOF re-entry deadlocked")
	}
	if err := <-native; err != nil {
		t.Fatal("native final frame could not drain before process exit", err)
	}
	select {
	case <-target.nativeClosed:
	case <-time.After(time.Second):
		t.Fatal("last authenticated native frame was not received")
	}
	if worker.forced.Load() != 0 || worker.closed.Load() != 1 || b.CleanupPending() {
		t.Fatal("normal drain forced or retained process owner")
	}
	// Completed Close remains independently usable after the EOF abort goroutine.
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
}

// These injected wire failures establish cleanup ownership, not CEF behavior.
// The actual CEF cancellation/dispatch boundary is checked by the Windows gate.
func TestUnknownBeginOutcomeHasIndependentCleanupOwner(t *testing.T) {
	for _, confirm := range []bool{true, false} {
		t.Run(map[bool]string{true: "late-begin-ACK-lost-revoke-confirmed", false: "revoke-unconfirmed-terminal-owner"}[confirm], func(t *testing.T) {
			host, peer := net.Pipe()
			defer peer.Close()
			exited := make(chan struct{})
			close(exited)
			worker := &cleanupWorker{exited: exited}
			b := &Broker{conn: host, worker: worker, generation: "current", routes: map[string]*route{}, done: make(chan struct{}), closed: make(chan struct{})}
			defer b.Close()
			target := &OwnedTarget{broker: b, owner: "target"}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			revoked := make(chan struct{})
			protocolErrors := make(chan error, 1)
			go b.receive()
			go func() {
				for {
					var m struct{ Kind, Request string }
					if err := browsernative.ReadWireMessage(peer, &m); err != nil {
						return
					}
					switch m.Kind {
					case "target.begin":
						cancel() // Native may have applied it, ACK is lost.
					case "target.revoke":
						close(revoked)
						if confirm {
							if err := browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.result", "generation": "current", "request": m.Request, "result": map[string]any{}}); err != nil {
								protocolErrors <- err
								return
							}
						}
					case "shutdown":
						return
					}
				}
			}()
			_, err := target.BeginOwnedCall(ctx, automation.OwnedBrowserCall{Token: "unknown"})
			if !errors.Is(err, context.Canceled) {
				t.Fatal("caller cancellation lost", err)
			}
			select {
			case <-revoked:
			default:
				t.Fatal("no independent cleanup request")
			}
			if confirm {
				select {
				case <-b.done:
					t.Fatal("confirmed revoke destroyed retained document owner")
				default:
				}
			} else {
				if !strings.Contains(err.Error(), "CEF_GUARD_CLEANUP_UNCONFIRMED") {
					t.Fatal("unconfirmed cleanup reported success", err)
				}
				select {
				case <-b.Closed():
				case <-time.After(time.Second):
					t.Fatal("terminal cleanup owner did not close")
				}
				if worker.closed.Load() != 1 {
					t.Fatal("supervisor owner not joined")
				}
			}
			select {
			case err := <-protocolErrors:
				t.Fatal(err)
			default:
			}
		})
	}
}

func TestCommandObservationCorrelatesMetadataAndRetiresRoute(t *testing.T) {
	var events []ProtocolObservation
	observer := newCommandObserver(func(value ProtocolObservation) { events = append(events, value) })
	observer.command("private-route-a", json.RawMessage(`{"id":7,"method":"devtools.dispatch","params":[{},"Runtime.evaluate",{"expression":"secret page body"}]}`))
	observer.command("private-route-b", json.RawMessage(`{"id":7,"method":"devtools.dispatch","params":[{},"Page.getFrameTree"]}`))
	observer.accepted("private-route-a", 7, "Runtime.evaluate")
	observer.response("private-route-b", json.RawMessage(`{"id":7,"result":{"secret":"page body"}}`))
	observer.response("private-route-a", json.RawMessage(`{"id":7,"error":{"message":"private error body"}}`))
	if len(events) != 5 || events[0].Route == events[1].Route || events[3].Method != "Page.getFrameTree" || events[4].Method != "Runtime.evaluate" {
		t.Fatal(events)
	}
	for _, value := range events {
		if value.ID != 7 || value.At.IsZero() {
			t.Fatal(value)
		}
	}
	observer.command("private-route-a", json.RawMessage(`{"id":8,"method":"devtools.dispatch","params":[{},"Runtime.evaluate"]}`))
	observer.retire("private-route-a")
	n := len(events)
	observer.response("private-route-a", json.RawMessage(`{"id":8,"result":{}}`))
	observer.command("private-route-b", json.RawMessage(`{"id":9,"method":"devtools.dispatch","params":[{},"page URL\nsecret"]}`))
	if len(events) != n || len(observer.pending) != 0 {
		t.Fatal("retired or invalid metadata emitted", events)
	}
}
