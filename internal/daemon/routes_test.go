package daemon

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/local/dsh-work/internal/accountcallback"
	"github.com/local/dsh-work/internal/lifecycle"
	"github.com/local/dsh-work/internal/workerchannel"
	"github.com/local/dsh-work/internal/workeripc"
)

func TestDaemonCallbackOriginSurvivesUIClientRestart(t *testing.T) {
	forwardedGeneration := make(chan string, 1)
	callback, err := accountcallback.NewAccountCallbackServer(func(w http.ResponseWriter, _ *http.Request, generation string) {
		forwardedGeneration <- generation
		w.WriteHeader(http.StatusNoContent)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer callback.Close()

	server := &Server{AccountCallback: callback}
	const input = `{"type":"client-request","rpcId":"r1","method":"account/startSignIn","payload":{"args":{"locale":"zh-CN","callbackOrigin":"http://wails.localhost","loginSource":"desktop"}}}`
	for _, generation := range []string{"worker-before-ui-restart", "worker-after-ui-restart"} {
		request := httptest.NewRequest(http.MethodPost, "/api/account/startSignIn", strings.NewReader(input))
		if err := server.prepareAccountSignInRequest(request, "/api/account/startSignIn", generation); err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		var envelope struct {
			Payload struct {
				Args struct {
					CallbackOrigin string `json:"callbackOrigin"`
				} `json:"args"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Payload.Args.CallbackOrigin != callback.Origin() {
			t.Fatalf("request for %q used callback %q, want daemon callback %q", generation, envelope.Payload.Args.CallbackOrigin, callback.Origin())
		}
	}

	response, err := http.Get(callback.Origin() + "/oauth/callback?code=code&state=state")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("callback status = %d, want success page", response.StatusCode)
	}
	select {
	case generation := <-forwardedGeneration:
		if generation != "worker-after-ui-restart" {
			t.Fatalf("callback forwarded to %q, want current worker", generation)
		}
	default:
		t.Fatal("callback did not reach the current DSH worker")
	}
}

func TestDaemonRejectsSignInWhenCallbackListenerIsUnavailable(t *testing.T) {
	server := &Server{}
	request := httptest.NewRequest(http.MethodPost, "/api/account/startSignIn", strings.NewReader(`{}`))
	if err := server.prepareAccountSignInRequest(request, "/api/account/startSignIn", "generation"); err != errAccountCallbackUnavailable {
		t.Fatalf("prepareAccountSignInRequest error = %v, want callback unavailable", err)
	}
}

func TestAccountCallbackWorkerRequestPreservesOAuthQuery(t *testing.T) {
	original := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:45678/oauth/callback?code=code&state=state", nil)
	forwarded := accountCallbackWorkerRequest(original, "current-generation")
	if forwarded.URL.Path != "/worker" || forwarded.URL.RawQuery != original.URL.RawQuery {
		t.Fatalf("forwarded callback URL = %q, want daemon worker path with original query", forwarded.URL)
	}
	if forwarded.Header.Get("X-DSH-Path") != "/oauth/callback" || forwarded.Header.Get("X-DSH-Generation") != "current-generation" {
		t.Fatalf("forwarded callback headers = %v", forwarded.Header)
	}
	if forwarded.Header.Get("Origin") != "" {
		t.Fatalf("browser origin escaped the callback listener: %q", forwarded.Header.Get("Origin"))
	}
}

// statusOnlyResponse mirrors the callback listener's writer: it records the
// status and cannot be upgraded to a full-duplex HTTP/1 response.
type statusOnlyResponse struct {
	header http.Header
	status int
}

func (r *statusOnlyResponse) Header() http.Header         { return r.header }
func (r *statusOnlyResponse) WriteHeader(status int)      { r.status = status }
func (r *statusOnlyResponse) Write(b []byte) (int, error) { return len(b), nil }

func TestAccountCallbackReachesWorkerRoutingWithoutFullDuplexWriter(t *testing.T) {
	server := &Server{Channel: &workerchannel.Adapter{}}
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:45678/oauth/callback?code=code&state=state", nil)
	response := &statusOnlyResponse{header: make(http.Header)}
	server.ServeAccountCallback(response, request, "stale-generation")
	if response.status != http.StatusGone {
		t.Fatalf("callback status = %d, want Worker routing to report the stale generation (410)", response.status)
	}
}

type pluginRestartSession struct {
	generation string
	client     *http.Client
}

type pluginRestartTestTransport struct {
	endpoint *url.URL
}

func (t pluginRestartTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	forwarded := request.Clone(request.Context())
	endpoint := *request.URL
	endpoint.Scheme = t.endpoint.Scheme
	endpoint.Host = t.endpoint.Host
	forwarded.URL = &endpoint
	return http.DefaultTransport.RoundTrip(forwarded)
}

func pluginRestartTestClient(t *testing.T, worker *httptest.Server) *http.Client {
	t.Helper()
	endpoint, err := url.Parse(worker.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: pluginRestartTestTransport{endpoint: endpoint}}
}

func (s pluginRestartSession) URL() string          { return "" }
func (s pluginRestartSession) Generation() string   { return s.generation }
func (s pluginRestartSession) Patch() string        { return "" }
func (s pluginRestartSession) Client() *http.Client { return s.client }
func (s pluginRestartSession) Activate(string)      {}
func (s pluginRestartSession) Close() error         { return nil }

func TestPluginRestartUsesHostLifecycleForCurrentWorker(t *testing.T) {
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dsh-market/status" || r.Method != http.MethodGet || r.Header.Get("Origin") != workeripc.Origin {
			t.Fatalf("status request = %s %s origin=%q", r.Method, r.URL.Path, r.Header.Get("Origin"))
		}
		_, _ = w.Write([]byte(`{"active":false,"busy":false,"boot":"boot-1","restart":true,"debugger":null}`))
	}))
	defer worker.Close()

	called := ""
	restart := func(_ context.Context, generation string) (lifecycle.Status, error) {
		called = generation
		return lifecycle.Status{State: lifecycle.StateStarting, GenerationID: "next-generation"}, nil
	}
	request := httptest.NewRequest(http.MethodPost, "/worker", strings.NewReader(`{}`))
	request.Header.Set("Origin", Origin)
	response := httptest.NewRecorder()
	servePluginRestart(response, request, pluginRestartSession{"current-generation", pluginRestartTestClient(t, worker)}, "/dsh-market/restart", restart)

	if response.Code != http.StatusAccepted || called != "current-generation" || !strings.Contains(response.Body.String(), `"boot":"boot-1"`) {
		t.Fatalf("restart response = %d %q, called with %q", response.Code, response.Body.String(), called)
	}
}

func TestPluginRestartV1PreservesTheMarketEnvelope(t *testing.T) {
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"active":false,"busy":false,"boot":"boot-2","restart":true,"debugger":null}`))
	}))
	defer worker.Close()
	request := httptest.NewRequest(http.MethodPost, "/worker", strings.NewReader(`{}`))
	request.Header.Set("Origin", Origin)
	response := httptest.NewRecorder()
	servePluginRestart(response, request, pluginRestartSession{"generation", pluginRestartTestClient(t, worker)}, "/dsh-market/api/v1/restart", func(context.Context, string) (lifecycle.Status, error) {
		return lifecycle.Status{State: lifecycle.StateStarting, GenerationID: "next"}, nil
	})
	var result struct {
		Schema string `json:"schema"`
		Result struct {
			OK   bool   `json:"ok"`
			Boot string `json:"boot"`
		} `json:"result"`
	}
	if response.Code != http.StatusAccepted || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Schema != "dsh-market/update-api/v1" || !result.Result.OK || result.Result.Boot != "boot-2" {
		t.Fatalf("versioned restart response = %d %q", response.Code, response.Body.String())
	}
}

func TestPluginRestartRejectsForeignOriginAndBusyOperations(t *testing.T) {
	checks := []struct {
		name, origin, status string
		want                 int
	}{
		{name: "foreign origin", origin: "https://evil.example", status: `{"active":false,"busy":false,"boot":"boot","restart":true,"debugger":null}`, want: http.StatusForbidden},
		{name: "operation active", origin: Origin, status: `{"active":true,"busy":false,"boot":"boot","restart":true,"debugger":null}`, want: http.StatusConflict},
		{name: "install busy", origin: Origin, status: `{"active":false,"busy":true,"boot":"boot","restart":true,"debugger":null}`, want: http.StatusConflict},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(check.status)) }))
			defer worker.Close()
			called := false
			request := httptest.NewRequest(http.MethodPost, "/worker", strings.NewReader(`{}`))
			request.Header.Set("Origin", check.origin)
			response := httptest.NewRecorder()
			servePluginRestart(response, request, pluginRestartSession{"generation", pluginRestartTestClient(t, worker)}, "/dsh-market/restart", func(context.Context, string) (lifecycle.Status, error) {
				called = true
				return lifecycle.Status{}, nil
			})
			if response.Code != check.want || called {
				t.Fatalf("restart response = %d %q, restart called=%v", response.Code, response.Body.String(), called)
			}
		})
	}
}
