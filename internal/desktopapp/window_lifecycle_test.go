package desktopapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/daemon"
	"github.com/local/dsh-work/internal/dshactivity"
	"github.com/local/dsh-work/internal/hostevents"
	"github.com/local/dsh-work/internal/lifecycle"
	"github.com/local/dsh-work/internal/presence"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type recordedCommandWindow struct {
	mu     sync.Mutex
	events []*application.CustomEvent
}

func (w *recordedCommandWindow) EmitEvent(name string, data ...any) bool {
	w.mu.Lock()
	var value any
	if len(data) != 0 {
		value = data[0]
	}
	w.events = append(w.events, &application.CustomEvent{Name: name, Data: value})
	w.mu.Unlock()
	return true
}

func (w *recordedCommandWindow) names() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	names := make([]string, 0, len(w.events))
	for _, event := range w.events {
		names = append(names, event.Name)
	}
	return names
}

func TestCommandsRouteByWindowAndWaitForPetReadiness(t *testing.T) {
	now := time.Date(2026, 10, 24, 1, 0, 0, 0, time.UTC)
	first, second := &recordedCommandWindow{}, &recordedCommandWindow{}
	var broadcast []string
	dispatcher := newCommandDispatcher(func(name string, _ any) { broadcast = append(broadcast, name) }, nil, nil)
	dispatcher.now = func() time.Time { return now }
	dispatcher.addWindow("workspace", first)
	dispatcher.addWindow("workspace-2", second)

	dispatcher.dispatch(hostevents.Message{Name: "test-window-command", Window: "missing", ExpiresAt: now.Add(time.Minute).UnixMilli()}, "lost")
	dispatcher.dispatch(hostevents.Message{Name: "test-window-command", Window: "workspace", ExpiresAt: now.Add(time.Minute).UnixMilli()}, "first-1")
	dispatcher.dispatch(hostevents.Message{Name: "test-window-command", Window: "workspace", ExpiresAt: now.Add(time.Minute).UnixMilli()}, "first-2")
	dispatcher.dispatch(hostevents.Message{Name: "test-window-command", Window: "workspace-2", ExpiresAt: now.Add(time.Minute).UnixMilli()}, "second")
	dispatcher.dispatch(hostevents.Message{Name: "notification-failure", Window: "", ExpiresAt: now.Add(time.Minute).UnixMilli()}, true)
	if len(first.events) != 0 || len(second.events) != 0 || len(broadcast) != 1 || broadcast[0] != "notification-failure" {
		t.Fatalf("pre-ready route first=%v second=%v broadcast=%v", first.names(), second.names(), broadcast)
	}
	dispatcher.setPetReady("workspace", true)
	dispatcher.setPetReady("workspace-2", true)
	if got := first.names(); len(got) != 2 || got[0] != "test-window-command" || got[1] != "test-window-command" {
		t.Fatalf("workspace queued commands = %v", got)
	}
	if got := second.names(); len(got) != 1 || got[0] != "test-window-command" {
		t.Fatalf("workspace-2 commands = %v", got)
	}
	if first.events[0].Data.(string) != "first-1" || first.events[1].Data.(string) != "first-2" {
		t.Fatalf("workspace queue order = %+v", first.events)
	}

	dispatcher.setPetReady("workspace", false)
	dispatcher.dispatch(hostevents.Message{Name: "test-window-command", Window: "workspace", ExpiresAt: now.Add(time.Minute).UnixMilli()}, "after-reset")
	if len(first.events) != 2 {
		t.Fatal("command was delivered while pet was reset")
	}
	dispatcher.setPetReady("workspace", true)
	if got := first.names(); len(got) != 3 || first.events[2].Data.(string) != "after-reset" {
		t.Fatalf("command was not re-queued after reset: %v", got)
	}
}

func TestCommandDispatcherDropsExpiredCommandsAndBoundsPendingQueue(t *testing.T) {
	now := time.Date(2026, 10, 24, 1, 0, 0, 0, time.UTC)
	window := &recordedCommandWindow{}
	var droppedWindow, droppedCommand string
	dispatcher := newCommandDispatcher(nil, nil, func(window, command string) {
		droppedWindow, droppedCommand = window, command
	})
	dispatcher.now = func() time.Time { return now }
	dispatcher.addWindow("workspace", window)
	dispatcher.dispatch(hostevents.Message{Name: "test-window-command", Window: "workspace", ExpiresAt: now.UnixMilli()}, "expired-now")
	dispatcher.dispatch(hostevents.Message{Name: "test-window-command", Window: "workspace", ExpiresAt: now.Add(time.Second).UnixMilli()}, "expired-queued")
	now = now.Add(2 * time.Second)
	dispatcher.dispatch(hostevents.Message{Name: "oldest-command", Window: "workspace", ExpiresAt: now.Add(time.Hour).UnixMilli()}, "oldest")
	for i := 0; i < petCommandQueueLimit; i++ {
		dispatcher.dispatch(hostevents.Message{Name: "test-window-command", Window: "workspace", ExpiresAt: now.Add(time.Hour).UnixMilli()}, string(rune('a'+i)))
	}
	dispatcher.setPetReady("workspace", true)
	if len(window.events) != petCommandQueueLimit {
		t.Fatalf("delivered commands = %d, want %d", len(window.events), petCommandQueueLimit)
	}
	if window.events[0].Data.(string) != "a" || window.events[1].Data.(string) != "b" {
		t.Fatalf("bounded command queue did not retain the newest FIFO items: %+v", window.events[:2])
	}
	if droppedWindow != "workspace" || droppedCommand != "oldest-command" {
		t.Fatalf("queue overflow warning window=%q command=%q, want workspace and oldest-command", droppedWindow, droppedCommand)
	}
}

func TestFocusReporterPreservesOrderAndDrainsBeforeClose(t *testing.T) {
	started := make(chan focusReport, 2)
	releaseFirst := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseFirst) }) }
	tracker := presence.New()
	windowService := &daemon.WindowService{Presence: tracker}
	var mu sync.Mutex
	var got []focusReport
	reporter := newFocusReporter(func(surface string, focused bool) {
		update := focusReport{surface: surface, focused: focused}
		mu.Lock()
		got = append(got, update)
		index := len(got)
		mu.Unlock()
		ctx := app.LocalClientContext(context.Background(), surface)
		if err := windowService.SetFocus(ctx, focused); err != nil {
			t.Errorf("SetFocus(%q, %t): %v", surface, focused, err)
		}
		started <- update
		if index == 1 {
			<-releaseFirst
		}
	})
	defer reporter.close()
	defer release()

	reporter.enqueue("workspace-2", true)
	select {
	case update := <-started:
		if update != (focusReport{surface: "workspace-2", focused: true}) {
			t.Fatalf("first focus update = %+v", update)
		}
	case <-time.After(time.Second):
		t.Fatal("focus reporter did not send its first update")
	}
	reporter.enqueue("workspace-2", false)
	closed := make(chan struct{})
	go func() {
		reporter.close()
		close(closed)
	}()
	release()
	select {
	case update := <-started:
		if update != (focusReport{surface: "workspace-2", focused: false}) {
			t.Fatalf("second focus update = %+v", update)
		}
	case <-time.After(time.Second):
		t.Fatal("focus reporter did not send its second update")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("close did not finish after draining queued reports")
	}
	reporter.enqueue("workspace-2", true)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || !got[0].focused || got[1].focused {
		t.Fatalf("focus report order = %+v", got)
	}
	if tracker.AnyFocused() {
		t.Fatal("last focus state was not applied before close returned")
	}
}

func TestUIOpenRequestSelectsAndReturnsTheActualWindow(t *testing.T) {
	var section, window string
	handler := uiHandler(func(gotSection, gotWindow string) string {
		section, window = gotSection, gotWindow
		return "workspace"
	}, nil, nil)
	request := httptest.NewRequest(http.MethodPost, "/open", strings.NewReader(`{"section":"","window":"workspace-2"}`))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || section != "" || window != "workspace-2" {
		t.Fatalf("open request = %d, %q, %q", recorder.Code, section, window)
	}
	var result uiOpenResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || result.Window != "workspace" {
		t.Fatalf("open result = %q, %v", recorder.Body.String(), err)
	}

	legacy := httptest.NewRequest(http.MethodPost, "/open", strings.NewReader(`"settings"`))
	legacyResult := httptest.NewRecorder()
	handler.ServeHTTP(legacyResult, legacy)
	if legacyResult.Code != http.StatusBadRequest {
		t.Fatalf("legacy string /open body status = %d", legacyResult.Code)
	}
}

func TestUILauncherAllowsForegroundActivationOnceBeforeOpening(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("native daemon IPC is available on Windows")
	}
	identity := "ui-launcher-" + t.TempDir()
	listener, err := daemon.Listen(identity + "-ui")
	if err != nil {
		t.Fatal(err)
	}
	order := make(chan string, 2)
	server := &http.Server{Handler: uiHandler(func(_, window string) string {
		order <- "open"
		return window
	}, nil, nil)}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	activationCalls := 0
	launcher := &uiLauncher{identity: identity, allowForegroundActivation: func() {
		activationCalls++
		order <- "activation"
	}}
	window, err := launcher.Open("", "workspace-2")
	if err != nil || window != "workspace-2" {
		t.Fatalf("Open() = %q, %v", window, err)
	}
	if activationCalls != 1 {
		t.Fatalf("foreground activation calls = %d, want 1", activationCalls)
	}
	if first, second := <-order, <-order; first != "activation" || second != "open" {
		t.Fatalf("operation order = %q, %q, want activation before open", first, second)
	}
}

func TestHostQuitInspectionKeepsUnavailableWorkersBehindConfirmation(t *testing.T) {
	for _, state := range []lifecycle.State{lifecycle.StateStopped, lifecycle.StateStarting, lifecycle.StateReady, lifecycle.StateStopping, lifecycle.StateFailed} {
		t.Run(string(state), func(t *testing.T) {
			bridge := dshactivity.New()
			asked, proceeded := false, false
			finished := make(chan struct{})
			q := quitConfirmation{
				inspect: func(ctx context.Context) (dshactivity.QuitInspection, error) {
					return inspectQuitForHost(ctx, func() lifecycle.Status {
						return lifecycle.Status{State: state, GenerationID: "current"}
					}, bridge.InspectQuit)
				},
				ask: func(_ dshactivity.QuitInspection, done func(bool)) {
					asked = true
					done(false)
					close(finished)
				},
			}
			q.confirm(func() { proceeded = true; close(finished) })
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("inspection did not finish")
			}
			if asked != (state != lifecycle.StateStopped) || proceeded != (state == lifecycle.StateStopped) {
				t.Fatalf("asked=%v proceeded=%v", asked, proceeded)
			}
		})
	}
}

func TestHostQuitInspectionRejectsLifecycleChange(t *testing.T) {
	state := lifecycle.Status{State: lifecycle.StateReady, GenerationID: "before"}
	_, err := inspectQuitForHost(context.Background(), func() lifecycle.Status { return state }, func(_ context.Context, generation string) (dshactivity.QuitInspection, error) {
		if generation != "before" {
			t.Fatalf("generation=%s", generation)
		}
		state.GenerationID = "after"
		return dshactivity.QuitInspection{}, nil
	})
	if err == nil {
		t.Fatal("obsolete empty inspection was accepted")
	}
}

func TestQuitConfirmationDecisions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		inspection dshactivity.QuitInspection
		err        error
		yes        bool
	}{
		{name: "empty"},
		{name: "active", inspection: dshactivity.QuitInspection{ActiveTasks: true}, yes: true},
		{name: "scheduled", inspection: dshactivity.QuitInspection{ScheduledTasks: true}},
		{name: "both", inspection: dshactivity.QuitInspection{ActiveTasks: true, ScheduledTasks: true}, yes: true},
		{name: "failure", err: errors.New("inspection failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proceeded := make(chan struct{}, 1)
			asked := make(chan dshactivity.QuitInspection, 1)
			finished := make(chan struct{})
			q := &quitConfirmation{inspect: func(context.Context) (dshactivity.QuitInspection, error) { return tc.inspection, tc.err }, ask: func(got dshactivity.QuitInspection, done func(bool)) {
				asked <- got
				done(tc.yes)
				close(finished)
			}}
			q.confirm(func() { proceeded <- struct{}{} })
			if tc.name == "empty" {
				select {
				case <-proceeded:
				case <-time.After(time.Second):
					t.Fatal("empty inspection did not proceed")
				}
				select {
				case <-asked:
					t.Fatal("empty inspection asked")
				default:
				}
				return
			}
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("confirmation did not finish")
			}
			got := <-asked
			if tc.err != nil && !got.ActiveTasks {
				t.Fatal("inspection failure did not assume active tasks")
			}
			select {
			case <-proceeded:
				if !tc.yes {
					t.Fatal("cancel proceeded")
				}
			default:
				if tc.yes {
					t.Fatal("yes did not proceed")
				}
			}
		})
	}
}

func TestQuitConfirmationDoesNotStackOrCompleteTwice(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	prompts := make(chan func(bool), 2)
	proceeded := 0
	q := &quitConfirmation{inspect: func(context.Context) (dshactivity.QuitInspection, error) {
		close(started)
		<-release
		return dshactivity.QuitInspection{ActiveTasks: true}, nil
	}, ask: func(_ dshactivity.QuitInspection, done func(bool)) { prompts <- done }}
	q.confirm(func() { proceeded++ })
	<-started
	q.confirm(func() { t.Error("stacked inspection") })
	close(release)
	var done func(bool)
	select {
	case done = <-prompts:
	case <-time.After(time.Second):
		t.Fatal("no prompt")
	}
	q.confirm(func() { t.Error("stacked dialog") })
	done(true)
	done(false)
	if proceeded != 1 || q.busy.Load() {
		t.Fatalf("proceeded=%d busy=%v", proceeded, q.busy.Load())
	}
}

type observedCancelContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *observedCancelContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestDownloadShutdownQueuedPrepareCanCancelWithoutChangingFirstLease(t *testing.T) {
	entered, finish := make(chan struct{}), make(chan struct{})
	begins, released := 0, 0
	lease := &downloadShutdownLease{begin: func(context.Context) (func(), error) {
		begins++
		close(entered)
		<-finish
		return func() { released++ }, nil
	}}
	first := make(chan error, 1)
	go func() { first <- lease.prepare(context.Background()) }()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	observed := &observedCancelContext{Context: ctx, waiting: make(chan struct{})}
	second := make(chan error, 1)
	go func() { second <- lease.prepare(observed) }()
	<-observed.waiting // The second call is selecting on the in-flight prepare.
	cancel()
	select {
	case err := <-second:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		close(finish)
		<-first
		t.Fatal("queued cancellation waited for first user decision")
	}
	select {
	case <-first:
		t.Fatal("second request canceled the first preparation")
	default:
	}
	close(finish)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := lease.prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if begins != 1 || released != 0 || lease.resume == nil {
		t.Fatal("preparations did not share exactly one valid lease")
	}
	lease.reset()
	if released != 1 {
		t.Fatal("shared lease released more than once")
	}
}

func TestQuitFlowStopFailureWithdrawsDownloadAndRunnerAdmission(t *testing.T) {
	// QuitOwned has accepted the current owner set; there is no ready update.
	runnerFenced, downloadFenced := true, false
	resumed := 0
	lease := &downloadShutdownLease{
		begin: func(context.Context) (func(), error) {
			downloadFenced = true
			return func() { downloadFenced = false; resumed++ }, nil
		},
		cancelQuitAdmission: func() { runnerFenced = false },
	}
	if err := lease.prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	flow := &lifecycle.QuitFlow{}
	failed := make(chan struct{})
	quit := make(chan struct{}, 1)
	flow.Begin(nil, func() error {
		// StopBrowserUse refuses before Registry.Close can retire any owner.
		return errors.New("browser executor still live")
	}, func() { quit <- struct{}{} }, func(error) { lease.withdraw(); close(failed) })
	<-failed
	if runnerFenced || downloadFenced || resumed != 1 || lease.resume != nil {
		t.Fatal("failed normal quit retained an admission fence")
	}
	select {
	case <-quit:
		t.Fatal("failed stop still quit")
	default:
	}
	// Releasing an ordinary lease is not itself an exit withdrawal. A newly
	// successful QuitOwned request must retain its fence until actual closure.
	runnerFenced = true
	if err := lease.prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	lease.reset()
	if !runnerFenced || downloadFenced {
		t.Fatal("ordinary release canceled successful runner fence")
	}
}
