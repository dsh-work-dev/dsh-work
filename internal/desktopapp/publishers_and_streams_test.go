package desktopapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/acquisition"
	"github.com/local/dsh-work/internal/daemon"
	"github.com/local/dsh-work/internal/hostevents"
	"github.com/local/dsh-work/internal/lifecycle"
	"github.com/local/dsh-work/internal/settings"
)

func TestAcquisitionStateOmitsLogsAndLogCommandsRemainOneShot(t *testing.T) {
	hub := hostevents.New()
	status := acquisition.OperationStatus{OperationID: "op-1", State: acquisition.OperationActive, Step: "output", Log: "old output"}
	publishAcquisitionStatus(hub, status, nil)
	_, initial := hub.Subscribe()
	if len(initial) != 1 || initial[0].Topic != "acquisition" {
		t.Fatalf("initial acquisition snapshot = %+v", initial)
	}
	var state acquisition.OperationStatus
	if err := json.Unmarshal(initial[0].Value, &state); err != nil {
		t.Fatal(err)
	}
	if state.Log != "" {
		t.Fatalf("acquisition topic retained log %q", state.Log)
	}

	subscription, _ := hub.Subscribe()
	defer subscription.Close()
	var emitted []acquisition.OperationStatus
	for range 2 {
		publishAcquisitionStatus(hub, status, func(value acquisition.OperationStatus) { emitted = append(emitted, value) })
	}
	for i := 0; i < 2; i++ {
		select {
		case message := <-subscription.Messages:
			if message.Type != "command" || message.Name != "acquisition-log" {
				t.Fatalf("acquisition stream message = %+v, want acquisition-log command", message)
			}
			var got acquisition.OperationStatus
			if err := json.Unmarshal(message.Data, &got); err != nil {
				t.Fatal(err)
			}
			if got.Log != "old output" {
				t.Fatalf("acquisition-log batch = %+v", got)
			}
		case <-time.After(time.Second):
			t.Fatalf("acquisition-log batch %d was not delivered", i)
		}
	}
	if len(emitted) != 2 || emitted[0].Log != emitted[1].Log {
		t.Fatalf("duplicate in-process acquisition events = %+v", emitted)
	}
}

func TestConcurrentLifecyclePublishersFinishAtCurrentValue(t *testing.T) {
	hub := hostevents.New()
	var sourceMu sync.Mutex
	current := lifecycleTopicValue{
		status:    lifecycle.Status{State: lifecycle.StateStarting},
		workerURL: "http://boot.local/old",
	}
	readStarted := make(chan struct{})
	continueRead := make(chan struct{})
	var reads int
	publisher := serializedCurrentPublisher[lifecycleTopicValue]{
		readCurrent: func() (lifecycleTopicValue, error) {
			sourceMu.Lock()
			value := current
			reads++
			firstRead := reads == 1
			sourceMu.Unlock()
			if firstRead {
				close(readStarted)
				<-continueRead
			}
			return value, nil
		},
		publish: func(value lifecycleTopicValue) {
			hub.SetTopic("lifecycle", value.status)
			hub.SetTopic("worker-url", value.workerURL)
		},
	}

	firstDone := make(chan error, 1)
	go func() { firstDone <- publisher.publishCurrent() }()
	<-readStarted
	sourceMu.Lock()
	current = lifecycleTopicValue{
		status:    lifecycle.Status{State: lifecycle.StateReady, WorkspaceURL: "http://workspace.local"},
		workerURL: "http://workspace.local",
	}
	sourceMu.Unlock()
	secondDone := make(chan error, 1)
	go func() { secondDone <- publisher.publishCurrent() }()
	close(continueRead)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}

	_, initial := hub.Subscribe()
	var gotStatus lifecycle.Status
	var gotURL string
	for _, message := range initial {
		switch message.Topic {
		case "lifecycle":
			if err := json.Unmarshal(message.Value, &gotStatus); err != nil {
				t.Fatal(err)
			}
		case "worker-url":
			if err := json.Unmarshal(message.Value, &gotURL); err != nil {
				t.Fatal(err)
			}
		}
	}
	if gotStatus.State != lifecycle.StateReady || gotURL != "http://workspace.local" {
		t.Fatalf("published lifecycle topics are stale: status=%+v worker-url=%q", gotStatus, gotURL)
	}
}

func TestConcurrentPreferencesPublishersFinishAtCurrentValue(t *testing.T) {
	hub := hostevents.New()
	var sourceMu sync.Mutex
	current := settings.Values{Locale: settings.LocaleChinese}
	readStarted := make(chan struct{})
	continueRead := make(chan struct{})
	var reads int
	publisher := serializedCurrentPublisher[settings.Values]{
		readCurrent: func() (settings.Values, error) {
			sourceMu.Lock()
			value := current
			reads++
			firstRead := reads == 1
			sourceMu.Unlock()
			if firstRead {
				close(readStarted)
				<-continueRead
			}
			return value, nil
		},
		publish: func(value settings.Values) { hub.SetTopic("preferences", value) },
	}

	firstDone := make(chan error, 1)
	go func() { firstDone <- publisher.publishCurrent() }()
	<-readStarted
	sourceMu.Lock()
	current = settings.Values{Locale: settings.LocaleEnglish}
	sourceMu.Unlock()
	secondDone := make(chan error, 1)
	go func() { secondDone <- publisher.publishCurrent() }()
	close(continueRead)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}

	_, initial := hub.Subscribe()
	for _, message := range initial {
		if message.Topic != "preferences" {
			continue
		}
		var got settings.Values
		if err := json.Unmarshal(message.Value, &got); err != nil {
			t.Fatal(err)
		}
		if got.Locale != settings.LocaleEnglish {
			t.Fatalf("published preferences locale = %q, want %q", got.Locale, settings.LocaleEnglish)
		}
		return
	}
	t.Fatal("preferences topic was not published")
}

type manualTrailingClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*manualTrailingTimer
}

type manualTrailingTimer struct {
	clock    *manualTrailingClock
	at       time.Time
	callback func()
	stopped  bool
	fired    bool
}

func newManualTrailingClock() *manualTrailingClock {
	return &manualTrailingClock{now: time.Unix(1, 0)}
}

func (c *manualTrailingClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualTrailingClock) AfterFunc(delay time.Duration, callback func()) trailingTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &manualTrailingTimer{clock: c, at: c.now.Add(delay), callback: callback}
	c.timers = append(c.timers, timer)
	return timer
}

func (t *manualTrailingTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

func (c *manualTrailingClock) Advance(duration time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(duration)
	var due []*manualTrailingTimer
	for _, timer := range c.timers {
		if !timer.stopped && !timer.fired && !timer.at.After(c.now) {
			timer.fired = true
			due = append(due, timer)
		}
	}
	c.mu.Unlock()
	for _, timer := range due {
		timer.callback()
	}
}

func TestUpdateProgressFlushesLatestValueAfterQuietInterval(t *testing.T) {
	for _, method := range []string{"setState", "updateState"} {
		t.Run(method, func(t *testing.T) {
			clock := newManualTrailingClock()
			var published []daemon.UpdateSnapshot
			runner := &updateRunner{
				current:      "1.0.0",
				state:        daemon.UpdateSnapshot{Phase: daemon.UpdateAvailable, CurrentVersion: "1.0.0", TargetVersion: "2.0.0", TotalBytes: 100},
				publishClock: clock,
				publish: func(state daemon.UpdateSnapshot) {
					published = append(published, state)
				},
			}

			runner.setState(daemon.UpdateSnapshot{Phase: daemon.UpdateDownloading, CurrentVersion: "1.0.0", TargetVersion: "2.0.0", TotalBytes: 100})
			for _, received := range []int64{12, 38, 79} {
				if method == "setState" {
					runner.setState(daemon.UpdateSnapshot{Phase: daemon.UpdateDownloading, CurrentVersion: "1.0.0", TargetVersion: "2.0.0", ReceivedBytes: received, TotalBytes: 100})
				} else {
					runner.updateState(func(state *daemon.UpdateSnapshot) { state.ReceivedBytes = received })
				}
			}
			if len(published) != 1 {
				t.Fatalf("published %d updates before interval end, want only the leading value", len(published))
			}

			clock.Advance(updateProgressPublishInterval - time.Nanosecond)
			if len(published) != 1 {
				t.Fatalf("published %d updates before the interval ended, want 1", len(published))
			}
			clock.Advance(time.Nanosecond)
			if len(published) != 2 || published[1].ReceivedBytes != 79 {
				t.Fatalf("trailing publication = %+v, want latest ReceivedBytes 79", published)
			}
			clock.Advance(updateProgressPublishInterval)
			if len(published) != 2 {
				t.Fatalf("unexpected duplicate trailing publication: %+v", published)
			}
		})
	}
}

func TestAcquisitionPublisherLimitsProgressAndBatchesOutputLines(t *testing.T) {
	clock := newManualTrailingClock()
	var published []acquisition.OperationStatus
	publisher := newTrailingPublisher(acquisitionPublishInterval, clock, func(status acquisition.OperationStatus) {
		published = append(published, status)
	}, mergeAcquisitionStatus)
	defer publisher.close()

	progress := func(received int64) acquisition.OperationStatus {
		return acquisition.OperationStatus{OperationID: "install-node", State: acquisition.OperationActive, Step: "download", ReceivedBytes: received, TotalBytes: 100, HasTotal: true}
	}
	for _, status := range []acquisition.OperationStatus{
		progress(0),
		progress(10),
		{OperationID: "install-node", State: acquisition.OperationActive, Step: "output", Log: "first line"},
		progress(70),
		{OperationID: "install-node", State: acquisition.OperationActive, Step: "output", Log: "last line"},
	} {
		if publisher.enqueue(status, true) {
			publisher.drain()
		}
	}
	if len(published) != 1 {
		t.Fatalf("published %d statuses inside the interval, want 1", len(published))
	}
	clock.Advance(acquisitionPublishInterval)
	if len(published) != 2 {
		t.Fatalf("published %d statuses after the interval, want 2", len(published))
	}
	got := published[1]
	if got.ReceivedBytes != 70 || got.Log != "first line\nlast line" || got.Step != "download" {
		t.Fatalf("trailing acquisition status = %+v, want latest progress and both output lines", got)
	}
}

func TestShellWorkerPlatformURL(t *testing.T) {
	want := "http://wails.localhost:48217/path?generation=g"
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		want = "wails://wails.localhost:48217/path?generation=g"
	}
	if got := shellWorkerURL("/path?generation=g"); got != want {
		t.Fatalf("worker address = %q, want %q", got, want)
	}
	if got := shellWorkerURL(""); got != "" {
		t.Fatalf("empty worker address = %q", got)
	}
}

func TestStreamProcessorMapsTopicsAndEmitsOnlyPreferenceChanges(t *testing.T) {
	var current daemon.Snapshot
	var mu sync.Mutex
	type emitted struct {
		name string
		data any
	}
	var got []emitted
	processor := &streamProcessor{current: &current, currentMu: &mu, emitEvent: func(name string, data any) { got = append(got, emitted{name, data}) }}
	push := func(topic string, value any) {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		processor.handle(hostevents.Message{Type: "state", Topic: topic, Value: raw})
	}

	status := lifecycle.Status{State: lifecycle.StateReady, WorkspaceURL: "http://127.0.0.1:1234/"}
	update := daemon.UpdateSnapshot{Phase: daemon.UpdateAvailable, TargetVersion: "2.0.0"}
	acquired := acquisition.OperationStatus{OperationID: "op", State: acquisition.OperationActive}
	push("lifecycle", status)
	push("worker-url", status.WorkspaceURL)
	push("update", update)
	push("acquisition", acquired)
	if current.Status != status || current.URL != status.WorkspaceURL || current.Update != update {
		t.Fatalf("stream did not update current snapshot: %+v", current)
	}
	if len(got) != 4 || got[0].name != "lifecycle" || got[1].name != "worker-url" || got[1].data != shellWorkerURL(status.WorkspaceURL) || got[2].name != "update-state" || got[3].name != "acquisition" {
		t.Fatalf("topic events = %+v", got)
	}

	preferences := settings.DefaultValues()
	push("preferences", preferences) // Initial preferences seed local state only.
	if len(got) != 4 {
		t.Fatalf("initial preferences emitted events: %+v", got)
	}
	preferences.Locale = settings.LocaleEnglish
	push("preferences", preferences)
	if len(got) != 5 || got[4].name != "locale" || got[4].data != settings.LocaleEnglish {
		t.Fatalf("locale preference event = %+v", got[4:])
	}
	preferences.Appearance.Mode = settings.AppearanceDark
	push("preferences", preferences)
	if len(got) != 6 || got[5].name != "appearance" || got[5].data != preferences.Appearance {
		t.Fatalf("appearance preference event = %+v", got[5:])
	}
	push("preferences", preferences)
	if len(got) != 6 {
		t.Fatalf("unchanged preferences emitted events: %+v", got[6:])
	}
	if current.Preferences != preferences {
		t.Fatalf("current preferences = %+v, want %+v", current.Preferences, preferences)
	}
}

func TestAcquisitionTopicAndLogCommandUseSameWailsEvent(t *testing.T) {
	type event struct {
		name string
		data acquisition.OperationStatus
	}
	var events []event
	dispatcher := newCommandDispatcher(func(name string, data any) {
		events = append(events, event{name: name, data: data.(acquisition.OperationStatus)})
	}, nil, nil)
	processor := &streamProcessor{commands: dispatcher, emitEvent: func(name string, data any) {
		events = append(events, event{name: name, data: data.(acquisition.OperationStatus)})
	}}
	state := acquisition.OperationStatus{OperationID: "op", State: acquisition.OperationActive}
	stateJSON, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	processor.handle(hostevents.Message{Type: "state", Topic: "acquisition", Value: stateJSON})

	logBatch := state
	logBatch.Log = "download output"
	logJSON, err := json.Marshal(logBatch)
	if err != nil {
		t.Fatal(err)
	}
	processor.handle(hostevents.Message{Type: "command", Name: "acquisition-log", Data: logJSON})
	if len(events) != 2 || events[0].name != "acquisition" || events[1].name != "acquisition" || events[1].data.Log != "download output" {
		t.Fatalf("acquisition events = %+v", events)
	}
}

type fakeClientTimer struct {
	mu         sync.Mutex
	channel    chan time.Time
	duration   time.Duration
	resetCount int
}

func (t *fakeClientTimer) Chan() <-chan time.Time { return t.channel }
func (t *fakeClientTimer) Stop() bool             { return true }
func (t *fakeClientTimer) Reset(duration time.Duration) bool {
	t.mu.Lock()
	t.duration = duration
	t.resetCount++
	t.mu.Unlock()
	select {
	case <-t.channel:
	default:
	}
	return true
}
func (t *fakeClientTimer) fire() {
	t.channel <- time.Unix(1, 0)
}

type fakeClientClock struct{ timer *fakeClientTimer }

func newFakeClientClock() *fakeClientClock {
	return &fakeClientClock{timer: &fakeClientTimer{channel: make(chan time.Time, 1)}}
}
func (c *fakeClientClock) NewTimer(duration time.Duration) clientStreamTimer {
	c.timer.duration = duration
	return c.timer
}

func TestDaemonStreamQuietForThirtySecondsQuitsUsingInjectedClock(t *testing.T) {
	reader, writer := io.Pipe()
	clock := newFakeClientClock()
	finished := make(chan error, 1)
	rows := make(chan hostevents.Message, 1)
	go func() {
		finished <- consumeDaemonStream(context.Background(), reader, clock, func(message hostevents.Message) { rows <- message })
	}()
	_, _ = io.WriteString(writer, `{"type":"ping"}`+"\n")
	select {
	case message := <-rows:
		if message.Type != "ping" {
			t.Fatalf("row = %+v, want ping", message)
		}
	case <-time.After(time.Second):
		t.Fatal("stream row was not consumed")
	}
	clock.timer.mu.Lock()
	resets := clock.timer.resetCount
	duration := clock.timer.duration
	clock.timer.mu.Unlock()
	if resets != 1 || duration != 30*time.Second {
		t.Fatalf("activity timer resets=%d duration=%s", resets, duration)
	}
	clock.timer.fire()
	select {
	case err := <-finished:
		if !errors.Is(err, errDaemonStreamIdle) {
			t.Fatalf("stream end = %v, want idle timeout", err)
		}
	case <-time.After(time.Second):
		t.Fatal("stream did not exit on the injected 30 second timeout")
	}
	_ = writer.Close()
}
