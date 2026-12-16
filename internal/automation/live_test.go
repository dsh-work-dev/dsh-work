//go:build windows

package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	workerfixture "github.com/local/dsh-work/internal/automation/testdata/worker"
)

// This fixture drives real DSH Agents and tools over the production authenticated
// pipe. It has no browser, desktop input, native registration or model calls.
func TestLiveDSHAutomationHostRoute(t *testing.T)  { liveDSHAutomationHost(t, false) }
func TestLiveDSHBrowserAuthorization(t *testing.T) { liveDSHAutomationHost(t, true) }
func liveDSHAutomationHost(t *testing.T, product bool) {
	if os.Getenv("DSH_WORK_LIVE_TEST") != "1" {
		t.Skip("set DSH_WORK_LIVE_TEST=1 for installed DSH integration")
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s := New(managerForTest(t), prepareFunc(func(context.Context, Capability, func(Progress)) error { return nil }))
	defer s.Close()
	resource := &gatewayResource{element: BrowserElement{Tag: "input", Type: "text", Name: "Search"}}
	if product {
		s.EnableBrowserGateway(BrowserGatewayConfig{})
		var schemas []json.RawMessage
		for _, name := range []string{"browser_navigate", "browser_click", "browser_type"} {
			schema, _ := json.Marshal(map[string]any{"name": name, "description": "Pinned browser gate fixture", "inputSchema": map[string]any{"type": "object", "additionalProperties": true}})
			schemas = append(schemas, schema)
		}
		s.ConfigureBrowserBackend(func(context.Context, Request) (Resource, error) { return resource, nil }, schemas)
	}
	s.Worker("live-automation", true, true)
	if !product {
		if _, err := s.SetEnabled(ctx, Computer, true); err != nil {
			t.Fatal(err)
		}
	}
	bridge := NewBridge()
	bridge.Attach(s)
	s.OnChange(func(Snapshot) { bridge.Publish() })
	defer bridge.Stop()
	config, err := bridge.Begin("live-automation")
	if err != nil {
		t.Fatal(err)
	}
	config["validation"] = "true"
	if product {
		config["validation"] = "false"
	}
	worker := workerfixture.Start(t, ctx, home, "live-automation", config, map[string]string{"product": fmt.Sprint(product)}, !product, bridge.Start)
	call := worker.Call

	call("create", "a", "")
	var cua struct {
		Provider bool     `json:"provider"`
		Tools    []string `json:"tools"`
	}
	if raw := call("cua", "a", ""); json.Unmarshal([]byte(raw), &cua) != nil || cua.Provider != !product || (len(cua.Tools) > 0) != !product {
		t.Fatalf("official Computer Use enabled=%v: %s", !product, raw)
	}
	if product {
		liveProductBrowserScenario(t, ctx, s, call, resource)
		return
	}
	// Exercise the real Cordis bus and Worker transport with a synthetic
	// native operation. No target window, screen capture or input is needed.
	visuals := make(chan VisualEvent, 8)
	s.OnVisual(func(_ context.Context, event VisualEvent) { visuals <- event })
	call("create", "visual-owner", "")
	awaitState(t, s, func(v Snapshot) bool { return v.GatewayConnected })
	if got := call("visual", "visual-owner", ""); got != `{"preview":true,"animation":true}` {
		t.Fatal("presentation preferences unavailable", got)
	}
	var turn string
	for _, kind := range []string{"access", "point", "settled", "ended"} {
		select {
		case event := <-visuals:
			if turn == "" {
				turn = event.Turn
			}
			if turn == "" || event.Turn != turn || event.Session != "visual-owner" || event.Kind != kind {
				t.Fatalf("expected %s for %s, got %+v", kind, turn, event)
			}
			if kind == "point" && (event.WindowID != 123 || event.X != 21 || event.Y != 39 || !strings.Contains(string(event.Gesture), "click")) {
				t.Fatalf("unexpected gesture %+v", event)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("missing %s", kind)
		}
	}
	if err := bridge.CancelTurn(ctx, "visual-owner", turn); err == nil {
		t.Fatal("completed turn accepted cancellation")
	}
	s.OnVisual(nil)
	call("dispose", "visual-owner", "")
	call("create", "b", "")
	call("create", "fork", "&parent=a")
	if got := call("schemas", "a", ""); got != "[]" {
		t.Fatal("disabled capability registered tools", got)
	}
	var creates atomic.Int32
	s.SetValidationFactory(func(_ context.Context, r Request) (Resource, error) {
		creates.Add(1)
		return &routedResource{session: r.Session}, nil
	})
	enableAndInstallForTest(s, ctx, Browser, true)
	awaitState(t, s, func(v Snapshot) bool { return v.Browser.Dependency == "prepared" })
	until := time.Now().Add(8 * time.Second)
	for !strings.Contains(call("schemas", "a", ""), "my_automation_probe") {
		if time.Now().After(until) {
			t.Fatal("dynamic schema not registered", call("schemas", "a", ""))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := call("call", "a", ""); !strings.Contains(got, "host-routed:a") {
		t.Fatal("Go route failed", got)
	}
	if got := call("call", "fork", ""); !strings.Contains(got, "host-routed:fork") {
		t.Fatal("ordinary fork inherited its source's automation owner", got)
	}
	if got := call("call", "b", ""); !strings.Contains(got, "host-routed:b") {
		t.Fatal("b route failed", got)
	}
	if creates.Load() != 3 {
		t.Fatal("independent sessions did not get independent resources", creates.Load())
	}
	if got := call("bad", "a", ""); !strings.Contains(got, "AUTOMATION_INVALID_ARGUMENT") {
		t.Fatal("routing argument accepted", got)
	}
	call("dispose", "fork", "")
	if got := call("call", "a", ""); !strings.Contains(got, "host-routed:a") {
		t.Fatal("fork disposal released its source session", got)
	}
	call("stop", "a", "")
	if got := call("call", "a", ""); !strings.Contains(got, "AUTOMATION_REVOKED") {
		t.Fatal("stopped top session executed", got)
	}
	if got := call("call", "b", ""); !strings.Contains(got, "host-routed:b") {
		t.Fatal("stopping a affected b", got)
	}
	enableAndInstallForTest(s, ctx, Browser, false)
	until = time.Now().Add(5 * time.Second)
	for call("schemas", "a", "") != "[]" {
		if time.Now().After(until) {
			t.Fatal("tools not unregistered")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := call("old", "a", ""); strings.Contains(got, "host-routed") {
		t.Fatal("old schema executed", got)
	}
	enableAndInstallForTest(s, ctx, Browser, true)
	until = time.Now().Add(5 * time.Second)
	for !strings.Contains(call("schemas", "a", ""), "my_automation_probe") {
		if time.Now().After(until) {
			t.Fatal("reenable schema missing")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A prepared dependency without an execution backend still refuses at Go.
	s.SetValidationFactory(nil)
	if got := call("call", "b", ""); !strings.Contains(got, "AUTOMATION_BACKEND_UNAVAILABLE") {
		t.Fatal("missing backend executed", got)
	}
	// Broken host channel rejects even a still-known tool. It cannot recreate state.
	bridge.Stop()
	if got := call("call", "a", ""); strings.Contains(got, "host-routed") {
		t.Fatal("host disconnect executed", got)
	}
	// Reconnect the same validation Worker, then kill only its PID. The pipe EOF
	// must revoke Go resources without a UI event or a graceful plugin teardown.
	s.Worker("live-automation", true, true)
	s.SetValidationFactory(func(_ context.Context, r Request) (Resource, error) { return &routedResource{session: r.Session}, nil })
	worker.Reconnect()
	until = time.Now().Add(5 * time.Second)
	for !strings.Contains(call("schemas", "a", ""), "my_automation_probe") {
		if time.Now().After(until) {
			t.Fatal("reconnected schema missing")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := call("call", "a", ""); !strings.Contains(got, "host-routed:a") {
		t.Fatal("new connection did not start a valid lifecycle", got)
	}
	if err := worker.Kill(); err != nil {
		t.Fatal(err)
	}
	awaitState(t, s, func(v Snapshot) bool { return !v.GatewayConnected })
	t.Log("real DSH: dynamic assembled schemas, independent fork Go routing, argument rejection, disable/reenable, missing backend, host disconnect and Worker hard exit passed; model calls=0")
}

type routedResource struct{ session string }

func (r *routedResource) Execute(context.Context, string, map[string]any) (any, error) {
	return map[string]any{"content": []any{map[string]string{"type": "text", "text": "host-routed:" + r.session}}}, nil
}
func (r *routedResource) Close() error { return nil }

func liveProductBrowserScenario(t *testing.T, ctx context.Context, s *Service, call func(string, string, string) string, resource *gatewayResource) {
	t.Helper()
	connection := mustConnect(t, s, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	binding := mustBind(t, s, connection, "")
	if err := s.SelectBrowserBinding(ctx, binding); err != nil {
		t.Fatal(err)
	}
	if _, err := enableAndInstallForTest(s, ctx, Browser, true); err != nil {
		t.Fatal(err)
	}
	awaitState(t, s, func(v Snapshot) bool { return v.Browser.Dependency == "prepared" })
	until := time.Now().Add(5 * time.Second)
	for !strings.Contains(call("schemas", "a", ""), "my_browser_navigate") {
		if time.Now().After(until) {
			t.Fatal("browser schema missing", call("schemas", "a", ""))
		}
		time.Sleep(20 * time.Millisecond)
	}
	args := func(tool string, value map[string]any) string {
		data, _ := json.Marshal(value)
		return "&tool=" + tool + "&args=" + url.QueryEscape(string(data))
	}
	done := make(chan string, 1)
	go func() {
		done <- call("call", "a", args("my_browser_navigate", map[string]any{"url": "http://localhost/fixture"}))
	}()
	var snapshot Snapshot
	deadline := time.After(6 * time.Second)
waiting:
	for {
		snapshot = s.Snapshot()
		if len(snapshot.BrowserAccess.Requests) > 0 {
			break waiting
		}
		select {
		case result := <-done:
			t.Fatal("browser call returned before consent", result)
		case <-deadline:
			t.Fatal("no browser access request")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if resource.calls.Load() != 0 {
		t.Fatal("browser body ran before user consent")
	}
	if _, err := s.AnswerBrowserConsent(ctx, snapshot.BrowserAccess.Requests[0].ID, "allow"); err != nil {
		t.Fatal(err)
	}
	if got := <-done; !strings.Contains(got, "ok") || resource.calls.Load() != 1 {
		t.Fatal("authorized real DSH path failed", got)
	}
	resource.element = BrowserElement{Tag: "button", Name: "Buy now"}
	if got := call("call", "a", args("my_browser_click", map[string]any{"target": "#payment"})); !strings.Contains(got, "rejected") || resource.calls.Load() != 1 {
		t.Fatal("DSH confirmation did not return the expected rejection, or dispatched an action", got)
	}
	call("approval", "a", "&outcome=allowed-once")
	if got := call("call", "a", args("my_browser_click", map[string]any{"target": "#payment"})); !strings.Contains(got, "ok") || resource.calls.Load() != 2 {
		t.Fatal("DSH approval did not consume matching permit", got)
	}
	resource.element = BrowserElement{Tag: "input", Type: "password", Name: "Password"}
	if got := call("call", "a", args("my_browser_type", map[string]any{"target": "#password", "text": "fixture-only"})); !strings.Contains(got, "SECRET_INPUT_BLOCKED") || resource.calls.Load() != 2 {
		t.Fatal("secret input was not blocked", got)
	}
	snapshot = s.Snapshot()
	if len(snapshot.BrowserAccess.Sessions) != 1 {
		t.Fatal("active browser context missing")
	}
	use := snapshot.BrowserAccess.Sessions[0]
	if err := s.StopBrowserUse(use.Session, use.Lifetime); err != nil {
		t.Fatal(err)
	}
	if got := call("call", "a", args("my_browser_navigate", map[string]any{"url": "http://localhost/fixture"})); !strings.Contains(got, "BROWSER_STOPPED") || resource.calls.Load() != 2 {
		t.Fatal("stopped context revived", got)
	}
	t.Log("real DSH ToolExecution -> authenticated Go access consent -> DSH ask reject/allow -> one-use Go permit -> owned backend; password and stop refusal passed; model calls=0; browser backend=fake")
}
