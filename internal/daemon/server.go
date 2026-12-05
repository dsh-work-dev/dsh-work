package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/local/dsh-work/internal/accountcallback"
	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/dshinteraction"
	"github.com/local/dsh-work/internal/hostevents"
	"github.com/local/dsh-work/internal/lifecycle"
	"github.com/local/dsh-work/internal/logging"
	"github.com/local/dsh-work/internal/presence"
	"github.com/local/dsh-work/internal/settings"
	"github.com/local/dsh-work/internal/supervisor"
	"github.com/local/dsh-work/internal/workerchannel"
	"github.com/local/dsh-work/internal/workeripc"
)

type Snapshot struct {
	Protocol, PID int
	Root, URL     string
	Status        lifecycle.Status
	Capabilities  lifecycle.Capabilities
	Preferences   settings.Values
	Update        UpdateSnapshot
	Diagnostics   supervisor.Diagnostics
	// AccountCallback is the origin of the daemon's account sign-in callback
	// listener (docs/architecture.md, Account sign-in), or empty when it is
	// unavailable.
	AccountCallback string
}
type Server struct {
	Services          map[string]any
	Host              *app.Host
	Channel           *workerchannel.Adapter
	AccountCallback   *accountcallback.AccountCallbackServer
	Settings          *settings.Manager
	Root              string
	PID               int
	OpenUI            func(string) error
	PrepareQuit       func(context.Context) error
	CapabilitiesState func(context.Context) lifecycle.Capabilities
	// UpdateState and UpdateCommand expose the daemon-owned updater to trusted
	// local clients. The UI renders UpdateState and sends explicit actions;
	// provider and staging details remain inside the daemon process.
	UpdateState   func() UpdateSnapshot
	UpdateCommand func(context.Context, UpdateAction) error
	Hub           *hostevents.Hub
	Presence      *presence.Tracker
	Interactions  *dshinteraction.Store
	Media         http.Handler
	BrowserNative http.Handler
	// Maintenance reports whether the current-user installer owns the
	// maintenance boundary. Read-only snapshots remain available while the
	// boundary is held; all mutable service calls are rejected at this daemon
	// authority. HostService.Quit is the one installer stop handshake.
	Maintenance   func() bool
	draining      atomic.Bool
	activeMu      sync.Mutex
	active        map[uint64]context.CancelFunc
	activeNext    uint64
	UIStreamScope func(context.Context, string) (UIStreamAdmission, error)
	uiStreamsMu   sync.Mutex
	uiStreams     map[string]*uiStreamOwner
	streamStartMu sync.Mutex
	streamWriteMu sync.Mutex
	streamMu      sync.Mutex
	streamCancel  context.CancelFunc
	streamSub     *hostevents.Subscription
	streamID      uint64
	streamClock   streamClock
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Body != nil && r.Body != http.NoBody {
		// Request bodies can remain active while a duplex Worker response is
		// being delivered. Do not let the HTTP/1 server reuse this pipe until
		// its body reader has been torn down.
		w.Header().Set("Connection", "close")
	}
	// Browser requests cannot supply this transport: the listener is an ACL-
	// restricted local named pipe. Reject forwarded Web origins nonetheless.
	if r.Header.Get("Origin") != "" && r.URL.Path != "/worker" {
		http.Error(w, "forbidden", 403)
		return
	}
	switch r.URL.Path {
	case "/stream":
		s.serveStream(w, r)
	case "/snapshot":
		state := Snapshot{Protocol: Protocol, PID: s.PID, Root: s.Root, Status: s.Host.Status(), Diagnostics: s.Host.Diagnostics(), AccountCallback: s.AccountCallback.Origin()}
		if state.Status.State == lifecycle.StateReady {
			state.URL = state.Status.WorkspaceURL
		} else if state.Status.State == lifecycle.StateStarting {
			state.URL = s.Host.WebBootURL()
		}
		if s.Settings != nil {
			state.Preferences, _ = s.Settings.Snapshot(r.Context())
		}
		if s.UpdateState != nil {
			state.Update = s.UpdateState()
		}
		if s.CapabilitiesState != nil {
			state.Capabilities = s.CapabilitiesState(r.Context())
		}
		writeJSON(w, state)
	case "/control":
		var call Call
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&call); err != nil {
			http.Error(w, "invalid call", 400)
			return
		}
		if isQuitCall(call) {
			if s.PrepareQuit != nil {
				if err := s.PrepareQuit(r.Context()); err != nil {
					writeJSON(w, Result{Error: err.Error()})
					return
				}
			}
			// Quit is the installer's stop handshake. Mark the daemon draining
			// before invoking it so a concurrent mutable call cannot pass the
			// maintenance check, and cancel calls that were already in flight.
			s.beginDrain()
		}
		if s.maintenanceBusy() && !maintenanceCallAllowed(call) {
			writeJSON(w, Result{Error: maintenanceFailure().Error()})
			return
		}
		value, err := s.invoke(r.Context(), call)
		logCall(call, err)
		if isQuitCall(call) && err != nil {
			s.ResetDrain()
		}
		result := Result{Value: value}
		if err != nil {
			result.Error = err.Error()
		}
		writeJSON(w, result)
	case "/open":
		if s.maintenanceBusy() {
			http.Error(w, maintenanceFailure().Error(), http.StatusServiceUnavailable)
			return
		}
		var section string
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&section) != nil {
			http.Error(w, "invalid section", 400)
			return
		}
		if err := s.OpenUI(section); err != nil {
			http.Error(w, err.Error(), 503)
			return
		}
		writeJSON(w, true)
	default:
		if strings.HasPrefix(r.URL.Path, "/browser-native/") {
			if s.maintenanceBusy() {
				http.Error(w, maintenanceFailure().Error(), http.StatusServiceUnavailable)
				return
			}
			if s.BrowserNative != nil {
				s.BrowserNative.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/worker" {
			if s.maintenanceBusy() {
				http.Error(w, maintenanceFailure().Error(), http.StatusServiceUnavailable)
				return
			}
			s.forwardWorker(w, r)
			return
		}
		if s.Media != nil {
			s.Media.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}
}

func (s *Server) maintenanceBusy() bool {
	return s != nil && (s.draining.Load() || s.Maintenance != nil && s.Maintenance())
}

func isQuitCall(call Call) bool {
	return call.Service == "HostService" && call.Method == "Quit" && isWorkspaceSurface(call.Surface) && len(call.Args) == 0
}

func (s *Server) beginDrain() {
	if s == nil || s.draining.Swap(true) {
		return
	}
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	for _, cancel := range s.active {
		cancel()
	}
}

// BeginDrain starts the daemon stop boundary for trusted in-process controls.
// Remote HostService.Quit calls enter the same path through ServeHTTP.
func (s *Server) BeginDrain() {
	s.beginDrain()
}

// ResetDrain reopens mutable calls after a requested quit failed its cleanup
// phase. A successful quit tears down the daemon, so only that recovery path
// needs to clear the transient drain state.
func (s *Server) ResetDrain() {
	if s != nil {
		s.draining.Store(false)
	}
}

func (s *Server) trackCall(cancel context.CancelFunc) func() {
	s.activeMu.Lock()
	if s.active == nil {
		s.active = make(map[uint64]context.CancelFunc)
	}
	s.activeNext++
	id := s.activeNext
	s.active[id] = cancel
	draining := s.draining.Load()
	s.activeMu.Unlock()
	if draining {
		cancel()
	}
	return func() {
		s.activeMu.Lock()
		delete(s.active, id)
		s.activeMu.Unlock()
	}
}

func maintenanceCallAllowed(call Call) bool {
	if call.Service == "HostService" {
		switch call.Method {
		case "GetStatus", "GetWorkspaceStatus", "GetAppearance", "GetCapabilities", "GetLocale", "GetStartupOutput", "Quit", "ReportWebBoot":
			return true
		}
	}
	// Final native-window disposal remains available during a daemon drain;
	// it cannot admit a new view or Agent action.
	if call.Service == "EmbeddedBrowserService" {
		return call.Method == "Closed"
	}

	if call.Service == "WindowService" {
		return call.Method == "SetFocus" || call.Method == "Closed"
	}
	if call.Service == "DSHPageService" {
		return call.Method == "ReportSessionOpened" || call.Method == "ReportInteraction" || call.Method == "ResetInteractions"
	}
	if call.Service == "ManagerService" {
		switch call.Method {
		case "GetSnapshot", "ListProfileBackups", "PreviewRestorePoint":
			return true
		}
	}
	if call.Service == "AutomationService" && call.Method == "GetAutomation" {
		return true
	}
	if call.Service == "SettingsService" && call.Method == "GetSettings" {
		return true
	}
	if call.Service == "StorageService" {
		return call.Method == "GetLocations" || call.Method == "DefaultUserDataPath"
	}
	if call.Service == "PetSettingsService" {
		switch call.Method {
		case "GetPetPanel", "GetPetOverlay", "GetPetPresentation", "GetPetPreview", "GetPetPlayback":
			return true
		}
	}
	return false
}

func maintenanceFailure() lifecycle.Failure {
	return lifecycle.Failure{
		Code:          lifecycle.ErrorManagerOperationBusy,
		Summary:       "DSH Work is being updated.",
		Retryable:     true,
		CorrelationID: lifecycle.NewCorrelationID(),
		Detail:        "Wait for the installer to finish, then retry the command.",
	}
}

// Only the existing typed service binding methods are exported. Fields,
// constructors, Host internals and methods without a context are inaccessible.
func (s *Server) invoke(ctx context.Context, call Call) (data json.RawMessage, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			logging.Module(logging.ModIPC).Error("call panicked", "service", call.Service, "method", call.Method, "panic", fmt.Sprint(recovered), "stack", string(debug.Stack()))
			data = nil
			err = errors.New("background call failed")
		}
	}()
	if !isWorkspaceSurface(call.Surface) {
		return nil, errors.New("invalid client surface")
	}
	service, ok := s.Services[call.Service]
	if !ok {
		return nil, errors.New("unknown service")
	}
	method := reflect.ValueOf(service).MethodByName(call.Method)
	if !method.IsValid() {
		return nil, errors.New("unknown method")
	}
	t := method.Type()
	if t.NumIn() == 0 || t.In(0) != reflect.TypeOf((*context.Context)(nil)).Elem() || t.NumIn() != len(call.Args)+1 {
		return nil, errors.New("invalid arguments")
	}
	if s.draining.Load() && !maintenanceCallAllowed(call) {
		return nil, maintenanceFailure()
	}
	// Owner-bound picker and read-only overview requests follow their client;
	// accepted manager operations survive the connection. Shutdown tracks both.
	base := ctx
	if !(call.Service == "OverviewService" && call.Method == "GetSnapshot") &&
		!(call.Service == "EmbeddedBrowserService" && call.Method == "OpenArtifact") {
		base = context.WithoutCancel(ctx)
	}
	base = app.LocalClientContext(base, call.Surface)
	operationCtx, cancel := context.WithCancel(base)
	defer cancel()
	stopTracking := s.trackCall(cancel)
	defer stopTracking()
	args := []reflect.Value{reflect.ValueOf(operationCtx)}
	for i, raw := range call.Args {
		value := reflect.New(t.In(i + 1))
		if err := json.Unmarshal(raw, value.Interface()); err != nil {
			return nil, err
		}
		args = append(args, value.Elem())
	}
	results := method.Call(args)
	if len(results) > 0 && t.Out(len(results)-1) == reflect.TypeOf((*error)(nil)).Elem() {
		last := results[len(results)-1]
		results = results[:len(results)-1]
		if !last.IsNil() {
			return nil, last.Interface().(error)
		}
	}
	if len(results) == 0 {
		return json.RawMessage("null"), nil
	}
	return json.Marshal(results[0].Interface())
}

func logCall(call Call, err error) {
	if err == nil {
		return
	}
	logger := logging.Module(logging.ModIPC)
	var failure lifecycle.Failure
	var pointer *lifecycle.Failure
	if errors.As(err, &pointer) && pointer != nil {
		failure = *pointer
	} else if !errors.As(err, &failure) {
		logger.Warn("call failed", append([]any{"service", call.Service, "method", call.Method}, logging.ErrAttrs(err, "")...)...)
		return
	}
	if failure.Code == lifecycle.ErrorCancelled {
		logger.Info("call cancelled", "service", call.Service, "method", call.Method)
		return
	}
	logger.Error("call failed", append([]any{"service", call.Service, "method", call.Method, "op", failure.CorrelationID}, logging.ErrAttrs(failure, "")...)...)
}

func (s *Server) forwardWorker(w http.ResponseWriter, r *http.Request) {
	// The Worker may produce response chunks before consuming the upload.
	// Go HTTP/1 otherwise drains the request on the first response write,
	// deadlocking the existing Wails upload acknowledgements/download credits.
	// Bodyless requests, such as the OAuth callback relayed from the daemon's
	// own listener, have no upload to interleave and need no duplex writer.
	if err := http.NewResponseController(w).EnableFullDuplex(); err != nil && r.Body != nil && r.Body != http.NoBody {
		http.Error(w, "duplex transport unavailable", http.StatusInternalServerError)
		return
	}
	current := s.Channel.Current()
	if current == nil || r.Header.Get("X-DSH-Generation") != current.Generation() {
		http.Error(w, "Worker expired", 410)
		return
	}
	path := r.Header.Get("X-DSH-Path")
	if len(path) == 0 || path[0] != '/' {
		http.Error(w, "invalid Worker path", 400)
		return
	}
	decodedPath, err := url.PathUnescape(path)
	if err != nil {
		http.Error(w, "invalid Worker path", 400)
		return
	}
	if isPluginRestartPath(decodedPath) {
		servePluginRestart(w, r, current, decodedPath, s.Host.RestartGeneration)
		return
	}
	if err := s.prepareAccountSignInRequest(r, decodedPath, current.Generation()); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errAccountCallbackUnavailable) {
			status = http.StatusServiceUnavailable
		}
		http.Error(w, err.Error(), status)
		return
	}
	if isWorkerUpgrade(r) {
		forwardWorkerUpgrade(w, r, current, decodedPath, path)
		return
	}
	forwardWorkerRequest(w, r, current, decodedPath, path)
}

var errAccountCallbackUnavailable = errors.New("account sign-in callback unavailable")

func (s *Server) prepareAccountSignInRequest(r *http.Request, path, generation string) error {
	if r.Method != http.MethodPost || path != "/api/account/startSignIn" {
		return nil
	}
	if s.AccountCallback == nil || s.AccountCallback.Origin() == "" {
		return errAccountCallbackUnavailable
	}
	body, err := accountcallback.RewriteSignInBody(r.Body, s.AccountCallback.Origin())
	if r.Body != nil {
		_ = r.Body.Close()
	}
	if err != nil {
		return errors.New("invalid account sign-in request")
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.TransferEncoding = nil
	s.AccountCallback.SetGeneration(generation)
	return nil
}

// ServeAccountCallback routes the OAuth return through the daemon's active
// Worker generation. The listener is daemon-owned so a UI client restart does
// not invalidate DSH's in-flight browser authorization URL.
func (s *Server) ServeAccountCallback(w http.ResponseWriter, r *http.Request, generation string) {
	s.ServeHTTP(w, accountCallbackWorkerRequest(r, generation))
}

func accountCallbackWorkerRequest(r *http.Request, generation string) *http.Request {
	forwarded := r.Clone(r.Context())
	callbackPath := r.URL.EscapedPath()
	forwarded.URL = &url.URL{Path: "/worker", RawQuery: r.URL.RawQuery}
	forwarded.RequestURI = ""
	forwarded.Header = make(http.Header)
	forwarded.Header.Set("X-DSH-Path", callbackPath)
	forwarded.Header.Set("X-DSH-Generation", generation)
	return forwarded
}

func isWorkerUpgrade(r *http.Request) bool {
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return false
	}
	for _, value := range r.Header.Values("Connection") {
		for _, token := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
				return true
			}
		}
	}
	return false
}

func forwardWorkerUpgrade(w http.ResponseWriter, r *http.Request, current workerchannel.Session, decodedPath, rawPath string) {
	proxy := httputil.ReverseProxy{Director: func(out *http.Request) {
		out.URL.Scheme = "http"
		out.URL.Host = "127.0.0.1:1"
		out.Host = out.URL.Host
		out.URL.Path = decodedPath
		out.URL.RawPath = rawPath
		out.Header.Del("X-DSH-Path")
		out.Header.Del("X-DSH-Generation")
		out.Header.Del("Cookie")
		out.Header.Del("Authorization")
		out.Header.Set("Origin", workeripc.Origin)
	}, Transport: workerTransport{client: current.Client()}, FlushInterval: -1, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "Worker unavailable", http.StatusBadGateway)
	}}
	proxy.ServeHTTP(w, r)
}

// forwardWorkerRequest owns both sides of a full-duplex HTTP/1 request. The
// standard ReverseProxy can return after the upstream response ends while its
// transport goroutine is still reading the incoming request body. net/http then
// starts its keep-alive read on the same connection and panics with
// "invalid concurrent Body.Read call". Keeping the body read under our control
// lets cancellation close it and wait for that read before the handler returns.
func forwardWorkerRequest(w http.ResponseWriter, r *http.Request, current workerchannel.Session, decodedPath, rawPath string) {
	ctx, cancel := context.WithCancel(r.Context())

	var requestBody *trackedRequestBody
	defer func() {
		cancel()
		if requestBody != nil {
			// A full-duplex response may finish before the browser closes its
			// upload stream. Interrupt an in-flight server-body read before
			// closing it; Request.Body.Close itself waits for that read's mutex.
			controller := http.NewResponseController(w)
			_ = controller.SetReadDeadline(time.Now())
			_ = requestBody.Close()
			requestBody.Wait()
			_ = controller.SetReadDeadline(time.Time{})
		}
	}()
	out := r.Clone(ctx)
	out.RequestURI = ""
	out.URL = &url.URL{
		Scheme:   "http",
		Host:     "127.0.0.1:1",
		Path:     decodedPath,
		RawPath:  rawPath,
		RawQuery: r.URL.RawQuery,
	}
	out.Host = out.URL.Host
	out.Close = false
	for _, name := range []string{
		"X-DSH-Path", "X-DSH-Generation", "Cookie", "Authorization",
		"Connection", "Upgrade", "Transfer-Encoding", "Content-Length",
		"Proxy-Authorization", "Proxy-Connection",
	} {
		out.Header.Del(name)
	}
	out.Header.Set("Origin", workeripc.Origin)
	if r.Body == nil || r.Body == http.NoBody {
		out.Body = nil
		out.ContentLength = 0
	} else {
		requestBody = newTrackedRequestBody(r.Body)
		out.Body = requestBody
		out.GetBody = nil
		// The incoming named-pipe HTTP/1 connection cannot be reused while a
		// browser upload is being cancelled. Mark it for close so net/http does
		// not start its next keep-alive read before the body teardown settles.
		w.Header().Set("Connection", "close")
	}

	response, err := (workerTransport{client: current.Client()}).RoundTrip(out)
	if err != nil {
		// RoundTrip can fail while the upload is still open (for example when
		// the Worker is being replaced). Keep this daemon connection one-shot
		// before writing the error so net/http never starts its next request
		// read while the request body teardown is in progress.
		w.Header().Set("Connection", "close")
		http.Error(w, "Worker unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	if err := writeWorkerResponse(w, r, response); err != nil {
		// The downstream UI may have cancelled after receiving enough of a
		// stream. The deferred body close still synchronizes the upload reader.
		return
	}
}

func writeWorkerResponse(w http.ResponseWriter, request *http.Request, response *http.Response) error {
	copyWorkerResponseHeaders(w.Header(), response.Header)
	w.WriteHeader(response.StatusCode)
	if request.Method == http.MethodHead || response.StatusCode == http.StatusNoContent || response.StatusCode == http.StatusResetContent || response.StatusCode == http.StatusNotModified {
		return nil
	}
	flush := http.NewResponseController(w).Flush
	buffer := make([]byte, 32<<10)
	for {
		n, err := response.Body.Read(buffer)
		if n > 0 {
			if _, writeErr := w.Write(buffer[:n]); writeErr != nil {
				return writeErr
			}
			_ = flush()
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func copyWorkerResponseHeaders(dst, src http.Header) {
	hopByHop := map[string]struct{}{
		"Connection": {}, "Keep-Alive": {}, "Proxy-Authenticate": {},
		"Proxy-Authorization": {}, "Te": {}, "Trailer": {},
		"Transfer-Encoding": {}, "Upgrade": {},
	}
	for _, value := range src.Values("Connection") {
		for _, name := range strings.Split(value, ",") {
			hopByHop[http.CanonicalHeaderKey(strings.TrimSpace(name))] = struct{}{}
		}
	}
	for name, values := range src {
		if _, skip := hopByHop[http.CanonicalHeaderKey(name)]; skip {
			continue
		}
		dst[name] = append([]string(nil), values...)
	}
}

type trackedRequestBody struct {
	src       io.ReadCloser
	done      chan struct{}
	doneOnce  sync.Once
	closeOnce sync.Once
	mu        sync.Mutex
	closed    bool
	reading   bool
}

func newTrackedRequestBody(src io.ReadCloser) *trackedRequestBody {
	return &trackedRequestBody{src: src, done: make(chan struct{})}
}

func (b *trackedRequestBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	b.reading = true
	b.mu.Unlock()

	n, err := b.src.Read(p)
	b.mu.Lock()
	b.reading = false
	closed := b.closed
	b.mu.Unlock()
	if err != nil || closed {
		b.finish()
	}
	return n, err
}

func (b *trackedRequestBody) Close() error {
	b.mu.Lock()
	wasClosed := b.closed
	b.closed = true
	reading := b.reading
	b.mu.Unlock()
	var closeErr error
	if !wasClosed {
		b.closeOnce.Do(func() { closeErr = b.src.Close() })
	}
	if !reading {
		b.finish()
	}
	return closeErr
}

func (b *trackedRequestBody) finish() { b.doneOnce.Do(func() { close(b.done) }) }

func (b *trackedRequestBody) Wait() { <-b.done }

type workerTransport struct{ client *http.Client }

func (t workerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.client.Jar != nil {
		for _, cookie := range t.client.Jar.Cookies(r.URL) {
			r.AddCookie(cookie)
		}
	}
	resp, err := t.client.Transport.RoundTrip(r)
	if err == nil && t.client.Jar != nil {
		t.client.Jar.SetCookies(r.URL, resp.Cookies())
		resp.Header.Del("Set-Cookie")
	}
	return resp, err
}
func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// HTTPServer retains streaming responses while bounding idle request headers.
func HTTPServer(handler http.Handler) *http.Server {
	return &http.Server{Handler: handler, ConnContext: nativePeerContext, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 64 << 10}
}

func (s *Server) UIFocused() bool {
	return s.Presence != nil && s.Presence.AnyFocused()
}
