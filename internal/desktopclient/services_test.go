package desktopclient

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/dshinteraction"
	"github.com/local/dsh-work/internal/embeddedbrowser"
	"github.com/local/dsh-work/internal/lifecycle"
	"github.com/local/dsh-work/internal/pet"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type namedWindow struct {
	application.Window
	name string
}

func (w namedWindow) Name() string { return w.name }

func TestShellServiceOpensOnlyMenuSectionsFromTrustedWindows(t *testing.T) {
	opened := make(chan string, 4)
	s := &ShellService{Open: func(section string) { opened <- section }}
	trusted := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace"}))
	if err := s.OpenSettings(context.Background(), "about"); err == nil {
		t.Fatal("opened Settings without a trusted window")
	}
	if err := s.OpenSettings(context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "worker"})), "about"); err == nil {
		t.Fatal("opened Settings from the Worker window")
	}
	if err := s.OpenSettings(trusted, "unknown"); err == nil {
		t.Fatal("opened a section outside the menu")
	}
	for _, section := range []string{"overview", "settings", "notifications", "themes", "browser", "computer", "pets", "splash", "runtimes", "profiles", "plugins", "permissions", "privacy", "data-directories", "diagnostics", "about"} {
		if err := s.OpenSettings(trusted, section); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-opened:
			if got != section {
				t.Fatalf("opened %q, want %q", got, section)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s was not opened", section)
		}
	}
	select {
	case got := <-opened:
		t.Fatalf("rejected request still opened %q", got)
	default:
	}
}

func TestShellServicePetStateFromTrustedWindows(t *testing.T) {
	var requested []*bool
	s := &ShellService{Pet: func(_ context.Context, visible *bool) (app.PetPanel, error) {
		requested = append(requested, visible)
		shown := visible != nil && *visible
		state := pet.VisibilityHidden
		if shown {
			state = pet.VisibilityVisible
		}
		return app.PetPanel{Runtime: pet.RuntimeState{SelectionStatus: pet.SelectionReady, EffectiveVisibility: state}}, nil
	}}
	if _, err := s.GetPet(context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "worker"}))); err == nil {
		t.Fatal("read pet state from the Worker window")
	}
	trusted := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace"}))
	got, err := s.GetPet(trusted)
	if err != nil || got != (ShellPet{Ready: true, Visible: false}) {
		t.Fatalf("GetPet = %+v, %v", got, err)
	}
	got, err = s.SetPetVisible(trusted, true)
	if err != nil || got != (ShellPet{Ready: true, Visible: true}) {
		t.Fatalf("SetPetVisible = %+v, %v", got, err)
	}
	if len(requested) != 2 || requested[0] != nil || requested[1] == nil || !*requested[1] {
		t.Fatalf("requests = %v", requested)
	}
}

func TestShellServiceSavesZoomFromTrustedWindows(t *testing.T) {
	var saved []float64
	s := &ShellService{SaveZoomLevel: func(_ context.Context, zoom float64) error { saved = append(saved, zoom); return nil }}
	if err := s.SaveZoom(context.Background(), 1.1); err == nil {
		t.Fatal("saved zoom without a trusted window")
	}
	trusted := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace"}))
	if err := s.SaveZoom(trusted, 1.1); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0] != 1.1 {
		t.Fatalf("saved = %v", saved)
	}
}

func TestShellServiceReportsAndResetsInteractionsFromTrustedWindows(t *testing.T) {
	var reported dshinteraction.Report
	var reportSurface, resetSurface, resetInstance string
	reportCalls, resetCalls := 0, 0
	s := &ShellService{
		ReportPendingInteraction: func(_ context.Context, surface string, report dshinteraction.Report) error {
			reportCalls++
			reportSurface, reported = surface, report
			return nil
		},
		ResetPageInteractions: func(_ context.Context, surface, instance string) error {
			resetCalls++
			resetSurface, resetInstance = surface, instance
			return nil
		},
	}
	interaction := dshinteraction.Report{Instance: "page-1", SessionID: "session-1", Kind: "approval", Key: "approval:1", ToolName: "shell.exec", Current: "session-2", Visible: true}
	workspace := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace-2"}))
	worker := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "worker"}))
	if err := s.ReportInteraction(worker, interaction); err == nil {
		t.Fatal("accepted an interaction report from the Worker window")
	}
	if err := s.ResetInteractions(worker, "page-1"); err == nil {
		t.Fatal("accepted an interaction reset from the Worker window")
	}
	if reportCalls != 0 || resetCalls != 0 {
		t.Fatalf("untrusted callbacks were called: reports=%d resets=%d", reportCalls, resetCalls)
	}
	if err := s.ReportInteraction(workspace, interaction); err != nil {
		t.Fatal(err)
	}
	if reportCalls != 1 || reportSurface != "workspace-2" || reported != interaction {
		t.Fatalf("interaction report = %q %+v, calls=%d", reportSurface, reported, reportCalls)
	}
	if err := s.ResetInteractions(workspace, "page-1"); err != nil {
		t.Fatal(err)
	}
	if resetCalls != 1 || resetSurface != "workspace-2" || resetInstance != "page-1" {
		t.Fatalf("interaction reset = %q %q, calls=%d", resetSurface, resetInstance, resetCalls)
	}
}

func TestBuiltinComponentHandshakeStatesAreSharedAndReadOnly(t *testing.T) {
	s := &ShellService{}
	workspace := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace"}))
	worker := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "worker"}))
	ids := []string{"shell", "account", "pet"}

	initial, err := s.GetBuiltinComponents(workspace)
	if err != nil || len(initial) != len(ids) {
		t.Fatalf("initial = %+v, %v", initial, err)
	}
	for i, item := range initial {
		if item.ID != ids[i] || item.State != "inactive" {
			t.Fatalf("initial[%d] = %+v", i, item)
		}
	}
	if err := s.BeginBuiltinComponents(worker); err == nil {
		t.Fatal("began a component load from the Worker window")
	}
	if err := s.ReportBuiltinComponent(worker, "shell"); err == nil {
		t.Fatal("accepted a handshake from the Worker window")
	}
	if err := s.BeginBuiltinComponents(workspace); err != nil {
		t.Fatal(err)
	}

	loading, err := s.GetBuiltinComponents(workspace)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range loading {
		if item.State != "loading" {
			t.Fatalf("loading state = %+v", loading)
		}
	}
	if err := s.ReportBuiltinComponent(workspace, "unknown"); err == nil {
		t.Fatal("accepted an unknown component")
	}
	if err := s.ReportBuiltinComponent(workspace, "account"); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.GetBuiltinComponents(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if loaded[0].State != "loading" || loaded[1].State != "loaded" || loaded[2].State != "loading" {
		t.Fatalf("after handshake = %+v", loaded)
	}

	loaded[1].State = "inactive"
	again, err := s.GetBuiltinComponents(workspace)
	if err != nil || again[1].State != "loaded" {
		t.Fatalf("caller mutated shared state: %+v, %v", again, err)
	}
	if err := s.ResetBuiltinComponents(workspace); err != nil {
		t.Fatal(err)
	}
	reset, err := s.GetBuiltinComponents(workspace)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range reset {
		if item.State != "inactive" {
			t.Fatalf("reset state = %+v", reset)
		}
	}
}

func TestBuiltinComponentHandshakeStatesAreIsolatedByWorkspace(t *testing.T) {
	s := &ShellService{}
	workspace := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace"}))
	second := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace-2"}))
	if err := s.BeginBuiltinComponents(workspace); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginBuiltinComponents(second); err != nil {
		t.Fatal(err)
	}
	if err := s.ReportBuiltinComponent(second, "pet"); err != nil {
		t.Fatal(err)
	}
	firstState, _ := s.GetBuiltinComponents(workspace)
	secondState, _ := s.GetBuiltinComponents(second)
	if firstState[2].State != "loading" || secondState[2].State != "loaded" {
		t.Fatalf("pet state crossed windows: workspace=%+v workspace-2=%+v", firstState, secondState)
	}
	if err := s.ResetBuiltinComponents(second); err != nil {
		t.Fatal(err)
	}
	reset, _ := s.GetBuiltinComponents(second)
	firstState, _ = s.GetBuiltinComponents(workspace)
	if reset[2].State != "inactive" || firstState[2].State != "loading" {
		t.Fatalf("reset crossed windows: workspace=%+v workspace-2=%+v", firstState, reset)
	}
}

func TestBuiltinComponentsThatNeverReportAreMarkedFailed(t *testing.T) {
	published := make(chan []BuiltinComponentStatus, 8)
	s := &ShellService{BuiltinComponentTimeout: 20 * time.Millisecond, OnBuiltinComponentsChanged: func(_ string, statuses []BuiltinComponentStatus) { published <- statuses }}
	workspace := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace"}))
	if err := s.BeginBuiltinComponents(workspace); err != nil {
		t.Fatal(err)
	}
	if err := s.ReportBuiltinComponent(workspace, "shell"); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case statuses := <-published:
			if statuses[1].State != "failed" {
				continue
			}
			if statuses[0].State != "loaded" || statuses[2].State != "failed" {
				t.Fatalf("after timeout = %+v", statuses)
			}
			// A new frame starts over; the earlier deadline no longer applies.
			if err := s.BeginBuiltinComponents(workspace); err != nil {
				t.Fatal(err)
			}
			restarted, _ := s.GetBuiltinComponents(workspace)
			if restarted[1].State != "loading" {
				t.Fatalf("new load = %+v", restarted)
			}
			return
		case <-deadline:
			t.Fatal("components that never reported stayed loading")
		}
	}
}

func TestUnreportedBuiltinComponentsLogLoadFailure(t *testing.T) {
	captured := captureDefaultLogs(t)
	s := &ShellService{BuiltinComponentTimeout: 10 * time.Millisecond}
	workspace := context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace"}))
	if err := s.BeginBuiltinComponents(workspace); err != nil {
		t.Fatal(err)
	}
	if err := s.ReportBuiltinComponent(workspace, "shell"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)

	found := make(map[string]bool)
	for _, record := range captured.snapshot() {
		if record.Message != "host plugin did not load" {
			continue
		}
		attrs := recordAttributes(record)
		plugin := attrs["plugin"].String()
		if attrs["code"].String() != string(lifecycle.ErrorHostPluginLoadFailed) {
			t.Errorf("%s code = %q", plugin, attrs["code"].String())
		}
		found[plugin] = true
	}
	for _, plugin := range []string{"@dsh-work/account", "@dsh-work/pet"} {
		if !found[plugin] {
			t.Errorf("missing load failure record for %s", plugin)
		}
	}
}

type capturedRecords struct {
	mu      sync.Mutex
	records []slog.Record
}

type captureHandler struct {
	captured *capturedRecords
	attrs    []slog.Attr
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, record slog.Record) error {
	record.AddAttrs(h.attrs...)
	h.captured.mu.Lock()
	h.captured.records = append(h.captured.records, record.Clone())
	h.captured.mu.Unlock()
	return nil
}

func (h *captureHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &captureHandler{captured: h.captured, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...)}
}

func (h *captureHandler) WithGroup(string) slog.Handler { return h }

func captureDefaultLogs(t *testing.T) *capturedRecords {
	t.Helper()
	previous := slog.Default()
	captured := &capturedRecords{}
	slog.SetDefault(slog.New(&captureHandler{captured: captured}))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return captured
}

func (c *capturedRecords) snapshot() []slog.Record {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]slog.Record(nil), c.records...)
}

func recordAttributes(record slog.Record) map[string]slog.Value {
	attrs := make(map[string]slog.Value, record.NumAttrs())
	record.Attrs(func(attr slog.Attr) bool {
		attrs[attr.Key] = attr.Value
		return true
	})
	return attrs
}

func workspaceLogContext() context.Context {
	return context.WithValue(context.Background(), application.WindowKey, application.Window(namedWindow{name: "workspace"}))
}

func TestLogServiceRequiresWorkspaceWindow(t *testing.T) {
	captured := captureDefaultLogs(t)
	if err := (LogService{}).Write(context.Background(), []LogEntry{{Level: "error", Message: "should not be logged"}}); err == nil {
		t.Fatal("Write() succeeded without a trusted workspace window")
	}
	if records := captured.snapshot(); len(records) != 0 {
		t.Fatalf("records = %v, want none", records)
	}
}

func TestLogServiceMapsLevelsModulesAndCodes(t *testing.T) {
	captured := captureDefaultLogs(t)
	entries := []LogEntry{
		{Level: "debug", Module: "frontend", Message: "debug event"},
		{Level: "info", Module: "shell", Message: "info event"},
		{Level: "warn", Module: "settings", Message: "warn event"},
		{Level: "error", Module: "plugin", Message: "error event", Code: string(lifecycle.ErrorUIScriptError)},
		{Level: "unknown", Module: "other", Message: "unknown event", Code: "PLUGIN_INCOMPATIBLE"},
		{Level: "info", Module: "frontend", Message: "  "},
	}
	if err := (LogService{}).Write(workspaceLogContext(), entries); err != nil {
		t.Fatal(err)
	}

	records := captured.snapshot()
	wantLevels := []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError, slog.LevelInfo, slog.LevelInfo}
	wantModules := []string{"frontend", "shell", "settings", "plugin", "frontend", "frontend"}
	wantMessages := []string{"debug event", "info event", "warn event", "error event", "unknown event", "frontend event"}
	if len(records) != len(wantLevels) {
		t.Fatalf("record count = %d, want %d", len(records), len(wantLevels))
	}
	for i, record := range records {
		attrs := recordAttributes(record)
		if record.Level != wantLevels[i] || record.Message != wantMessages[i] || attrs["mod"].String() != wantModules[i] {
			t.Errorf("record[%d] = level %s, message %q, mod %q", i, record.Level, record.Message, attrs["mod"].String())
		}
		if i == 3 && attrs["code"].String() != string(lifecycle.ErrorUIScriptError) {
			t.Errorf("accepted code = %q", attrs["code"].String())
		}
		if i == 4 {
			if _, ok := attrs["code"]; ok {
				t.Errorf("unknown code was retained: %q", attrs["code"].String())
			}
		}
	}
}

func TestLogServiceBoundsEntriesAndText(t *testing.T) {
	captured := captureDefaultLogs(t)
	entries := make([]LogEntry, 60)
	for i := range entries {
		entries[i] = LogEntry{Level: "info", Module: "frontend", Message: "frontend event"}
	}
	if err := (LogService{}).Write(workspaceLogContext(), entries); err != nil {
		t.Fatal(err)
	}
	records := captured.snapshot()
	if len(records) != maxFrontendLogEntries+1 {
		t.Fatalf("record count = %d, want %d", len(records), maxFrontendLogEntries+1)
	}
	dropped := records[len(records)-1]
	if dropped.Message != "frontend log entries dropped" || recordAttributes(dropped)["count"].Int64() != 10 {
		t.Fatalf("dropped record = %s %#v", dropped.Message, recordAttributes(dropped))
	}

	message := strings.Repeat("你", 200)
	if err := (LogService{}).Write(workspaceLogContext(), []LogEntry{{Level: "info", Module: "frontend", Message: message}}); err != nil {
		t.Fatal(err)
	}
	records = captured.snapshot()
	got := records[len(records)-1].Message
	if !utf8.ValidString(got) || len(got) > maxFrontendLogMessage {
		t.Fatalf("bounded message has %d bytes and valid UTF-8 = %v", len(got), utf8.ValidString(got))
	}
}

type overlayTestWindow struct{ application.Window }

func (overlayTestWindow) Name() string { return "workspace" }

func TestOccludedDocumentRejectsBrowserOverlayCommands(t *testing.T) {
	ctx := context.WithValue(context.Background(), application.WindowKey, overlayTestWindow{})
	service := &EmbeddedBrowserService{Enabled: true}
	gate := service.gate("workspace")
	gate.document = "active-document"
	gate.blocked = true
	const slot = "session/tab"
	dialog := embeddedbrowser.WebDialog{View: "owned-view"}
	for _, ready := range []bool{false, true} {
		if err := service.PresentDialog(ctx, gate.document, slot, dialog, ready); err == nil || err.Error() != "CEF_DIALOG_AUTHORIZATION_CHANGED" {
			t.Fatalf("occluded dialog presentation ready=%v returned %v", ready, err)
		}
	}
	if err := service.AnswerDialog(ctx, gate.document, slot, dialog, true, "fixture"); err == nil || err.Error() != "CEF_DIALOG_AUTHORIZATION_CHANGED" {
		t.Fatalf("occluded dialog answer returned %v", err)
	}
	for _, action := range []string{"suspend", "ready", "allow", "deny"} {
		if url, err := service.Popup(ctx, gate.document, slot, embeddedbrowser.WebPopup{View: "owned-view"}, action); url != "" || err == nil || err.Error() != "CEF_POPUP_AUTHORIZATION_CHANGED" {
			t.Fatalf("occluded popup %s returned %q, %v", action, url, err)
		}
	}
}
