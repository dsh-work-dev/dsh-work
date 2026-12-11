package automation

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/settings"
)

type prepareFunc func(context.Context, Capability, func(Progress)) error

func (f prepareFunc) Prepare(ctx context.Context, c Capability, p func(Progress)) error {
	return f(ctx, c, p)
}
func managerForTest(t *testing.T) *settings.Manager {
	t.Helper()
	m, e := settings.New(settings.Config{Path: filepath.Join(t.TempDir(), "settings.json")})
	if e != nil {
		t.Fatal(e)
	}
	return m
}
func awaitState(t *testing.T, s *Service, predicate func(Snapshot) bool) Snapshot {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		v := s.Snapshot()
		if predicate(v) {
			return v
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("state did not converge: %+v", s.Snapshot())
	return Snapshot{}
}

func TestConfiguredBrowserBackendDoesNotAuthorizeProduct(t *testing.T) {
	s := New(managerForTest(t), prepareFunc(func(context.Context, Capability, func(Progress)) error { return nil }))
	defer s.Close()
	var called atomic.Int32
	s.ConfigureBrowserBackend(func(context.Context, Request) (Resource, error) { called.Add(1); return nil, nil }, nil)
	s.Worker("product", true, true)
	if _, err := enableAndInstallForTest(s, context.Background(), Browser, true); err != nil {
		t.Fatal(err)
	}
	v := awaitState(t, s, func(v Snapshot) bool { return v.Browser.Dependency == "prepared" })
	s.Gateway("product", true)
	if _, err := s.Execute(context.Background(), Request{Generation: "product", Epoch: v.Browser.Epoch, Capability: Browser, Session: "top", Lifetime: "one", Operation: "browser", Tool: "browser_navigate"}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if called.Load() != 0 || len(s.Snapshot().BrowserTools) != 0 {
		t.Fatal("backend registration opened product execution")
	}
}

func developmentServiceForTest(t *testing.T) *Service {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "browser-acceptance-owner.txt"), []byte("dsh-work-browser-acceptance-v1"), 0600); err != nil {
		t.Fatal(err)
	}
	s, _, err := NewDevelopmentAcceptance(root, prepareFunc(func(context.Context, Capability, func(Progress)) error { return nil }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.Worker("dev", true, true)
	if _, err = enableAndInstallForTest(s, context.Background(), Browser, true); err != nil {
		t.Fatal(err)
	}
	awaitState(t, s, func(v Snapshot) bool { return v.Browser.Dependency == "prepared" })
	s.Gateway("dev", true)
	return s
}
func TestBrowserCreationLastWaiterCancellationRollsBackBeforeRetry(t *testing.T) {
	s := developmentServiceForTest(t)
	old, next := &fixtureResource{}, &fixtureResource{}
	entered, late := make(chan struct{}), make(chan struct{})
	var release sync.Once
	defer release.Do(func() { close(late) })
	var creates atomic.Int32
	s.ConfigureBrowserBackend(func(ctx context.Context, _ Request) (Resource, error) {
		if creates.Add(1) == 1 {
			close(entered)
			<-ctx.Done()
			<-late
			return old, nil
		}
		if old.closed.Load() != 1 {
			return nil, errors.New("retried before old partial resource closed")
		}
		return next, nil
	}, nil)
	r := Request{Generation: "dev", Epoch: s.Snapshot().Browser.Epoch, Capability: Browser, Session: "A", Lifetime: "one", Operation: "browser", Tool: "browser_snapshot"}
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { _, err := s.Execute(ctx, r); first <- err }()
	<-entered
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	retry := make(chan error, 1)
	bounded, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	go func() { _, err := s.Execute(bounded, r); retry <- err }()
	release.Do(func() { close(late) })
	if err := <-retry; err != nil {
		t.Fatal(err)
	}
	if creates.Load() != 2 || old.closed.Load() != 1 || next.closed.Load() != 0 {
		t.Fatal("late creation revived or closed the replacement")
	}
	s.StopSession("dev", "A", "one")
	if next.closed.Load() != 1 {
		t.Fatal("replacement did not retain normal stop contract")
	}
}
func TestBrowserCreationOneCancelledWaiterKeepsSharedInitialization(t *testing.T) {
	s := developmentServiceForTest(t)
	resource := &fixtureResource{}
	entered, finish := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(finish) })
	var creates atomic.Int32
	s.ConfigureBrowserBackend(func(ctx context.Context, _ Request) (Resource, error) {
		creates.Add(1)
		close(entered)
		select {
		case <-finish:
			return resource, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, nil)
	r := Request{Generation: "dev", Epoch: s.Snapshot().Browser.Epoch, Capability: Browser, Session: "A", Lifetime: "one", Operation: "browser", Tool: "browser_snapshot"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { _, err := s.Execute(ctx, r); first <- err }()
	<-entered
	bounded, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	go func() { _, err := s.Execute(bounded, r); second <- err }()
	for {
		s.mu.Lock()
		waiters := 0
		for _, e := range s.entries {
			waiters += e.waiters
		}
		s.mu.Unlock()
		if waiters == 2 {
			break
		}
		select {
		case <-bounded.Done():
			t.Fatal("second waiter did not join shared creation")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	once.Do(func() { close(finish) })
	if err := <-second; err != nil {
		t.Fatal("other caller lost shared initialization", err)
	}
	if creates.Load() != 1 || resource.closed.Load() != 0 {
		t.Fatal("one cancellation destroyed shared creation")
	}
}

func TestExplicitPreparationSurvivesIntentChangesAndRetriesIndependently(t *testing.T) {
	ctx := context.Background()
	m := managerForTest(t)
	var attempts, computerAttempts atomic.Int32
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	s := New(m, prepareFunc(func(ctx context.Context, c Capability, p func(Progress)) error {
		if c == AUV && computerAttempts.Add(1) == 1 {
			return errors.New("fixture failure")
		}
		if c == AUV {
			return nil
		}
		attempts.Add(1)
		p(Progress{Step: "verify"})
		entered <- struct{}{}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}))
	defer s.Close()
	s.Worker("one", true, true)
	s.Gateway("one", true)
	if _, e := s.SelectComputerEngine(ctx, "auv"); e != nil {
		t.Fatal(e)
	}
	if attempts.Load() != 0 {
		t.Fatal("startup prepared a disabled capability")
	}
	if _, e := enableAndInstallForTest(s, ctx, Browser, true); e != nil {
		t.Fatal(e)
	}
	<-entered
	for range 8 {
		if _, e := enableAndInstallForTest(s, ctx, Browser, true); e != nil {
			t.Fatal(e)
		}
	}
	if attempts.Load() != 1 {
		t.Fatal("duplicate enable was not merged")
	}
	if _, e := s.SetEnabled(ctx, Computer, true); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Retry(AUV); e != nil {
		t.Fatal(e)
	}
	v := awaitState(t, s, func(v Snapshot) bool { return v.Computer.Dependency == "failed" })
	if !v.Computer.Enabled || v.Browser.Dependency != "preparing" || !v.CanChange {
		t.Fatal("preparation failure escaped its capability")
	}
	if _, e := enableAndInstallForTest(s, ctx, Browser, false); e != nil {
		t.Fatal(e)
	}
	if _, e := enableAndInstallForTest(s, ctx, Browser, true); e != nil {
		t.Fatal(e)
	}
	if attempts.Load() != 1 {
		t.Fatal("intent change restarted installation")
	}
	close(release)
	v = awaitState(t, s, func(v Snapshot) bool { return v.Browser.Dependency == "prepared" })
	if v.Browser.Availability != "unavailable" {
		t.Fatal("dependency preparation claimed execution readiness")
	}
	if _, e := s.Retry(AUV); e != nil {
		t.Fatal(e)
	}
	awaitState(t, s, func(v Snapshot) bool { return v.Computer.Dependency == "prepared" })
	values, e := m.Snapshot(ctx)
	if e != nil {
		t.Fatal(e)
	}
	reloaded := New(m, prepareFunc(func(context.Context, Capability, func(Progress)) error { return nil }))
	defer reloaded.Close()
	if !reloaded.Snapshot().Browser.Enabled || reloaded.Snapshot().Generation != "" || reloaded.Snapshot().Browser.Dependency != "unprepared" || !values.Automation.Computer.Enabled {
		t.Fatal("runtime availability or intent restored incorrectly")
	}

}

type fixtureResource struct {
	started   chan struct{}
	closed    atomic.Int32
	failClose bool
	block     bool
}

func (r *fixtureResource) Execute(ctx context.Context, _ string, _ map[string]any) (any, error) {
	if r.block {
		if r.started != nil {
			r.started <- struct{}{}
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return map[string]any{"content": []any{map[string]string{"type": "text", "text": "host-routed"}}}, nil
}
func (r *fixtureResource) Close() error {
	r.closed.Add(1)
	if r.failClose {
		return errors.New("close fixture")
	}
	return nil
}
func TestResourceEpochIsolationAndFailureCleanup(t *testing.T) {
	ctx := context.Background()
	s := New(managerForTest(t), prepareFunc(func(context.Context, Capability, func(Progress)) error { return nil }))
	defer s.Close()
	s.Worker("w1", true, true)
	s.Gateway("w1", true)
	enableAndInstallForTest(s, ctx, Browser, true)
	v := awaitState(t, s, func(v Snapshot) bool { return v.Browser.Dependency == "prepared" })
	a := Request{Generation: "w1", Epoch: v.Browser.Epoch, Capability: Browser, Session: "a", Lifetime: "life", Operation: "probe"}
	if _, e := s.Execute(ctx, a); !errors.Is(e, ErrUnavailable) {
		t.Fatalf("product backend should refuse: %v", e)
	}
	var creates atomic.Int32
	var mu sync.Mutex
	resources := map[string]*fixtureResource{}
	s.SetValidationFactory(func(ctx context.Context, r Request) (Resource, error) {
		creates.Add(1)
		time.Sleep(15 * time.Millisecond)
		resource := &fixtureResource{failClose: r.Session == "a"}
		mu.Lock()
		resources[r.Session] = resource
		mu.Unlock()
		return resource, nil
	})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := s.Execute(ctx, a); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	if creates.Load() != 1 {
		t.Fatal("concurrent first creation was duplicated")
	}
	b := a
	b.Session = "b"
	s.Execute(ctx, b)
	s.StopSession("w1", "a", "life")
	if _, e := s.Execute(ctx, a); !errors.Is(e, ErrRevoked) {
		t.Fatal("late call survived stop")
	}
	if _, e := s.Execute(ctx, b); e != nil {
		t.Fatal("stopping a affected b", e)
	}
	enableAndInstallForTest(s, ctx, Browser, false)
	if resources["a"].closed.Load() != 1 || resources["b"].closed.Load() != 1 {
		t.Fatal("cleanup failure blocked another resource")
	}
	enableAndInstallForTest(s, ctx, Browser, true)
	v = s.Snapshot()
	if _, e := s.Execute(ctx, a); !errors.Is(e, ErrRevoked) {
		t.Fatal("old epoch revived")
	}
	fresh := a
	fresh.Epoch = v.Browser.Epoch
	if _, e := s.Execute(ctx, fresh); e != nil {
		t.Fatal("reenable did not allow a new lifecycle", e)
	}
	if _, err := s.SetDefaultBrowser(ctx, false); err != nil {
		t.Fatal(err)
	}
	if !s.Snapshot().Browser.Enabled || s.Snapshot().DefaultBrowserEnabled {
		t.Fatal("default path toggle changed master intent")
	}
	if _, err := s.Execute(ctx, fresh); !errors.Is(err, ErrRevoked) {
		t.Fatal("disabled browser path executed")
	}
	s.SetDefaultBrowser(ctx, true)
	if _, err := s.Execute(ctx, fresh); !errors.Is(err, ErrRevoked) {
		t.Fatal("default path reenable revived old epoch")
	}
	fresh.Epoch = s.Snapshot().Browser.Epoch
	if _, err := s.Execute(ctx, fresh); err != nil {
		t.Fatal("new default path lifetime refused", err)
	}
	s.Worker("w2", true, true)
	s.Gateway("w2", true)
	if _, e := s.Execute(ctx, fresh); !errors.Is(e, ErrRevoked) {
		t.Fatal("old Worker reference revived")
	}
	// Partially created resources are owned even when factory initialization fails.
	failed := &fixtureResource{}
	s.SetValidationFactory(func(context.Context, Request) (Resource, error) { return failed, errors.New("initialize fixture") })
	fresh.Generation = "w2"
	fresh.Epoch = s.Snapshot().Browser.Epoch
	if _, e := s.Execute(ctx, fresh); e == nil {
		t.Fatal("initialization failure accepted")
	}
	s.StopSession("w2", "a", "life")
	if failed.closed.Load() != 1 {
		t.Fatal("partial initialization leaked")
	}
}

func TestCallCancellationKeepsTheResourceAndStopRevokesIt(t *testing.T) {
	ctx := context.Background()
	s := New(managerForTest(t), prepareFunc(func(context.Context, Capability, func(Progress)) error { return nil }))
	defer s.Close()
	s.Worker("worker", true, true)
	s.Gateway("worker", true)
	enableAndInstallForTest(s, ctx, Browser, true)
	v := awaitState(t, s, func(v Snapshot) bool { return v.Browser.Dependency == "prepared" })
	r := Request{Generation: "worker", Epoch: v.Browser.Epoch, Capability: Browser, Session: "a", Lifetime: "one", Operation: "probe"}
	resource := &fixtureResource{block: true, started: make(chan struct{}, 1)}
	var creates atomic.Int32
	s.SetValidationFactory(func(context.Context, Request) (Resource, error) { creates.Add(1); return resource, nil })
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Execute(cancelled, r); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if creates.Load() != 0 {
		t.Fatal("already-cancelled call created a resource")
	}
	call, cancelCall := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { _, err := s.Execute(call, r); done <- err }()
	<-resource.started
	cancelCall()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	resource.block = false
	if _, err := s.Execute(ctx, r); err != nil {
		t.Fatal("cancelled call destroyed the resource", err)
	}
	if creates.Load() != 1 || resource.closed.Load() != 0 {
		t.Fatal("cancellation released or duplicated resource")
	}
	s.StopSession("worker", "a", "one")
	s.StopSession("worker", "a", "one")
	if resource.closed.Load() != 1 {
		t.Fatal("stop cleanup was not idempotent")
	}
}

func TestGatewayLossDoesNotCancelPreparationOrDisableSettings(t *testing.T) {
	entered, finish := make(chan struct{}), make(chan struct{})
	s := New(managerForTest(t), prepareFunc(func(ctx context.Context, c Capability, p func(Progress)) error {
		close(entered)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-finish:
			return nil
		}
	}))
	defer s.Close()
	s.Worker("worker", true, true)
	s.Gateway("worker", true)
	enableAndInstallForTest(s, context.Background(), Browser, true)
	<-entered
	s.Gateway("worker", false)
	close(finish)
	v := awaitState(t, s, func(v Snapshot) bool { return v.Browser.Dependency == "prepared" })
	if !v.CanChange || v.GatewayConnected || !v.Browser.Enabled {
		t.Fatal("connection health changed readiness or intent")
	}
	if _, err := enableAndInstallForTest(s, context.Background(), Browser, false); err != nil {
		t.Fatal("could not turn off after channel loss", err)
	}
}

// Execution/lifetime fixtures explicitly install their fake dependencies.
func enableAndInstallForTest(s *Service, ctx context.Context, c Capability, enabled bool) (Snapshot, error) {
	v, err := s.SetEnabled(ctx, c, enabled)
	if err != nil || !enabled || vState(v, c).Dependency == "preparing" || vState(v, c).Dependency == "prepared" {
		return v, err
	}
	return s.Retry(c)
}
func vState(v Snapshot, c Capability) State {
	if c == Browser {
		return v.Browser
	}
	return v.Computer
}

func TestBridgeReconnectsAndStopEndsRetries(t *testing.T) {
	s := New(managerForTest(t), nil)
	defer s.Close()
	s.Worker("worker", true, true)
	bridge := NewBridge()
	bridge.Attach(s)
	if _, e := bridge.Begin("worker"); e != nil {
		t.Fatal(e)
	}
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth" && r.Header.Get("X-DSH-Work-Token") == "" {
			t.Error("missing host credential")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/__dshwork/automation/events" {
			n := connections.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			if n == 1 {
				return
			}
			<-r.Context().Done()
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	bridge.Start(context.Background(), server.URL+"/auth", http.DefaultTransport)
	defer bridge.Stop()
	awaitState(t, s, func(v Snapshot) bool { return connections.Load() >= 2 && v.GatewayConnected })
	bridge.Stop()
	n := connections.Load()
	time.Sleep(350 * time.Millisecond)
	if connections.Load() != n || s.Snapshot().GatewayConnected {
		t.Fatal("stopped bridge recovered unexpectedly")
	}
	if len(s.Snapshot().BrowserTools) != 0 {
		t.Fatal("transport recovery authorized browser")
	}
}

type managedPreparer struct {
	calls atomic.Int32
	ready atomic.Bool
}

func (p *managedPreparer) Prepare(context.Context, Capability, func(Progress)) error {
	p.calls.Add(1)
	p.ready.Store(true)
	return nil
}
func (p *managedPreparer) Ready(Capability) bool { return p.ready.Load() }

func TestIntentStartupAndSelectionNeverInstall(t *testing.T) {
	ctx := context.Background()
	m := managerForTest(t)
	p := &managedPreparer{}
	s := New(m, p)
	defer s.Close()
	s.Worker("one", true, true)
	if _, err := s.SetEnabled(ctx, Browser, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetEnabled(ctx, Computer, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectComputerEngine(ctx, "auv"); err != nil {
		t.Fatal(err)
	}
	s.Worker("two", true, true)
	if p.calls.Load() != 0 || s.Snapshot().Computer.Availability == "available" {
		t.Fatal("intent installed or opened backend", s.Snapshot())
	}
	if _, err := s.Retry(AUV); err != nil {
		t.Fatal(err)
	}
	awaitState(t, s, func(v Snapshot) bool { return v.Computer.Dependency == "prepared" })
	if p.calls.Load() != 1 || s.Snapshot().ComputerEngine != "auv" {
		t.Fatal("explicit install changed selection")
	}
	p.ready.Store(false)
	s.Worker("three", true, true)
	if s.Snapshot().Computer.Dependency != "unprepared" {
		t.Fatal("missing installation stayed prepared")
	}
	reloaded := New(m, p)
	defer reloaded.Close()
	if reloaded.Snapshot().ComputerEngine != "auv" {
		t.Fatal("engine did not persist")
	}
}

func TestExtensionPreparedAndLoadedIdentityRemainSeparate(t *testing.T) {
	s := New(managerForTest(t), nil)
	defer s.Close()
	s.ConfigureComponents(func() []Component {
		return []Component{{ID: "browser-extension", Capability: Browser, State: "prepared", Source: CurrentVersionInputs().ExtensionSource, InstalledVersion: "0.2.0"}}
	})
	v := s.Snapshot().Components[0]
	if v.State != "prepared" || v.LoadedVersion != "" {
		t.Fatal("prepared files fabricated a loaded browser", v)
	}
}

func TestUnselectedEngineReportsItsOwnPreparationProgress(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	s := New(managerForTest(t), prepareFunc(func(ctx context.Context, c Capability, report func(Progress)) error {
		report(Progress{Step: "download", ReceivedBytes: 42, TotalBytes: 100})
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}))
	defer s.Close()
	defer close(release)
	s.ConfigureComponents(func() []Component { return []Component{{ID: "auv", Capability: AUV, State: "missing"}} })
	s.Worker("progress", true, true)
	if _, err := s.Retry(AUV); err != nil {
		t.Fatal(err)
	}
	<-entered
	v := s.Snapshot()
	r := v.Components[0]
	if v.ComputerEngine != "official" || v.Computer.Dependency == "preparing" || r.State != "preparing" || r.Step != "download" || r.ReceivedBytes != 42 || r.TotalBytes != 100 {
		t.Fatal("engine progress was assigned to selection instead of installed component", v)
	}
}

func TestOfficialComputerEngineExcludesLocalGatewayAndSwitchesCleanly(t *testing.T) {
	ctx := context.Background()
	m := managerForTest(t)
	p := &managedPreparer{}
	p.ready.Store(true)
	s := New(m, p)
	defer s.Close()
	factoryCalled := false
	s.ConfigureComputerGateway(ComputerGatewayConfig{
		Inspect: func(pid uint32, hwnd uint64) (ComputerTarget, error) {
			return ComputerTarget{PID: pid, WindowID: hwnd, App: "Test", Level: "full"}, nil
		},
		Factory: func(context.Context, string) (Resource, error) {
			factoryCalled = true
			return nil, ErrUnavailable
		},
	})
	s.Worker("g1", true, true)
	s.Gateway("g1", true)
	if _, err := s.SetEnabled(ctx, Computer, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SelectComputerEngine(ctx, "official"); err != nil {
		t.Fatal(err)
	}
	v := s.Snapshot()
	if v.ComputerEngine != "official" || v.Computer.Availability != "available" || v.Computer.Dependency != "prepared" || len(v.ComputerTools) != 0 {
		t.Fatalf("official engine snapshot = %+v", v)
	}
	if _, err := s.ComputerTurn(Request{Generation: "g1", Capability: Computer, Session: "s1", Lifetime: "l1", Turn: "t1"}); err != ErrRevoked {
		t.Fatalf("local ComputerTurn under official engine = %v, want ErrRevoked", err)
	}
	if _, err := s.AuthorizeComputer(ctx, Request{Generation: "g1", Capability: Computer, Epoch: v.Computer.Epoch, Session: "s1", Lifetime: "l1", Turn: "t1", Tool: "computer_windows", Arguments: map[string]any{}}); err == nil {
		t.Fatal("expected local AuthorizeComputer to be rejected under official engine")
	}
	if factoryCalled {
		t.Fatal("local computer factory was called under official engine")
	}
	reloaded := New(m, p)
	defer reloaded.Close()
	if reloaded.Snapshot().ComputerEngine != "official" {
		t.Fatalf("official engine did not persist across reload: %+v", reloaded.Snapshot())
	}
	if _, err := s.SelectComputerEngine(ctx, "auv"); err != nil {
		t.Fatal(err)
	}
	v = s.Snapshot()
	if v.ComputerEngine != "auv" || v.Computer.Availability != "available" || len(v.ComputerTools) == 0 {
		t.Fatalf("switching from official to auv left stale state: %+v", v)
	}
	if _, err := s.SelectComputerEngine(ctx, "official"); err != nil {
		t.Fatal(err)
	}
	v = s.Snapshot()
	if v.ComputerEngine != "official" || len(v.ComputerTools) != 0 {
		t.Fatalf("switching back to official left local tools registered: %+v", v)
	}
}
