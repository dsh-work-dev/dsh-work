package embeddedbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/automation/browsernative"
	"github.com/local/dsh-work/internal/lifecycle"
)

func instanceStoreLock(dir string) (io.Closer, error) {
	return app.AcquireManagerProcessLock(filepath.Join(dir, "instance.json"))
}

type retainedProfile struct{ closes int }

func (p *retainedProfile) Close() error { p.closes++; return nil }

type drainOwner struct {
	closes atomic.Int32
	done   chan struct{}
}

func (o *drainOwner) Done() <-chan struct{} { return o.done }
func (o *drainOwner) Close() error          { o.closes.Add(1); return nil }

func newDrainTestBroker(t *testing.T) (net.Conn, *cleanupWorker, *Broker, *OwnedTarget) {
	t.Helper()
	host, peer := net.Pipe()
	exited := make(chan struct{})
	close(exited)
	worker := &cleanupWorker{exited: exited}
	b := &Broker{conn: host, generation: "current", worker: worker, done: make(chan struct{}), closed: make(chan struct{}), routes: map[string]*route{}}
	target := &OwnedTarget{broker: b, owner: "target"}
	target.register()
	go b.receive()
	t.Cleanup(func() { peer.Close(); b.Close() })
	return peer, worker, b, target
}

func TestInstanceStorePersistentIDsAndSafeDescriptors(t *testing.T) {
	root := t.TempDir()
	s, e := OpenInstanceStore(root, instanceStoreLock)
	if e != nil {
		t.Fatal(e)
	}
	a, e := s.Resolve("default")
	if e != nil {
		t.Fatal(e)
	}
	b, e := s.Resolve("candidate-2")
	if e != nil {
		t.Fatal(e)
	}
	if a.ID == b.ID || a.Profile == b.Profile {
		t.Fatal("instances share profile")
	}
	if _, e := OpenInstanceStore(root, instanceStoreLock); e == nil {
		t.Fatal("second store owner admitted")
	}
	if e := s.Remember(a, TabDescriptor{Slot: "session/tab", URL: "https://example.test/path?token=secret#private", Title: "A"}); e != nil {
		t.Fatal(e)
	}
	if e := s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e = OpenInstanceStore(root, instanceStoreLock)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	again, e := s.Resolve("default")
	if e != nil || again != a {
		t.Fatalf("identity changed: %+v %v", again, e)
	}
	rows, e := s.Descriptors(a)
	if e != nil || len(rows) != 1 || rows[0].URL != "https://example.test/path" {
		t.Fatalf("safe description: %+v %v", rows, e)
	}
	if _, e := s.Resolve("../../escape"); e == nil {
		t.Fatal("untrusted key accepted")
	}
}

func TestArtifactDescriptorContainsNoRootOrLiveOrigin(t *testing.T) {
	s, err := OpenInstanceStore(t.TempDir(), instanceStoreLock)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	config, err := s.Resolve("artifact")
	if err != nil {
		t.Fatal(err)
	}
	d := TabDescriptor{Slot: "session/artifact/tab", ArtifactName: "index.html", Title: "Own local artifact"}
	if err = s.Remember(config, d); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Descriptors(config)
	if err != nil || len(rows) != 1 || rows[0] != d {
		t.Fatal(rows, err)
	}
	for _, bad := range []TabDescriptor{
		{Slot: d.Slot, ArtifactName: "index.html", URL: "http://old.artifact.localhost/index.html"},
		{Slot: d.Slot, ArtifactName: "../index.html"},
		{Slot: d.Slot, ArtifactName: `C:\private\index.html`},
	} {
		if _, err = safeDescriptor(bad); err == nil {
			t.Fatal("unsafe artifact descriptor", bad)
		}
	}
}

// These are owner-state failure injections, not native/browser acceptance.
func TestInstancePausedBrokerCannotRestartFromNewTabOrRecovery(t *testing.T) {
	w := &cleanupWorker{exited: make(chan struct{})}
	b := &Broker{worker: w, done: make(chan struct{}), closed: make(chan struct{}), routes: map[string]*route{}}
	b.invalidate(errors.New("CEF_RENDERER_SCOPE_UNCERTAIN"))
	starts := 0
	i := &instancePresenter{peer: PresenterPeer{PID: 7, Started: 11}, broker: b, views: NewPresenterRegistry(b)}
	owner := &drainOwner{done: make(chan struct{})}
	target := &OwnedTarget{broker: b}
	p := &presentation{peer: i.peer, owner: owner, target: target, view: ViewState{State: "ready", Lease: "retained", Target: "2", Document: "document-before-pause", Frame: "5-CEF-FRAME", Visible: true}}
	i.views.views["workspace/old-slot"] = p
	r := &InstancePresenterRegistry{surfaces: map[string]*instancePresenter{"workspace": i}, config: InstanceRegistryConfig{StartBroker: func(context.Context, InstanceConfig) (*Broker, error) {
		starts++
		return nil, errors.New("unexpected restart")
	}}}
	for _, call := range []func() error{
		func() error {
			_, e := r.Update(context.Background(), i.peer, "workspace", 1, "lease", "new-slot", "https://example.test", SlotBounds{}, 1, true, 0)
			return e
		},
		func() error {
			_, e := r.Recover(context.Background(), i.peer, "workspace", 1, "lease", "old-slot", "")
			return e
		},
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "CEF_BROKER_CONTROL_PAUSED") {
			t.Fatal("paused entry changed owner", err)
		}
	}
	if starts != 0 || w.closed.Load() != 0 || w.forced.Load() != 0 {
		t.Fatal("paused browser was destroyed or replaced")
	}
	r.markPausedLocked(i)
	view, err := i.views.State(context.Background(), i.peer, "workspace", "old-slot")
	if err != nil || view.State != "controlPaused" || view.Document != "document-before-pause" || view.Frame != "5-CEF-FRAME" || view.Target != "2" || view.Lease != "retained" || p.target != target || p.owner != owner || owner.closes.Load() != 0 {
		t.Fatal("pause retired or misreported healthy page", view, err)
	}
	r.markLostLocked(i)
	if p.view.Frame != "" {
		t.Fatal("terminal descriptor retained old frame identity")
	}
	select {
	case <-b.Closed():
		t.Fatal("pause became terminal cleanup")
	default:
	}
}

func TestInstanceRetainsProfileUntilExplicitTreeJoin(t *testing.T) {
	exited := make(chan struct{})
	close(exited)
	w := &cleanupWorker{exited: exited, emptyErr: errors.New("tree still active")}
	b := &Broker{worker: w, done: make(chan struct{}), closed: make(chan struct{}), routes: map[string]*route{}}
	profile := &retainedProfile{}
	i := &instancePresenter{broker: b, profile: profile}
	r := &InstancePresenterRegistry{instances: map[string]*instancePresenter{"current": i}}
	if e := r.retireLocked(i, true); e == nil || !b.CleanupPending() || i.broker != b || i.profile != io.Closer(profile) || profile.closes != 0 || w.closed.Load() != 0 {
		t.Fatal("pending tree lost retry/profile owner", e)
	}
	w.emptyErr = nil
	// A historical failure remains reportable even when the retained retry joins.
	if e := r.retireLocked(i, true); e == nil || b.CleanupPending() || i.broker != nil || i.profile != nil || profile.closes != 1 || w.closed.Load() != 1 {
		t.Fatal("profile did not release only after successful join", e)
	}
}

func TestCompletedInstanceCleanupKeepsAbnormalResult(t *testing.T) {
	exited := make(chan struct{})
	close(exited)
	failure := errors.New("supervisor join failed")
	w := &cleanupWorker{exited: exited, closeErr: failure}
	b := &Broker{worker: w, done: make(chan struct{}), closed: make(chan struct{}), routes: map[string]*route{}}
	i := &instancePresenter{broker: b, profile: &retainedProfile{}}
	r := &InstancePresenterRegistry{instances: map[string]*instancePresenter{"current": i}}
	if err := r.retireLocked(i, true); !errors.Is(err, failure) || r.CleanupComplete() {
		t.Fatal("incomplete close lost owner/failure", err)
	}
	w.closeErr = nil
	if err := r.retireLocked(i, true); !errors.Is(err, failure) || !r.CleanupComplete() {
		t.Fatal("successful join lost abnormal result or remained unfinishable", err)
	}
	if err := r.Close(); !errors.Is(err, failure) || !strings.Contains(err.Error(), "CEF_CLEANUP_COMPLETED_ABNORMALLY") || !r.CleanupComplete() {
		t.Fatal("later close falsely reported normal cleanup", err)
	}
}

func TestLongTitleAndFailedDescriptorWriteRemainRecoverable(t *testing.T) {
	store, err := OpenInstanceStore(t.TempDir(), instanceStoreLock)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	c, err := store.Resolve("current")
	if err != nil {
		t.Fatal(err)
	}
	// A real transient filesystem failure, not an injected success fallback.
	if err = os.WriteFile(c.directory, []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	p := &presentation{surface: "workspace", view: ViewState{URL: "https://example.test/path", Title: strings.Repeat("粤", 500) + "\x00"}}
	i := &instancePresenter{config: c, profile: &retainedProfile{}, views: &PresenterRegistry{views: map[string]*presentation{"workspace/slot": p}}}
	r := &InstancePresenterRegistry{config: InstanceRegistryConfig{Store: store}, instances: map[string]*instancePresenter{"current": i}}
	if err = r.retireLocked(i, false); err == nil || i.retired || i.profile == nil {
		t.Fatal("failed descriptor write irreversibly retired live instance", err)
	}
	if err = os.Remove(c.directory); err != nil {
		t.Fatal(err)
	}
	if err = r.retireLocked(i, false); err != nil || !i.retired || !r.CleanupComplete() {
		t.Fatal("descriptor persistence/close could not retry", err)
	}
	rows, err := store.Descriptors(c)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if !utf8.ValidString(rows[0].Title) || len(rows[0].Title) > 1024 || strings.ContainsRune(rows[0].Title, 0) || len(rows[0].Title) < 1021 {
		t.Fatalf("unsafe/invalid normalized title: bytes=%d", len(rows[0].Title))
	}
}

// Injected wire sequencing checks owners/signals only, not CEF lifecycle.
func TestPresenterDrainFailureKeepsStreamAndRetryOwner(t *testing.T) {
	for _, windowOnly := range []bool{false, true} {
		name := "registry"
		if windowOnly {
			name = "window"
		}
		t.Run(name, func(t *testing.T) { testPresenterDrainFailure(t, windowOnly) })
	}
}

func testPresenterDrainFailure(t *testing.T, windowOnly bool) {
	peer, _, b, target := newDrainTestBroker(t)
	nativeOwner, windowOwner := &drainOwner{}, &drainOwner{}
	identity := PresenterPeer{PID: 7, Started: 11}
	window := &presenterWindow{peer: identity, parent: 1, lease: "window", owner: windowOwner, done: make(chan struct{})}
	p := &presentation{peer: identity, surface: "workspace", parent: 1, owner: nativeOwner, target: target, view: ViewState{State: "ready", Visible: true}}
	r := &PresenterRegistry{broker: b, windows: map[string]*presenterWindow{"workspace": window}, views: map[string]*presentation{"workspace/slot": p}}
	closePresenter := r.Close
	if windowOnly {
		closePresenter = func() error { return r.CloseWindow(context.Background(), identity, "workspace") }
	}
	finished := make(chan error, 1)
	go func() { finished <- closePresenter() }()
	var request struct{ Kind, Request string }
	if e := browsernative.ReadWireMessage(peer, &request); e != nil || request.Kind != "target.close" {
		t.Fatal(request, e)
	}
	window.serial.Lock()
	closed := window.closed
	window.serial.Unlock()
	if !closed {
		t.Fatal("new admission not retired")
	}
	select {
	case <-window.done:
		t.Fatal("UI stream ended before native drain")
	default:
	}
	if nativeOwner.closes.Load() != 0 || windowOwner.closes.Load() != 0 {
		t.Fatal("live retry owner discarded")
	}
	if e := browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.result", "generation": "current", "request": request.Request, "error": "injected-native-drain"}); e != nil {
		t.Fatal(e)
	}
	select {
	case e := <-finished:
		if e == nil {
			t.Fatal("failure swallowed")
		}
	case <-time.After(time.Second):
		t.Fatal("failed close did not return")
	}
	select {
	case <-window.done:
		t.Fatal("failed close ended UI stream")
	default:
	}
	if p.target != target || p.cleaned || nativeOwner.closes.Load() != 0 || windowOwner.closes.Load() != 0 {
		t.Fatal("failed native close lost retry owner")
	}
	go func() { finished <- closePresenter() }()
	if e := browsernative.ReadWireMessage(peer, &request); e != nil {
		t.Fatal(e)
	}
	for _, m := range []map[string]any{{"kind": "target.closed", "generation": "current", "owner": "target"}, {"kind": "target.result", "generation": "current", "request": request.Request, "result": json.RawMessage(`{}`)}} {
		if e := browsernative.WriteWireMessage(peer, m); e != nil {
			t.Fatal(e)
		}
	}
	if e := <-finished; e != nil {
		t.Fatal(e)
	}
	select {
	case <-window.done:
	default:
		t.Fatal("successful retry did not complete UI stream")
	}
	if !p.cleaned || nativeOwner.closes.Load() != 1 || windowOwner.closes.Load() != 1 {
		t.Fatal("successful drain did not close once")
	}
	if e := closePresenter(); e != nil {
		t.Fatal(e)
	}
	if windowOwner.closes.Load() != 1 || nativeOwner.closes.Load() != 1 {
		t.Fatal("completion repeated owner close")
	}
}

func TestInstanceNativeDrainFailureDoesNotQuitOrStopBroker(t *testing.T) {
	// A failing native close must return before broker shutdown and must leave
	// the stream signal open. The caller's existing QuitFlow decides retries.
	peer, worker, b, target := newDrainTestBroker(t)
	window := &presenterWindow{peer: PresenterPeer{PID: 7}, done: make(chan struct{})}
	views := &PresenterRegistry{broker: b, windows: map[string]*presenterWindow{"workspace": window}, views: map[string]*presentation{"workspace/slot": {surface: "workspace", target: target, view: ViewState{URL: "https://example.test", State: "ready"}}}}
	// No durable store is needed for this signal test; keep the descriptor empty.
	views.views["workspace/slot"].view.URL = ""
	i := &instancePresenter{broker: b, views: views, profile: &retainedProfile{}}
	r := &InstancePresenterRegistry{}
	go func() {
		var m struct{ Kind, Request string }
		if e := browsernative.ReadWireMessage(peer, &m); e != nil {
			return
		}
		_ = browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.result", "generation": "current", "request": m.Request, "error": "injected-native-drain"})
	}()
	if e := r.retireLocked(i, false); e == nil {
		t.Fatal("failed drain accepted")
	}
	if worker.closed.Load() != 0 || worker.forced.Load() != 0 || i.broker != b || i.profile == nil {
		t.Fatal("normal drain failure forced terminal broker/profile cleanup")
	}
	select {
	case <-window.done:
		t.Fatal("failed drain allowed UI stream termination")
	default:
	}
	select {
	case <-b.done:
		t.Fatal("failed drain invalidated broker lifetime")
	default:
	}
}

func TestDaemonQuitDrainFailureKeepsEveryUIUntilRetry(t *testing.T) {
	peer, worker, b, target := newDrainTestBroker(t)
	aWindow, bWindow := &presenterWindow{done: make(chan struct{})}, &presenterWindow{done: make(chan struct{})}
	a := &instancePresenter{broker: b, profile: &retainedProfile{}, views: &PresenterRegistry{broker: b, windows: map[string]*presenterWindow{"a": aWindow}, views: map[string]*presentation{"a/slot": {surface: "a", target: target, view: ViewState{State: "ready"}}}}}
	other := &instancePresenter{views: &PresenterRegistry{windows: map[string]*presenterWindow{"b": bWindow}}}
	r := &InstancePresenterRegistry{instances: map[string]*instancePresenter{"a": a, "b": other}}
	go func() {
		for attempt := 0; ; {
			var m struct{ Kind, Request string }
			if browsernative.ReadWireMessage(peer, &m) != nil {
				return
			}
			if m.Kind == "shutdown" {
				return
			}
			if m.Kind != "target.close" {
				continue
			}
			attempt++
			if attempt == 1 {
				_ = browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.result", "generation": "current", "request": m.Request, "error": "injected-native-drain"})
				continue
			}
			_ = browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.closed", "generation": "current", "owner": "target"})
			_ = browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.result", "generation": "current", "request": m.Request, "result": json.RawMessage(`{}`)})
		}
	}()
	var flow lifecycle.QuitFlow
	var quits, stopping atomic.Int32
	failed := make(chan error, 1)
	completed := make(chan struct{})
	begin := func() bool {
		return flow.Begin(nil, r.Close, func() { stopping.Add(1); quits.Add(1); close(completed) }, func(e error) { failed <- e })
	}
	if !begin() {
		t.Fatal("first quit rejected")
	}
	select {
	case <-failed:
	case <-time.After(time.Second):
		t.Fatal("quit failure did not return")
	}
	for _, w := range []*presenterWindow{aWindow, bWindow} {
		select {
		case <-w.done:
			t.Fatal("failed global drain ended a UI stream")
		default:
		}
	}
	if stopping.Load() != 0 || quits.Load() != 0 || worker.closed.Load() != 0 || worker.forced.Load() != 0 {
		t.Fatal("failed quit stopped UI or native broker")
	}
	deadline := time.Now().Add(time.Second)
	for flow.InProgress() {
		if time.Now().After(deadline) {
			t.Fatal("quit flow retained in-progress flag")
		}
		time.Sleep(time.Millisecond)
	}
	if !begin() {
		t.Fatal("retry rejected")
	}
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("successful retry did not quit")
	}
	for _, w := range []*presenterWindow{aWindow, bWindow} {
		select {
		case <-w.done:
		default:
			t.Fatal("successful global drain retained UI completion")
		}
	}
	if stopping.Load() != 1 || quits.Load() != 1 || worker.closed.Load() != 1 {
		t.Fatal("successful quit did not complete exactly once")
	}
}

func TestRetireDocumentKeepsWindowAdmissionAndStream(t *testing.T) {
	peer, _, _, target := newDrainTestBroker(t)
	peerID := PresenterPeer{PID: 7, Started: 11}
	owner := &drainOwner{}
	w := &presenterWindow{peer: peerID, parent: 1, lease: "window", owner: owner, done: make(chan struct{})}
	r := &PresenterRegistry{windows: map[string]*presenterWindow{"workspace": w}, views: map[string]*presentation{"workspace/slot": {peer: peerID, surface: "workspace", target: target, view: ViewState{State: "ready"}}}}
	go func() {
		var m struct{ Request string }
		if browsernative.ReadWireMessage(peer, &m) != nil {
			return
		}
		_ = browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.closed", "generation": "current", "owner": "target"})
		_ = browsernative.WriteWireMessage(peer, map[string]any{"kind": "target.result", "generation": "current", "request": m.Request, "result": json.RawMessage(`{}`)})
	}()
	if e := r.RetireDocument(context.Background(), peerID, "workspace", 1, "window"); e != nil {
		t.Fatal(e)
	}
	if w.closed || w.finished || owner.closes.Load() != 0 {
		t.Fatal("document retirement ended the native window lifetime")
	}
	select {
	case <-w.done:
		t.Fatal("document retirement ended the UI stream")
	default:
	}
	locked, e := r.lockWindow(peerID, "workspace", 1, "window")
	if e != nil {
		t.Fatal("document retirement lost reusable window lease", e)
	}
	locked.serial.Unlock()
}
