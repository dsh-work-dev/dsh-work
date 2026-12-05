package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/dshmanager"
	"github.com/local/dsh-work/internal/lifecycle"
)

func TestRequestQuitDefersInteractiveExitAndPreservesDirectQuit(t *testing.T) {
	host := NewHost(Dependencies{}, Config{})
	quits := 0
	host.SetQuitHandler(func() { quits++ })
	s := NewHostService(host, nil)
	var proceed func()
	s.ConfirmQuit = func(next func()) { proceed = next }
	ctx := LocalClientContext(context.Background(), "workspace")
	s.RequestQuit(context.Background())
	if proceed != nil {
		t.Fatal("untrusted request reached confirmation")
	}
	s.RequestQuit(ctx)
	if quits != 0 || proceed == nil {
		t.Fatalf("quits=%d confirmation=%v", quits, proceed != nil)
	}
	proceed()
	if quits != 1 {
		t.Fatal("confirmed request did not quit")
	}
	proceed = nil
	s.Quit(ctx)
	if quits != 2 || proceed != nil {
		t.Fatal("direct Quit was changed to interactive confirmation")
	}
}

func TestManagerProcessLockRejectsASecondOwnerUntilTheFirstReleases(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "dsh-work", "settings.json")
	first, err := AcquireManagerProcessLock(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	second, err := AcquireManagerProcessLock(settingsPath)
	if err == nil {
		_ = second.Close()
		t.Fatal("second manager process lock unexpectedly succeeded")
	}
	var failure lifecycle.Failure
	if !errors.As(err, &failure) || failure.Code != lifecycle.ErrorManagerOperationBusy {
		t.Fatalf("second lock error = %v, want manager-operation-busy", err)
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	third, err := AcquireManagerProcessLock(settingsPath)
	if err != nil {
		t.Fatalf("lock after release error = %v", err)
	}
	if err := third.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestManagerOverviewEventsFollowTerminalPluginAndRestoreResults(t *testing.T) {
	f := newRunContextSwitchFixture(t)
	defer f.close()
	f.startReady(t)
	manager := &acceptingPluginManager{Manager: f.manager}
	f.host.deps.Manager = manager
	service := NewManagerService(f.manager, f.host)
	var events []ManagerOverviewEvent
	SetManagerOverviewEvent(service, func(event ManagerOverviewEvent) { events = append(events, event) })
	ctx := LocalClientContext(context.Background(), "workspace")
	request := dshmanager.PluginUpgradeRequest{Target: dshmanager.PluginTarget{Profile: f.target("alpha").Profile}, Package: "@scope/pkg"}
	if _, err := service.UpgradePlugin(context.Background(), request); err == nil || len(events) != 0 {
		t.Fatal("unauthorized attempt produced an operation event")
	}
	if _, err := service.UpgradePlugin(ctx, request); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != "plugin-update" || events[0].State != "completed" {
		t.Fatalf("plugin success event = %+v", events)
	}
	if _, err := service.UpgradePlugins(ctx, dshmanager.PluginUpgradeAllRequest{Target: request.Target, Packages: []string{" "}}); err == nil {
		t.Fatal("invalid upgrade batch unexpectedly succeeded")
	}
	if len(events) != 2 || events[1].Kind != "plugin-update" || events[1].State != "failed" {
		t.Fatalf("plugin failure event = %+v", events)
	}
	if _, err := service.RestorePoint(ctx, "missing-point"); err == nil {
		t.Fatal("missing restore point unexpectedly succeeded")
	}
	if len(events) != 3 || events[2].Kind != "restore" || events[2].State != "failed" {
		t.Fatalf("restore failure event = %+v", events)
	}
	ids := map[string]bool{}
	for _, event := range events {
		if event.ID == "" || ids[event.ID] {
			t.Fatalf("operation identity missing or reused: %+v", event)
		}
		ids[event.ID] = true
		if _, err := time.Parse(time.RFC3339Nano, event.At); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSwitchedWorkerOutlivesSwitchRequest(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		name := "candidate"
		if rollback {
			name = "rollback"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newRunContextSwitchFixture(t)
			defer fixture.close()
			fixture.startReady(t)
			if rollback {
				fixture.supervisor.startErrors["beta"] = lifecycle.Failure{Code: lifecycle.ErrorProcessStartFailed, Summary: "candidate rejected"}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_, err := fixture.host.SwitchRunContext(ctx, fixture.target("beta"))
			if (err != nil) != rollback {
				t.Fatalf("switch error = %v, rollback = %v", err, rollback)
			}
			cancel()
			run := fixture.host.activeRun()
			if run == nil {
				t.Fatal("successful Worker disappeared after switch returned")
			}
			if err := run.ctx.Err(); err != nil {
				t.Fatalf("ready Worker inherited completed switch cancellation: %v", err)
			}
			select {
			case <-run.done:
				t.Fatal("ready Worker stopped after switch returned")
			case <-time.After(20 * time.Millisecond):
			}
			if status := fixture.host.Status(); status.State != lifecycle.StateReady {
				t.Fatalf("post-switch state = %v", status.State)
			}
			fixture.host.Cancel()
			select {
			case <-run.done:
			case <-time.After(time.Second):
				t.Fatal("Host could not stop the switched Worker")
			}
		})
	}
}

func TestHostServiceGetCapabilitiesAuthorizesTrustedSurfaces(t *testing.T) {
	host := NewHost(Dependencies{}, Config{})
	service := NewHostService(host, nil)
	want := lifecycle.Capabilities{
		RuntimeInstall:  lifecycle.CapabilityStatus{Available: true},
		EmbeddedBrowser: lifecycle.CapabilityStatus{Available: false, Reason: "CEF_INSTALL_MISSING", Remediation: "Install the built-in browser."},
	}
	SetHostCapabilitiesProvider(service, func(context.Context) lifecycle.Capabilities { return want })

	for _, tc := range []struct {
		name    string
		ctx     context.Context
		allowed bool
	}{
		{"untrusted", context.Background(), false},
		{"other-surface", LocalClientContext(context.Background(), "untrusted"), false},
		{"workspace", LocalClientContext(context.Background(), "workspace"), true},
		{"workspace-2", LocalClientContext(context.Background(), "workspace-2"), true},
		{"startup", LocalClientContext(context.Background(), "startup"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := service.GetCapabilities(tc.ctx)
			if tc.allowed && got != want {
				t.Fatalf("GetCapabilities(%s) = %+v, want %+v", tc.name, got, want)
			}
			if !tc.allowed && got != (lifecycle.Capabilities{}) {
				t.Fatalf("GetCapabilities(%s) unexpectedly returned %+v", tc.name, got)
			}
		})
	}
}
