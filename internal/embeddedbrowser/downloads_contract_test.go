package embeddedbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Registry scheduling/ownership seam only; no synthetic native-drain evidence.
type downloadDrainOwner struct {
	paused  atomic.Bool
	waiting chan struct{}
}

func (*downloadDrainOwner) message(json.RawMessage) error              { return nil }
func (*downloadDrainOwner) state() []DownloadView                      { return nil }
func (*downloadDrainOwner) cancel(context.Context, string, bool) error { return nil }
func (*downloadDrainOwner) afterJoin() error                           { return nil }
func (*downloadDrainOwner) pending() bool                              { return true }
func (*downloadDrainOwner) busy() bool                                 { return true }
func (o *downloadDrainOwner) quiesce() (func(), error) {
	if !o.paused.CompareAndSwap(false, true) {
		return nil, errors.New("already paused")
	}
	return func() { o.paused.Store(false) }, nil
}
func (o *downloadDrainOwner) drain(ctx context.Context, cancel bool) error {
	close(o.waiting)
	<-ctx.Done()
	return ctx.Err()
}

func TestDownloadMailboxCoalescesBeforeReadyAndPreservesTerminal(t *testing.T) {
	q := newDownloadMailbox()
	ready, done := make(chan struct{}), make(chan struct{})
	defer close(done)
	var mu sync.Mutex
	var received []int64
	terminal := make(chan struct{})
	go q.run(done, ready, func(e downloadEvent) {
		mu.Lock()
		received = append(received, e.received)
		mu.Unlock()
		if e.finished {
			close(terminal)
		}
	})
	// These are strictly ordered pipe events whose old goroutine scheduling could
	// apply 128KiB before 64KiB. No worker is admitted until the native start ACK.
	for n := int64(1); n <= 100000; n++ {
		if err := q.push(downloadEvent{received: n, total: 100000}); err != nil {
			t.Fatal(err)
		}
	}
	if len(q.wake) != 1 {
		t.Fatal("unbounded pending notifications")
	}
	if err := q.push(downloadEvent{received: 100000, total: 100000, finished: true, success: true}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(received) != 0 {
		t.Fatal("applied before start ACK")
	}
	mu.Unlock()
	close(ready)
	select {
	case <-terminal:
	case <-time.After(time.Second):
		t.Fatal("terminal lost behind coalesced progress")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 2 || received[0] != 100000 || received[1] != 100000 {
		t.Fatalf("order %v", received)
	}
	if err := q.push(downloadEvent{received: 100001}); err == nil {
		t.Fatal("post-terminal event admitted")
	}
}

func TestDownloadMailboxArrivalWhileConsumerBusy(t *testing.T) {
	q := newDownloadMailbox()
	ready, done := make(chan struct{}), make(chan struct{})
	close(ready)
	defer close(done)
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var seen []int64
	go q.run(done, ready, func(e downloadEvent) {
		seen = append(seen, e.received)
		if len(seen) == 1 {
			close(entered)
			<-release
		}
		if e.finished {
			close(finished)
		}
	})
	if err := q.push(downloadEvent{received: 64 << 10}); err != nil {
		t.Fatal(err)
	}
	<-entered
	for _, n := range []int64{128 << 10, 192 << 10} {
		if err := q.push(downloadEvent{received: n}); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.push(downloadEvent{received: 256 << 10, finished: true}); err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("terminal not consumed")
	}
	if len(seen) != 3 || seen[0] != 64<<10 || seen[1] != 192<<10 || seen[2] != 256<<10 {
		t.Fatalf("reordered %v", seen)
	}
	if err := newDownloadMailbox().push(downloadEvent{received: -1}); err == nil {
		t.Fatal("invalid wire progress ignored")
	}
}

func TestInstanceDownloadWaitKeepsProviderUsableAndRestoresOnFailure(t *testing.T) {
	o := &downloadDrainOwner{waiting: make(chan struct{})}
	b := &Broker{downloads: o}
	i := &instancePresenter{peer: PresenterPeer{PID: 7, Started: 11}, broker: b}
	r := &InstancePresenterRegistry{surfaces: map[string]*instancePresenter{"workspace": i}, config: InstanceRegistryConfig{DownloadDecision: func(context.Context) (bool, error) { return false, nil }}}
	ctx, stop := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- r.PrepareCloseInstance(ctx, i.peer, "workspace") }()
	select {
	case <-o.waiting:
	case <-time.After(time.Second):
		t.Fatal("wait not reached")
	}
	// The same admission used by State/CancelDownload remains available. A
	// held serial lock here would freeze progress and prevent manual cancel.
	locked := make(chan error, 1)
	go func() {
		owner, err := r.lockSurface(i.peer, "workspace")
		if err == nil {
			owner.serial.Unlock()
		}
		locked <- err
	}()
	select {
	case err := <-locked:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("wait blocked provider")
	}
	i.serial.Lock()
	if err := r.startLocked(context.Background(), i); err == nil {
		t.Fatal("shutdown admitted a broker start")
	}
	i.serial.Unlock()
	stop()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if o.paused.Load() || i.downloadResume != nil || i.downloadPreparing || i.broker != b || i.retired {
		t.Fatal("failed wait lost original owner/admission")
	}
}

func TestGlobalDownloadDecisionRefusalRestoresEveryBroker(t *testing.T) {
	first, second := &downloadDrainOwner{}, &downloadDrainOwner{}
	r := &InstancePresenterRegistry{instances: map[string]*instancePresenter{"one": {broker: &Broker{downloads: first}}, "two": {broker: &Broker{downloads: second}}}, config: InstanceRegistryConfig{DownloadDecision: func(context.Context) (bool, error) {
		if !first.paused.Load() || !second.paused.Load() {
			t.Fatal("decision preceded whole registry admission barrier")
		}
		return false, ErrDownloadShutdownDeclined
	}}}
	if _, err := r.PrepareDownloadShutdown(context.Background()); !errors.Is(err, ErrDownloadShutdownDeclined) {
		t.Fatal(err)
	}
	if r.downloadPaused || first.paused.Load() || second.paused.Load() || r.closed {
		t.Fatal("refusal changed live registry")
	}
}

func TestMaintenanceReopenRequiresJoinedOwnersAndDropsOnlyRetiredBindings(t *testing.T) {
	profile := &retainedProfile{}
	i := &instancePresenter{profile: profile}
	r := &InstancePresenterRegistry{closed: true, quitAdmission: true, instances: map[string]*instancePresenter{"owned": i}, surfaces: map[string]*instancePresenter{"workspace": i}, processes: map[PresenterPeer]*instancePresenter{i.peer: i}}
	if err := r.ReopenAfterMaintenance(); err == nil || len(r.instances) != 1 || profile.closes != 0 {
		t.Fatal("live profile owner discarded", err)
	}
	i.profile = nil
	if err := r.ReopenAfterMaintenance(); err != nil {
		t.Fatal(err)
	}
	if r.closed || r.quitAdmission || len(r.instances) != 0 || len(r.surfaces) != 0 || len(r.processes) != 0 {
		t.Fatal("retired registry could not re-admit fresh UI")
	}
}
