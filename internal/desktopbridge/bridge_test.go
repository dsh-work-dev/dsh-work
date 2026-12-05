package desktopbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type testConn struct {
	ctx     context.Context
	in, out chan []byte
}

func (c *testConn) Context() context.Context { return c.ctx }
func (c *testConn) Receive() ([]byte, error) {
	select {
	case v := <-c.in:
		return v, nil
	case <-c.ctx.Done():
		return nil, c.ctx.Err()
	}
}
func (c *testConn) Send(v []byte) error {
	select {
	case c.out <- v:
		return nil
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
}

// Exercises streaming before EOF, upload integrity, credit-based flow control,
// and cancellation against a real HTTP peer through the production bridge.
func TestFetchFlowControlAndCancel(t *testing.T) {
	closed := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			w.Write([]byte("first"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			closed <- struct{}{}
			return
		}
		_ = http.NewResponseController(w).EnableFullDuplex()
		w.Header().Set("Content-Type", "application/octet-stream")
		io.Copy(w, r.Body)
	}))
	defer server.Close()
	bridge := &Bridge{Client: server.Client(), Origin: server.URL}
	for _, path := range []string{"/echo", "/wait"} {
		t.Run(path, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c := &testConn{ctx: ctx, in: make(chan []byte, 1), out: make(chan []byte, 1)}
			meta, _ := json.Marshal(request{URL: path, Method: "POST", HasBody: path == "/echo"})
			c.in <- meta
			done := make(chan error, 1)
			go func() { done <- bridge.Serve(c) }()
			payload := bytes.Repeat([]byte{0, 255, 97, 128}, ChunkSize/4)
			if path == "/echo" {
				c.in <- append([]byte{1}, payload...)
			}
			// Full-duplex HTTP permits response headers before upload ack.
			headerSeen, uploadAcknowledged := false, path != "/echo"
			for !headerSeen || !uploadAcknowledged {
				select {
				case frame := <-c.out:
					switch frame[0] {
					case 0:
						if headerSeen {
							t.Fatal("duplicate headers")
						}
						headerSeen = true
					case 3:
						if uploadAcknowledged {
							t.Fatal("duplicate upload acknowledgement")
						}
						uploadAcknowledged = true
						c.in <- []byte{2}
					default:
						t.Fatal("unexpected frame before download credit")
					}
				case <-ctx.Done():
					t.Fatal("headers or upload stalled")
				}
			}
			select {
			case <-c.out:
				t.Fatal("sent data without reader credit")
			case <-time.After(30 * time.Millisecond):
			}
			var result []byte
			for {
				c.in <- []byte{4}
				select {
				case frame := <-c.out:
					if frame[0] == 2 {
						if !bytes.Equal(result, payload) {
							t.Fatalf("binary payload changed: got %d expected %d prefix=%v", len(result), len(payload), result[:min(len(result), 16)])
						}
						cancel()
						<-done
						return
					}
					if frame[0] != 1 {
						t.Fatal("invalid body frame")
					}
					result = append(result, frame[1:]...)
					if path == "/wait" {
						if string(result) != "first" {
							t.Fatal("first chunk missing")
						}
						cancel()
						<-done
						select {
						case <-closed:
							return
						case <-time.After(time.Second):
							t.Fatal("upstream not cancelled")
						}
					}
				case <-ctx.Done():
					t.Fatal("body stalled")
				}
			}
		})
	}
}

func TestWebSocketRejectsRoutesOutsideGatewayMux(t *testing.T) {
	meta, err := json.Marshal(map[string]any{"URL": "/__work/probe-ws", "Generation": "g1"})
	if err != nil {
		t.Fatal(err)
	}
	conn := &testConn{ctx: context.Background(), in: make(chan []byte, 1), out: make(chan []byte, 1)}
	conn.in <- meta
	bridge := &Bridge{Origin: "http://127.0.0.1:1", Generation: "g1"}
	if err := bridge.WebSocket(conn); err == nil || !strings.Contains(err.Error(), "unsupported Worker WebSocket route") {
		t.Fatalf("non-Gateway route was not rejected before dialing: %v", err)
	}
}

type externalOpenConn struct {
	ctx            context.Context
	metadata       []byte
	headerSent     chan struct{}
	mu             sync.Mutex
	metadataRead   bool
	creditRead     bool
	responseStatus int
}

func (c *externalOpenConn) Context() context.Context { return c.ctx }

func (c *externalOpenConn) Receive() ([]byte, error) {
	c.mu.Lock()
	if !c.metadataRead {
		c.metadataRead = true
		metadata := c.metadata
		c.mu.Unlock()
		return metadata, nil
	}
	if !c.creditRead {
		c.creditRead = true
		headerSent := c.headerSent
		c.mu.Unlock()
		select {
		case <-headerSent:
			return []byte{4}, nil
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		}
	}
	c.mu.Unlock()
	<-c.ctx.Done()
	return nil, c.ctx.Err()
}

func (c *externalOpenConn) Send(frame []byte) error {
	if len(frame) == 0 || frame[0] != 0 {
		return nil
	}
	var response struct {
		Status int `json:"status"`
	}
	if err := json.Unmarshal(frame[1:], &response); err != nil {
		return err
	}
	c.mu.Lock()
	c.responseStatus = response.Status
	c.mu.Unlock()
	select {
	case <-c.headerSent:
	default:
		close(c.headerSent)
	}
	return nil
}

func TestServeOpensSignInURLThroughNativeBrowserBridge(t *testing.T) {
	const target = "https://chat.deepseek.com/signin?state=one&client=desktop"
	metadata, err := json.Marshal(request{
		URL:        "/__work/external?url=" + url.QueryEscape(target),
		Generation: "generation-1",
		Method:     http.MethodPost,
	})
	if err != nil {
		t.Fatal(err)
	}
	conn := &externalOpenConn{ctx: context.Background(), metadata: metadata, headerSent: make(chan struct{})}
	opened := ""
	bridge := &Bridge{
		Generation: "generation-1",
		OpenExternal: func(value string) error {
			opened = value
			return nil
		},
	}
	if err := bridge.Serve(conn); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}
	conn.mu.Lock()
	status := conn.responseStatus
	conn.mu.Unlock()
	if opened != target || status != http.StatusNoContent {
		t.Fatalf("native browser bridge opened %q with response status %d", opened, status)
	}
}

func TestHostSurfaceSeparatesWorkerAndShellByAuthority(t *testing.T) {
	var reached string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = r.Host + r.URL.Path })
	s := &Surface{Host: "wails.localhost:48217", Window: func() application.Window { return nil }, Current: func() *Bridge { return nil }}
	handler := s.Middleware(next)
	cases := []struct {
		name, host, path, origin, referer string
		status                            int
		reaches                           bool
		framing                           bool
	}{
		{name: "shell page", host: "wails.localhost", path: "/", status: 200, reaches: true, framing: true},
		{name: "shell binding", host: "wails.localhost", path: "/wails/runtime", status: 200, reaches: true, framing: true},
		{name: "Worker calls shell binding", host: "wails.localhost", path: "/wails/runtime", origin: "http://wails.localhost:48217", status: 403},
		{name: "Worker navigates to shell", host: "wails.localhost", path: "/", referer: "http://wails.localhost:48217/?generation=g", status: 403},
		{name: "shell opens a Stream", host: "wails.localhost", path: "/wails/stream/poll", status: 403},
		{name: "Worker privileged runtime", host: "wails.localhost:48217", path: "/wails/runtime", status: 403},
		{name: "Worker runtime script", host: "wails.localhost:48217", path: "/wails/runtime.js", status: 200, reaches: true},
		{name: "Worker Stream", host: "wails.localhost:48217", path: "/wails/stream/poll", status: 200, reaches: true},
		{name: "Worker document without generation", host: "wails.localhost:48217", path: "/", status: 503},
	}
	for _, c := range cases {
		reached = ""
		r := httptest.NewRequest("POST", "http://"+c.host+c.path, nil)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.referer != "" {
			r.Header.Set("Referer", c.referer)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != c.status || (reached != "") != c.reaches {
			t.Fatalf("%s: status %d reached %q", c.name, w.Code, reached)
		}
		if got := w.Header().Get("Content-Security-Policy") == "frame-ancestors 'none'"; got != c.framing {
			t.Fatalf("%s: framing policy %v", c.name, got)
		}
	}
}

func TestWorkerMiddlewareUsesFiniteHTTPForOrdinaryRequests(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/echo" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		_, _ = io.Copy(w, r.Body)
	}))
	defer upstream.Close()
	bridge := &Bridge{Client: upstream.Client(), Origin: upstream.URL, Generation: "g1"}
	s := &Surface{Host: "wails.localhost:48217", Current: func() *Bridge { return bridge }}
	request := httptest.NewRequest(http.MethodPost, "/api/echo", strings.NewReader("finite body"))
	request.Host = "wails.localhost:48217"
	response := httptest.NewRecorder()
	s.Middleware(http.NotFoundHandler()).ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.String() != "finite body" {
		t.Fatalf("finite HTTP proxy: status=%d body=%q", response.Code, response.Body.String())
	}
}

func TestWorkspacePickerOnlyReturnsNativeSelection(t *testing.T) {
	calls := 0
	choice := ""
	bridge := &Bridge{PickWorkspaceDirectory: func(context.Context) (string, error) {
		calls++
		return choice, nil
	}}
	route := &url.URL{Path: "/__work/workspace-directory", RawQuery: "path=%2Fother"}
	ctx := context.Background()
	response := bridge.workspaceDirectory(ctx, route, request{Method: http.MethodPost})
	if response.StatusCode != http.StatusBadRequest || calls != 0 {
		t.Fatal("a Worker must not supply a directory or an initial location")
	}
	route.RawQuery = ""
	for _, sample := range []struct{ selected, json string }{
		{"", "null"},
		{"/Users/test/workspace", `"/Users/test/workspace"`},
	} {
		choice = sample.selected
		response = bridge.workspaceDirectory(ctx, route, request{Method: http.MethodPost})
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK || err != nil || string(body) != sample.json {
			t.Fatalf("picker response = %d %q (%v)", response.StatusCode, body, err)
		}
	}
}

func TestWorkspacePickerHookIsServedOnlyWhenAvailable(t *testing.T) {
	bridge := &Bridge{}
	for _, available := range []bool{false, true} {
		if available {
			bridge.PickWorkspaceDirectory = func(context.Context) (string, error) { return "", nil }
		}
		response := httptest.NewRecorder()
		bridge.Assets(response, httptest.NewRequest(http.MethodGet, "/__work/origin.js", nil))
		if strings.Contains(response.Body.String(), "__DSH_DIRECTORY_PICKER__") != available {
			t.Fatalf("picker hook availability = %t", available)
		}
	}
}
