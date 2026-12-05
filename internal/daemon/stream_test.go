package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/dshinteraction"
	"github.com/local/dsh-work/internal/hostevents"
	"github.com/local/dsh-work/internal/presence"
)

type controlledStreamTicker struct{ ticks chan time.Time }

func (t *controlledStreamTicker) Chan() <-chan time.Time { return t.ticks }
func (t *controlledStreamTicker) Stop()                  {}

type controlledStreamClock struct {
	created   chan *controlledStreamTicker
	intervals chan time.Duration
}

func newControlledStreamClock() *controlledStreamClock {
	return &controlledStreamClock{created: make(chan *controlledStreamTicker, 4), intervals: make(chan time.Duration, 4)}
}
func (c *controlledStreamClock) NewTicker(interval time.Duration) streamTicker {
	ticker := &controlledStreamTicker{ticks: make(chan time.Time, 1)}
	c.intervals <- interval
	c.created <- ticker
	return ticker
}

func TestStreamWritesTenSecondPingWithInjectedClock(t *testing.T) {
	clock := newControlledStreamClock()
	server := &Server{Hub: hostevents.New(), streamClock: clock}
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	response, err := httpServer.Client().Get(httpServer.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Content-Type") != "application/x-ndjson" {
		t.Fatalf("content type = %q", response.Header.Get("Content-Type"))
	}
	var ticker *controlledStreamTicker
	select {
	case ticker = <-clock.created:
	case <-time.After(time.Second):
		t.Fatal("stream did not install its ping ticker")
	}
	if interval := <-clock.intervals; interval != streamPingInterval {
		t.Fatalf("ping interval = %s, want %s", interval, streamPingInterval)
	}
	ticker.ticks <- time.Unix(10, 0)
	line, err := bufio.NewReader(response.Body).ReadString('\n')
	if err != nil || line != "{\"type\":\"ping\"}\n" {
		t.Fatalf("ping line = %q error=%v", line, err)
	}
}

func TestStreamWritesOrderedTopicsThenStagedCommands(t *testing.T) {
	hub := hostevents.New()
	for _, topic := range []string{"lifecycle", "worker-url", "update", "preferences", "acquisition"} {
		hub.SetTopic(topic, topic)
	}
	hub.SendCommand("", "notification-failure", time.Minute, true)
	server := httptest.NewServer(&Server{Hub: hub})
	defer server.Close()
	response, err := server.Client().Get(server.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	for index, topic := range []string{"lifecycle", "worker-url", "update", "preferences", "acquisition"} {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read topic %s: %v", topic, err)
		}
		var message hostevents.Message
		if err := json.Unmarshal(line, &message); err != nil {
			t.Fatal(err)
		}
		if message.Type != "state" || message.Topic != topic {
			t.Fatalf("initial[%d] = %+v, want state %s", index, message, topic)
		}
	}
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var command hostevents.Message
	if err := json.Unmarshal(line, &command); err != nil {
		t.Fatal(err)
	}
	if command.Type != "command" || command.Name != "notification-failure" {
		t.Fatalf("staged message = %+v, want command after state snapshot", command)
	}
}

type blockingStreamWriter struct {
	header  http.Header
	started chan struct{}
	release chan struct{}
	once    sync.Once
	close   sync.Once
	writes  atomic.Int32
	cutoff  atomic.Bool
}

func (w *blockingStreamWriter) Header() http.Header { return w.header }
func (w *blockingStreamWriter) WriteHeader(int)     {}
func (w *blockingStreamWriter) Flush()              {}
func (w *blockingStreamWriter) Write(value []byte) (int, error) {
	w.writes.Add(1)
	w.once.Do(func() {
		close(w.started)
		<-w.release
	})
	if w.cutoff.Load() {
		return 0, http.ErrHandlerTimeout
	}
	return len(value), nil
}
func (w *blockingStreamWriter) SetWriteDeadline(deadline time.Time) error {
	if !deadline.IsZero() && !deadline.After(time.Now()) {
		w.cutoff.Store(true)
		w.close.Do(func() { close(w.release) })
	}
	return nil
}

func TestFullStreamQueueClosesConnection(t *testing.T) {
	hub := hostevents.New()
	hub.SetTopic("initial", "ready")
	server := &Server{Hub: hub}
	writer := &blockingStreamWriter{header: make(http.Header), started: make(chan struct{}), release: make(chan struct{})}
	finished := make(chan struct{})
	go func() {
		server.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/stream", nil))
		close(finished)
	}()
	defer writer.close.Do(func() { close(writer.release) })
	select {
	case <-writer.started:
	case <-time.After(time.Second):
		t.Fatal("stream did not start writing its initial state")
	}
	for index := 0; index <= 256; index++ {
		hub.SetTopic("overflow", fmt.Sprintf("%d", index))
	}
	writer.close.Do(func() { close(writer.release) })
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("stream handler did not close after its output queue filled")
	}
}

func TestNewStreamInterruptsBlockedOldWriteBeforeStarting(t *testing.T) {
	hub := hostevents.New()
	tracker := presence.New()
	clock := newControlledStreamClock()
	server := &Server{Hub: hub, Presence: tracker, streamClock: clock}
	oldWriter := &blockingStreamWriter{header: make(http.Header), started: make(chan struct{}), release: make(chan struct{})}
	defer oldWriter.close.Do(func() { close(oldWriter.release) })
	oldFinished := make(chan struct{})
	go func() {
		server.ServeHTTP(oldWriter, httptest.NewRequest(http.MethodGet, "/stream", nil))
		close(oldFinished)
	}()
	oldTicker := receiveControlledTicker(t, clock)
	server.streamMu.Lock()
	oldSubscription := server.streamSub
	server.streamMu.Unlock()
	if oldSubscription == nil {
		t.Fatal("old stream has no active subscription")
	}
	tracker.SetFocused("workspace", true)
	hub.SetTopic("lifecycle", "ready")
	select {
	case <-oldWriter.started:
	case <-time.After(time.Second):
		t.Fatal("old stream did not begin its blocked state write")
	}

	secondContext, cancelSecond := context.WithCancel(context.Background())
	defer cancelSecond()
	secondRequest := httptest.NewRequest(http.MethodGet, "/stream", nil).WithContext(secondContext)
	secondWriter := httptest.NewRecorder()
	secondFinished := make(chan struct{})
	go func() {
		server.ServeHTTP(secondWriter, secondRequest)
		close(secondFinished)
	}()
	select {
	case <-oldSubscription.Done:
	case <-time.After(time.Second):
		t.Fatal("new connection did not close the old subscription")
	}
	newTicker := receiveControlledTicker(t, clock)
	if newTicker == nil {
		t.Fatal("replacement stream has no ping ticker")
	}
	// Closing the old subscription wakes its readers before replacement setup
	// has cleared presence. The new ticker marks completed initial delivery.
	if tracker.AnyFocused() {
		t.Fatal("new connection did not clear presence")
	}
	select {
	case <-oldFinished:
	case <-time.After(time.Second):
		t.Fatal("old blocked writer was not interrupted")
	}
	if oldWriter.writes.Load() != 1 {
		t.Fatalf("old stream wrote %d rows, want only the blocked initial write", oldWriter.writes.Load())
	}
	oldTicker.ticks <- time.Unix(10, 0)
	if oldWriter.writes.Load() != 1 {
		t.Fatal("old stream wrote a ping after replacement")
	}
	if body := secondWriter.Body.String(); !strings.Contains(body, `"topic":"lifecycle"`) {
		t.Fatalf("replacement stream did not write its initial state: %q", body)
	}

	server.streamMu.Lock()
	newSubscription := server.streamSub
	server.streamMu.Unlock()
	if newSubscription == nil {
		t.Fatal("replacement stream has no active subscription")
	}
	tracker.SetFocused("workspace-2", true)
	cancelSecond()
	select {
	case <-newSubscription.Done:
	case <-time.After(time.Second):
		t.Fatal("closing replacement request did not close its subscription")
	}
	deadline := time.Now().Add(time.Second)
	for tracker.AnyFocused() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if tracker.AnyFocused() {
		t.Fatal("replacement disconnect did not clear presence")
	}
	select {
	case <-secondFinished:
	case <-time.After(time.Second):
		t.Fatal("replacement stream did not stop after cancellation")
	}
}

func TestNewStreamClosesOldSubscriptionAndStopsMessages(t *testing.T) {
	hub := hostevents.New()
	hub.SetTopic("lifecycle", "ready")
	tracker := presence.New()
	interactions := dshinteraction.New()
	removed := make(chan string, 4)
	interactions.OnRemoved(func(instance, sessionID string, _ dshinteraction.Interaction) {
		removed <- instance + ":" + sessionID
	})
	clock := newControlledStreamClock()
	server := &Server{Hub: hub, Presence: tracker, Interactions: interactions, streamClock: clock}
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	client := httpServer.Client()

	first, err := client.Get(httpServer.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	firstReader := bufio.NewReader(first.Body)
	if line, err := firstReader.ReadString('\n'); err != nil || !strings.Contains(line, `"topic":"lifecycle"`) || strings.Contains(line, `"window"`) {
		t.Fatalf("initial state line = %q error=%v", line, err)
	}
	firstTicker := receiveControlledTicker(t, clock)
	server.streamMu.Lock()
	oldSubscription := server.streamSub
	server.streamMu.Unlock()
	if oldSubscription == nil {
		t.Fatal("first stream has no active subscription")
	}
	if err := interactions.Report("workspace", dshinteraction.Report{Instance: "page-old", SessionID: "session-1", Kind: "question", Key: "question:1"}); err != nil {
		t.Fatal(err)
	}
	tracker.SetFocused("workspace", true)
	second, err := client.Get(httpServer.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	secondReader := bufio.NewReader(second.Body)
	if line, err := secondReader.ReadString('\n'); err != nil || !strings.Contains(line, `"topic":"lifecycle"`) {
		t.Fatalf("replacement initial state line = %q error=%v", line, err)
	}
	secondTicker := receiveControlledTicker(t, clock)
	select {
	case <-oldSubscription.Done:
	case <-time.After(time.Second):
		t.Fatal("replacement did not close the old Hub subscription")
	}
	if tracker.AnyFocused() {
		t.Fatal("replacing the stream did not clear old presence")
	}
	if _, ok := interactions.Owner("page-old"); ok {
		t.Fatal("replacing the stream did not clear old DSH interaction state")
	}
	select {
	case got := <-removed:
		if got != "page-old:session-1" {
			t.Fatalf("replacement removed %q, want old page interaction", got)
		}
	case <-time.After(time.Second):
		t.Fatal("replacing the stream did not remove old DSH interactions")
	}
	oldLine := make(chan struct {
		line string
		err  error
	}, 1)
	go func() {
		line, err := firstReader.ReadString('\n')
		oldLine <- struct {
			line string
			err  error
		}{line, err}
	}()
	firstTicker.ticks <- time.Unix(10, 0)
	hub.SetTopic("lifecycle", "restarting")
	line, err := secondReader.ReadString('\n')
	if err != nil || !strings.Contains(line, `"value":"restarting"`) {
		t.Fatalf("replacement stream state = %q error=%v", line, err)
	}
	hub.SendCommand("", "background-stopping", time.Minute, true)
	line, err = secondReader.ReadString('\n')
	if err != nil || !strings.Contains(line, `"name":"background-stopping"`) {
		t.Fatalf("replacement stream command = %q error=%v", line, err)
	}
	secondTicker.ticks <- time.Unix(20, 0)
	line, err = secondReader.ReadString('\n')
	if err != nil || line != "{\"type\":\"ping\"}\n" {
		t.Fatalf("replacement stream ping = %q error=%v", line, err)
	}
	select {
	case result := <-oldLine:
		if result.err == nil || result.line != "" {
			t.Fatalf("old stream wrote after replacement: line=%q error=%v", result.line, result.err)
		}
	case <-time.After(time.Second):
		t.Fatal("old stream did not end after replacement")
	}
	server.streamMu.Lock()
	newSubscription := server.streamSub
	server.streamMu.Unlock()
	if newSubscription == nil {
		t.Fatal("replacement stream has no active subscription")
	}
	if err := interactions.Report("workspace-2", dshinteraction.Report{Instance: "page-new", SessionID: "session-2", Kind: "approval", Key: "approval:2"}); err != nil {
		t.Fatal(err)
	}
	tracker.SetFocused("workspace-2", true)
	_ = second.Body.Close()
	select {
	case <-newSubscription.Done:
	case <-time.After(time.Second):
		t.Fatal("closing the replacement stream did not close its subscription")
	}
	deadline := time.Now().Add(time.Second)
	for tracker.AnyFocused() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if tracker.AnyFocused() {
		t.Fatal("disconnect did not clear all presence")
	}
	select {
	case got := <-removed:
		if got != "page-new:session-2" {
			t.Fatalf("disconnect removed %q, want new page interaction", got)
		}
	case <-time.After(time.Second):
		t.Fatal("disconnect did not clear all DSH interactions")
	}
	if _, ok := interactions.Owner("page-new"); ok {
		t.Fatal("disconnect left DSH interaction state")
	}
	_ = first.Body.Close()
	_ = second.Body.Close()
}

func receiveControlledTicker(t *testing.T, clock *controlledStreamClock) *controlledStreamTicker {
	t.Helper()
	select {
	case ticker := <-clock.created:
		if interval := <-clock.intervals; interval != streamPingInterval {
			t.Fatalf("ping interval = %s, want %s", interval, streamPingInterval)
		}
		return ticker
	case <-time.After(time.Second):
		t.Fatal("stream did not install its ping ticker")
		return nil
	}
}

func TestStreamRejectsOriginAndNonGetRequests(t *testing.T) {
	server := &Server{Hub: hostevents.New()}
	for _, test := range []struct {
		method string
		origin string
		status int
	}{{http.MethodGet, "https://example.test", http.StatusForbidden}, {http.MethodPost, "", http.StatusMethodNotAllowed}} {
		request := httptest.NewRequest(test.method, "/stream", strings.NewReader(""))
		if test.origin != "" {
			request.Header.Set("Origin", test.origin)
		}
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		if recorder.Code != test.status {
			t.Errorf("%s stream origin=%q status=%d, want %d", test.method, test.origin, recorder.Code, test.status)
		}
	}
}

// Transport qualification only: native peer admission is exercised by the real UI gate.
func TestAdmittedStreamsReplaceOnlyTheirOwnWindow(t *testing.T) {
	doneA, doneB := make(chan struct{}), make(chan struct{})
	var retiredA, retiredB atomic.Int32
	h := hostevents.New()
	s := &Server{Hub: h, UIStreamScope: func(_ context.Context, key string) (UIStreamAdmission, error) {
		switch key {
		case "a":
			return UIStreamAdmission{Key: key, Windows: []string{"workspace"}, Done: doneA, Retire: func() { retiredA.Add(1) }}, nil
		case "b":
			return UIStreamAdmission{Key: key, Windows: []string{"workspace-2"}, Done: doneB, Retire: func() { retiredB.Add(1) }}, nil
		}
		return UIStreamAdmission{}, errors.New("denied")
	}}
	server := httptest.NewServer(s)
	defer server.Close()
	a, e := server.Client().Get(server.URL + "/stream?windowLease=a")
	if e != nil {
		t.Fatal(e)
	}
	defer a.Body.Close()
	b, e := server.Client().Get(server.URL + "/stream?windowLease=b")
	if e != nil {
		t.Fatal(e)
	}
	defer b.Body.Close()
	a2, e := server.Client().Get(server.URL + "/stream?windowLease=a")
	if e != nil {
		t.Fatal(e)
	}
	defer a2.Body.Close()
	if _, e := bufio.NewReader(a.Body).ReadString('\n'); e == nil {
		t.Fatal("old A remains live")
	}
	close(doneA)
	if _, e := bufio.NewReader(a2.Body).ReadString('\n'); e == nil {
		t.Fatal("closed A lease remains live")
	}
	h.SendCommand("workspace-2", "still-alive", time.Minute, true)
	if line, e := bufio.NewReader(b.Body).ReadString('\n'); e != nil || len(line) == 0 {
		t.Fatalf("B stream lost: %q %v", line, e)
	}
	if retiredB.Load() != 0 {
		t.Fatal("A retirement cleared B")
	}
	close(doneB)
}

func TestWaitingReplacementHasNoEffectsAfterAdmissionExpires(t *testing.T) {
	for _, reason := range []string{"canceled", "retired"} {
		t.Run(reason, func(t *testing.T) {
			done := make(chan struct{})
			entered := make(chan struct{})
			var canceled atomic.Int32
			owner := &uiStreamOwner{cancel: func() { canceled.Add(1) }}
			owner.start.Lock()
			h := hostevents.New()
			h.SendCommand("workspace", "staged", time.Minute, true)
			s := &Server{Hub: h, uiStreams: map[string]*uiStreamOwner{"lease": owner}, UIStreamScope: func(context.Context, string) (UIStreamAdmission, error) {
				close(entered)
				return UIStreamAdmission{Key: "lease", Windows: []string{"workspace"}, Done: done}, nil
			}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			finished := make(chan struct{})
			go func() {
				s.serveUIStream(httptest.NewRecorder(), httptest.NewRequest("GET", "/stream", nil).WithContext(ctx))
				close(finished)
			}()
			<-entered
			if reason == "canceled" {
				cancel()
			} else {
				close(done)
			}
			owner.start.Unlock()
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("replacement remained blocked")
			}
			if canceled.Load() != 0 {
				t.Fatal("invalid replacement canceled valid predecessor")
			}
			sub, initial := h.SubscribeWindows([]string{"workspace"})
			defer sub.Close()
			if len(initial) != 1 || initial[0].Name != "staged" {
				t.Fatalf("invalid replacement consumed staged: %+v", initial)
			}
		})
	}
}

func TestWindowLeaseRetiresOwnerAfterHandlerDisconnected(t *testing.T) {
	for _, early := range []bool{false, true} {
		t.Run(fmt.Sprint(early), func(t *testing.T) {
			done := make(chan struct{})
			retired := make(chan struct{}, 1)
			s := &Server{Hub: hostevents.New(), UIStreamScope: func(context.Context, string) (UIStreamAdmission, error) {
				return UIStreamAdmission{Key: "lease", Windows: []string{"workspace"}, Done: done, Retire: func() { retired <- struct{}{} }}, nil
			}}
			ctx, cancel := context.WithCancel(context.Background())
			if early {
				cancel()
			} else {
				s.Hub.SetTopic("state", true)
			}
			finished := make(chan struct{})
			writer := httptest.NewRecorder()
			go func() {
				s.serveUIStream(writer, httptest.NewRequest("GET", "/stream", nil).WithContext(ctx))
				close(finished)
			}()
			if !early {
				// Retire callback confirms the active handler has relinquished its owner.
				for deadline := time.Now().Add(time.Second); ; {
					s.uiStreamsMu.Lock()
					o := s.uiStreams["lease"]
					s.uiStreamsMu.Unlock()
					active := false
					if o != nil {
						o.mu.Lock()
						active = o.cancel != nil
						o.mu.Unlock()
					}
					if active {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("stream not active")
					}
					time.Sleep(time.Millisecond)
				}
				cancel()
				select {
				case <-retired:
				case <-time.After(time.Second):
					t.Fatal("handler did not retire")
				}
			}
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("handler did not finish")
			}
			s.uiStreamsMu.Lock()
			before := len(s.uiStreams)
			s.uiStreamsMu.Unlock()
			if before != 1 {
				t.Fatal("window owner not retained while live")
			}
			close(done)
			for deadline := time.Now().Add(time.Second); ; {
				s.uiStreamsMu.Lock()
				n := len(s.uiStreams)
				s.uiStreamsMu.Unlock()
				if n == 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("closed lease leaked owner")
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
}
