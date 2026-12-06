package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/acquisition"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/browserhost"
	"github.com/local/dsh-work/internal/diagnostics"
	"github.com/local/dsh-work/internal/dshmanager"
	"github.com/local/dsh-work/internal/lifecycle"
	"github.com/local/dsh-work/internal/settings"
	"github.com/wailsapp/wails/v3/pkg/application"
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

func TestProfileImportUsesCurrentDirectoryAndExportUsesNativeSelection(t *testing.T) {
	f := newRunContextSwitchFixture(t)
	defer f.close()
	f.startReady(t)
	snapshot, err := f.manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	current := snapshot.Current.Profile
	var home string
	for _, directory := range snapshot.DataDirectories {
		if directory.ID == current.DataDirectoryID {
			home = directory.Path
		}
	}
	if err := os.WriteFile(filepath.Join(home, "profiles", current.Name, "package.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	service := NewManagerService(f.manager)
	ctx := context.WithValue(context.Background(), application.WindowKey, startupTestWindow{name: "workspace"})
	archive := filepath.Join(t.TempDir(), "export.zip")
	SetProfileExportAction(service, func(string) (string, error) { return archive, nil })
	if file, err := service.ExportProfile(ctx, current); err != nil || file != "export.zip" {
		t.Fatalf("export = %q, %v", file, err)
	}
	SetBackupFileActions(service, func() (string, error) { return archive, nil }, nil)
	result, err := service.ImportProfileBackup(ctx)
	if err != nil || result == nil || result.Profile.DataDirectoryID != current.DataDirectoryID || result.Profile == current {
		t.Fatalf("import = %#v, %v", result, err)
	}
	SetProfileExportAction(service, func(string) (string, error) { return "", nil })
	if file, err := service.ExportProfile(ctx, current); err != nil || file != "" {
		t.Fatalf("cancelled picker = %q, %v", file, err)
	}
}

type startupTestWindow struct {
	application.Window
	name string
}

func (w startupTestWindow) Name() string { return w.name }

func TestRuntimeSurfaceRequiresPermanentWindowRole(t *testing.T) {
	service := NewManagerServiceWithRuntimeProgress(nil, nil, nil)
	ctx := context.WithValue(context.Background(), application.WindowKey, startupTestWindow{name: "workspace"})
	if !service.runtimeSurfaceAuthorized(ctx) {
		t.Fatal("local startup shell rejected")
	}
	ctx = context.WithValue(context.Background(), application.WindowKey, startupTestWindow{name: "worker"})
	if service.runtimeSurfaceAuthorized(ctx) {
		t.Fatal("Worker window received runtime management access")
	}
	if service.runtimeSurfaceAuthorized(context.Background()) {
		t.Fatal("missing window accepted")
	}
}

func TestManagerServiceRequiresTheWorkbench(t *testing.T) {
	root := t.TempDir()
	manager, err := dshmanager.New(dshmanager.Config{
		StatePath: filepath.Join(root, "manager.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewManagerService(manager).GetSnapshot(context.Background())
	assertServiceFailureCode(t, err, lifecycle.ErrorTrustedSurfaceRequired)
}

func TestHostServiceRefusesControlsFromAnUntrustedSurface(t *testing.T) {
	status := NewHostService(nil, nil).GetStatus(context.Background())
	if status.Error == nil || status.Error.Code != lifecycle.ErrorTrustedSurfaceRequired {
		t.Fatalf("untrusted Host status = %+v", status)
	}
}

func TestManagerServicePublishesOneTerminalPreparation(t *testing.T) {
	var preparations []acquisition.OperationStatus
	service := &ManagerService{publishAcquisition: func(preparation acquisition.OperationStatus) {
		preparations = append(preparations, preparation)
	}}
	operationID := "test-operation"
	artifact := acquisition.ArtifactIdentity{Kind: acquisition.ArtifactNode, Name: "node", Version: "v24.20.0"}
	var last lifecycle.RuntimePreparation
	service.publishObservedPreparation(operationID, artifact, &last, lifecycle.RuntimePreparation{State: lifecycle.RuntimePreparationInstalled, Source: lifecycle.RuntimePreparationSourceOfficial})
	if len(preparations) != 0 {
		t.Fatalf("adapter terminal preparation leaked before Manager completion: %#v", preparations)
	}
	service.publishTerminalPreparation(operationID, artifact, "v24.20.0", last, lifecycle.Failure{Code: lifecycle.ErrorCancelled, Summary: "cancelled"})
	if len(preparations) != 1 || preparations[0].State != acquisition.OperationCanceled || preparations[0].CanCancel || preparations[0].OperationID != operationID || preparations[0].Artifact.Kind != acquisition.ArtifactNode || preparations[0].Result == nil {
		t.Fatalf("terminal preparations = %#v", preparations)
	}
}

func TestManagerServiceKeepsNestedNodeFailureOnNodeArtifact(t *testing.T) {
	var status acquisition.OperationStatus
	service := &ManagerService{publishAcquisition: func(value acquisition.OperationStatus) { status = value }}
	service.publishTerminalPreparation(
		"install-dsh",
		acquisition.ArtifactIdentity{Kind: acquisition.ArtifactDSH, Name: "@deepseek-ai/dsh", Version: "2.4.6"},
		"2.4.6",
		lifecycle.RuntimePreparation{
			State:         lifecycle.RuntimePreparationAcquiringNode,
			Operation:     lifecycle.RuntimePreparationOperationDownloadNode,
			TargetVersion: "v24.20.0",
			Source:        lifecycle.RuntimePreparationSourceOfficial,
		},
		lifecycle.Failure{Code: lifecycle.ErrorRuntimeInstallFailed, Summary: "Node installation failed", Retryable: true},
	)
	if status.Artifact.Kind != acquisition.ArtifactNode || status.Artifact.Version != "v24.20.0" || status.State != acquisition.OperationFailed {
		t.Fatalf("nested Node terminal status = %#v", status)
	}
}

func TestManagerServiceProjectsArtifactRouteAttemptAndProgress(t *testing.T) {
	var status acquisition.OperationStatus
	service := &ManagerService{publishAcquisition: func(value acquisition.OperationStatus) { status = value }}
	service.publishOperationStatus("install-dsh", acquisition.ArtifactIdentity{Kind: acquisition.ArtifactDSH, Name: "@deepseek-ai/dsh", Version: "2.4.6"}, lifecycle.RuntimePreparation{
		State: lifecycle.RuntimePreparationAcquiringNode, Operation: lifecycle.RuntimePreparationOperationDownloadNode,
		TargetVersion: "v24.20.0", Source: lifecycle.RuntimePreparationSourceMirror,
		ReceivedBytes: 10, TotalBytes: 20, HasTotal: true, CanCancel: true,
	})
	if status.OperationID != "install-dsh" || status.Artifact.Kind != acquisition.ArtifactNode || status.Artifact.Version != "v24.20.0" || status.Route != acquisition.RouteMirror || status.Attempt != 2 || status.ReceivedBytes != 10 || !status.CanCancel {
		t.Fatalf("acquisition projection = %#v", status)
	}
}

func assertServiceFailureCode(t *testing.T, err error, want lifecycle.ErrorCode) {
	t.Helper()
	var failure lifecycle.Failure
	if !errors.As(err, &failure) {
		t.Fatalf("error %v is not a lifecycle failure", err)
	}
	if failure.Code != want {
		t.Fatalf("failure code = %s, want %s", failure.Code, want)
	}
}

type acceptingPluginManager struct {
	*dshmanager.Manager
	accepted bool
}

func (m *acceptingPluginManager) ApplyPlugin(ctx context.Context, launch dshmanager.ResolvedLaunch, _, _ string) (dshmanager.PluginResult, error) {
	m.accepted = dshmanager.AcceptIncompatible(ctx)
	return dshmanager.PluginResult{Profile: launch.Target.Profile}, nil
}

func TestUpgradePluginCarriesAcceptIncompatibleToManager(t *testing.T) {
	f := newRunContextSwitchFixture(t)
	defer f.close()
	f.startReady(t)
	manager := &acceptingPluginManager{Manager: f.manager}
	f.host.deps.Manager = manager
	service := NewManagerService(f.manager, f.host)
	ctx := context.WithValue(context.Background(), application.WindowKey, startupTestWindow{name: "workspace"})
	_, err := service.UpgradePlugin(ctx, dshmanager.PluginUpgradeRequest{
		Target: dshmanager.PluginTarget{Profile: f.target("alpha").Profile}, Package: "@scope/pkg", AcceptIncompatible: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !manager.accepted {
		t.Fatal("Host did not preserve the accepted incompatibility context")
	}
}

func TestStandalonePermissionSurfaceHasOnlyNarrowAuthority(t *testing.T) {
	s := automation.New(newPetServiceManager(t, settings.DefaultValues()), nil)
	defer s.Close()
	api := NewAutomationService(s)
	popup := LocalClientContext(context.Background(), "browser-permission")
	if _, e := api.GetBrowserPermission(popup); e != nil {
		t.Fatal(e)
	}
	if _, e := api.GetAutomation(popup); e == nil {
		t.Fatal("permission popup read broad workbench state")
	}
	if _, e := api.RepairAutomation(popup, "browser"); e == nil {
		t.Fatal("permission popup changed component state")
	}
	if _, e := api.GetBrowserPermission(LocalClientContext(context.Background(), "worker")); e == nil {
		t.Fatal("worker read consent")
	}
	called := false
	SetBrowserPermissionRendered(api, func(string) { called = true })
	for _, surface := range []string{"workspace", "worker", "browser-permission"} {
		if err := api.ReportBrowserPermissionRendered(LocalClientContext(context.Background(), surface), "old-or-invented"); err == nil {
			t.Fatalf("invalid render report admitted from %s", surface)
		}
	}
	if called {
		t.Fatal("render report without a current waiting permission reached its owner")
	}
}

func TestAutomationBindingsRequireTrustedWorkbench(t *testing.T) {
	state := automation.New(newPetServiceManager(t, settings.DefaultValues()), nil)
	defer state.Close()
	service := NewAutomationService(state)
	worker := LocalClientContext(context.Background(), "worker")
	if _, err := service.GetAutomation(worker); err == nil {
		t.Fatal("Worker read trusted settings")
	}
	if _, err := service.SetAutomationEnabled(worker, "browser", true); err == nil {
		t.Fatal("Worker changed intent")
	}
	if _, err := service.SetDefaultBrowserEnabled(worker, false); err == nil {
		t.Fatal("Worker changed browser path")
	}
	if _, err := service.RetryAutomation(worker, "browser"); err == nil {
		t.Fatal("Worker retried trusted preparation")
	}
	for _, action := range []func(context.Context) error{
		func(ctx context.Context) error { _, e := service.ConfirmBrowserBinding(ctx, "candidate"); return e },
		func(ctx context.Context) error { _, e := service.SelectBrowserBinding(ctx, "binding"); return e },
		func(ctx context.Context) error { _, e := service.CancelBrowserBinding(ctx, "candidate"); return e },
		func(ctx context.Context) error { _, e := service.ForgetBrowserBinding(ctx, "binding"); return e },
		func(ctx context.Context) error { _, e := service.PrepareBrowserConnection(ctx); return e },

		func(ctx context.Context) error {
			_, e := service.RenameBrowserBinding(ctx, "binding", "name")
			return e
		},
		func(ctx context.Context) error { _, e := service.ConfigureBrowserLaunch(ctx, "binding"); return e },
		func(ctx context.Context) error { _, e := service.ClearBrowserLaunch(ctx, "binding"); return e },
		func(ctx context.Context) error { _, e := service.OpenBrowserProfile(ctx, "binding"); return e },
		service.OpenBrowserExtensionFolder,
	} {
		if e := action(worker); e == nil {
			t.Fatal("Worker changed browser setup")
		}
		if e := action(LocalClientContext(context.Background(), "workspace")); e == nil {
			t.Fatal("changed setup before Worker readiness")
		}
	}
	workspace := LocalClientContext(context.Background(), "workspace")
	if _, err := service.GetAutomation(workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetAutomationEnabled(workspace, "browser", true); err == nil {
		t.Fatal("changed settings before Worker readiness")
	}
}

type setupRegistrar struct{ calls int }

func (r *setupRegistrar) Ensure(context.Context) []browserhost.Registration {
	r.calls++
	return []browserhost.Registration{{Browser: "chrome", Registered: true}}
}
func (*setupRegistrar) Refresh(context.Context) error { return nil }
func (*setupRegistrar) Remove(context.Context) error  { return nil }
func TestBrowserSetupRequiresExplicitUserAction(t *testing.T) {
	state := automation.New(newPetServiceManager(t, settings.DefaultValues()), nil)
	defer state.Close()
	state.Worker("setup", true, true)
	service := NewAutomationService(state)
	registrar := &setupRegistrar{}
	SetBrowserHostRegistrar(service, registrar)
	workspace := LocalClientContext(context.Background(), "workspace")
	snapshot, err := service.SetAutomationEnabled(workspace, "browser", true)
	if err != nil {
		t.Fatal(err)
	}
	if registrar.calls != 0 || snapshot.Browser.Dependency != "unprepared" {
		t.Fatal("enabling installed components", snapshot)
	}
	opened := false
	SetBrowserExtensionFolder(service, func() error { opened = true; return nil })
	if err = service.OpenBrowserExtensionFolder(workspace); err != nil {
		t.Fatal(err)
	}
	if !opened || registrar.calls != 0 {
		t.Fatal("opening folder prepared components")
	}
	if _, err = service.PrepareBrowserConnection(workspace); err != nil {
		t.Fatal(err)
	}
	if registrar.calls != 1 {
		t.Fatal("explicit setup did not prepare host")
	}
	service.SetDefaultBrowserEnabled(workspace, false)
	if _, err = service.SetDefaultBrowserEnabled(workspace, true); err != nil {
		t.Fatal(err)
	}
	if registrar.calls != 1 {
		t.Fatal("reenabling installed components")
	}
}

func TestSetAppearanceRequiresTheWorkbenchAndPublishesAfterSave(t *testing.T) {
	manager := newPetServiceManager(t, settings.DefaultValues())
	service := NewSettingsService(manager, nil, nil)
	var published []settings.Appearance
	SetAppearanceChanged(service, func(appearance settings.Appearance) { published = append(published, appearance) })

	if _, err := service.SetAppearance(LocalClientContext(context.Background(), "worker"), "monochrome", "dark"); err == nil {
		t.Fatal("an untrusted surface changed the appearance")
	}
	if _, err := service.SetAppearance(LocalClientContext(context.Background(), "workspace"), "monochrome", "sepia"); err == nil {
		t.Fatal("an unsupported mode was accepted")
	}
	if len(published) != 0 {
		t.Fatalf("published before a successful save: %#v", published)
	}
	values, err := service.SetAppearance(LocalClientContext(context.Background(), "workspace"), "monochrome", "dark")
	if err != nil {
		t.Fatal(err)
	}
	want := settings.Appearance{Theme: settings.ThemeMonochrome, Mode: settings.AppearanceDark}
	if values.Appearance != want || len(published) != 1 || published[0] != want {
		t.Fatalf("values = %#v, published = %#v", values.Appearance, published)
	}
}

func TestAcknowledgeBackgroundNoticeRequiresTheWorkbenchAndPublishesSavedValues(t *testing.T) {
	values := settings.DefaultValues()
	store := &petServiceStore{values: &values}
	manager := newPetServiceManagerWithStore(t, store, values)
	service := NewSettingsService(manager, nil, nil)
	published := 0
	manager.OnChange(func(values settings.Values) {
		if !values.BackgroundNoticeAcknowledged || store.saves != 1 {
			t.Error("acknowledgement published before persistence")
		}
		published++
	})
	if _, err := service.AcknowledgeBackgroundNotice(LocalClientContext(context.Background(), "worker")); err == nil {
		t.Fatal("untrusted caller acknowledged notice")
	}
	if store.saves != 0 || published != 0 {
		t.Fatal("untrusted call changed settings")
	}
	got, err := service.AcknowledgeBackgroundNotice(LocalClientContext(context.Background(), "workspace"))
	if err != nil || !got.BackgroundNoticeAcknowledged || !store.values.BackgroundNoticeAcknowledged || published != 1 {
		t.Fatalf("got=%+v published=%d err=%v", got, published, err)
	}
}

func TestSetVerboseLoggingRequiresTheWorkbenchAndNotifies(t *testing.T) {
	manager := newPetServiceManager(t, settings.DefaultValues())
	service := NewSettingsService(manager, nil, nil)
	var applied []bool
	SetVerboseLoggingChanged(service, func(enabled bool) { applied = append(applied, enabled) })

	if _, err := service.SetVerboseLogging(LocalClientContext(context.Background(), "worker"), true); err == nil {
		t.Fatal("an untrusted surface changed verbose logging")
	}
	if len(applied) != 0 {
		t.Fatalf("verbose logging applied before a successful trusted save: %v", applied)
	}
	values, err := service.SetVerboseLogging(LocalClientContext(context.Background(), "workspace"), true)
	if err != nil {
		t.Fatal(err)
	}
	if !values.VerboseLogging || len(applied) != 1 || !applied[0] {
		t.Fatalf("values = %v, applied = %v", values.VerboseLogging, applied)
	}
}

func TestSetUpdateChannelSwitchesTheUpdaterBeforeSaving(t *testing.T) {
	values := settings.DefaultValues()
	store := &petServiceStore{values: &values}
	manager := newPetServiceManagerWithStore(t, store, values)
	service := NewSettingsService(manager, nil, nil)
	var switches []settings.UpdateChannel
	var savesAtSwitch []int
	SetUpdateChannelChanged(service, func(_ context.Context, channel settings.UpdateChannel) error {
		switches = append(switches, channel)
		savesAtSwitch = append(savesAtSwitch, store.saves)
		return nil
	})

	if _, err := service.SetUpdateChannel(LocalClientContext(context.Background(), "worker"), "nightly"); err == nil {
		t.Fatal("an untrusted surface changed the update channel")
	}
	saved, err := service.SetUpdateChannel(LocalClientContext(context.Background(), "workspace"), "nightly")
	if err != nil {
		t.Fatal(err)
	}
	if len(switches) != 1 || switches[0] != settings.UpdateChannelNightly {
		t.Fatalf("updater switches = %v, want [nightly]", switches)
	}
	if savesAtSwitch[0] != 0 {
		t.Fatal("the channel was saved before the updater switched")
	}
	if saved.UpdateChannel != settings.UpdateChannelNightly || store.saves != 1 {
		t.Fatalf("saved channel = %q with %d saves", saved.UpdateChannel, store.saves)
	}
	if got, err := manager.Snapshot(context.Background()); err != nil || got.UpdateChannel != settings.UpdateChannelNightly {
		t.Fatalf("stored channel = %q (%v)", got.UpdateChannel, err)
	}
}

func TestSetUpdateChannelRefusalKeepsTheSavedChannel(t *testing.T) {
	values := settings.DefaultValues()
	store := &petServiceStore{values: &values}
	manager := newPetServiceManagerWithStore(t, store, values)
	service := NewSettingsService(manager, nil, nil)
	var switches []settings.UpdateChannel
	SetUpdateChannelChanged(service, func(_ context.Context, channel settings.UpdateChannel) error {
		switches = append(switches, channel)
		return errors.New("the update channel cannot change while an update is installing")
	})

	if _, err := service.SetUpdateChannel(LocalClientContext(context.Background(), "workspace"), "nightly"); err == nil {
		t.Fatal("a channel switch the updater refused was accepted")
	}
	if len(switches) != 1 || switches[0] != settings.UpdateChannelNightly {
		t.Fatalf("updater switches = %v, want [nightly]", switches)
	}
	if store.saves != 0 {
		t.Fatalf("a refused switch saved settings %d times", store.saves)
	}
	if got := values.UpdateChannel; got != settings.UpdateChannelStable {
		t.Fatalf("stored channel = %q after a refused switch, want stable", got)
	}
}

func TestSetUpdateChannelRestoresTheUpdaterWhenTheSaveFails(t *testing.T) {
	values := settings.DefaultValues()
	store := &petServiceStore{values: &values, err: errors.New("settings file is not writable")}
	manager := newPetServiceManagerWithStore(t, store, values)
	service := NewSettingsService(manager, nil, nil)
	var switches []settings.UpdateChannel
	SetUpdateChannelChanged(service, func(_ context.Context, channel settings.UpdateChannel) error {
		switches = append(switches, channel)
		return nil
	})

	if _, err := service.SetUpdateChannel(LocalClientContext(context.Background(), "workspace"), "beta"); err == nil {
		t.Fatal("a channel that could not be saved was reported as saved")
	}
	if len(switches) != 2 || switches[0] != settings.UpdateChannelBeta || switches[1] != settings.UpdateChannelStable {
		t.Fatalf("updater switches = %v, want [beta stable]", switches)
	}
	if got := values.UpdateChannel; got != settings.UpdateChannelStable {
		t.Fatalf("stored channel = %q after a failed save, want stable", got)
	}
}

func TestSetUpdateChannelRejectsUnknownChannelsAndRepeats(t *testing.T) {
	values := settings.DefaultValues()
	store := &petServiceStore{values: &values}
	manager := newPetServiceManagerWithStore(t, store, values)
	service := NewSettingsService(manager, nil, nil)
	var switches []settings.UpdateChannel
	SetUpdateChannelChanged(service, func(_ context.Context, channel settings.UpdateChannel) error {
		switches = append(switches, channel)
		return nil
	})

	if _, err := service.SetUpdateChannel(LocalClientContext(context.Background(), "workspace"), "canary"); err == nil {
		t.Fatal("an unknown update channel was accepted")
	}
	repeat, err := service.SetUpdateChannel(LocalClientContext(context.Background(), "workspace"), "stable")
	if err != nil {
		t.Fatal(err)
	}
	if len(switches) != 0 || store.saves != 0 {
		t.Fatalf("switches = %v with %d saves, want no work", switches, store.saves)
	}
	if repeat.UpdateChannel != settings.UpdateChannelStable {
		t.Fatalf("channel = %q, want stable", repeat.UpdateChannel)
	}
}

func TestHostAppearanceIsReadOnlyForTheStartupSurface(t *testing.T) {
	service := NewHostService(&Host{}, nil)
	stored := settings.Appearance{Theme: settings.ThemeMonochrome, Mode: settings.AppearanceLight}
	SetHostAppearanceProvider(service, func() settings.Appearance { return stored })
	if got := service.GetAppearance(LocalClientContext(context.Background(), "workspace")); got != stored {
		t.Fatalf("startup appearance = %#v", got)
	}
	if got := service.GetAppearance(context.Background()); got != settings.DefaultAppearance() {
		t.Fatalf("untrusted caller read %#v", got)
	}
}

func TestDiagnosticsServiceRequiresWorkspace(t *testing.T) {
	service := NewDiagnosticsService(diagnostics.New(diagnostics.Config{Dir: t.TempDir()}), func(string) error { return nil }, func(string) (string, error) {
		return filepath.Join(t.TempDir(), "diagnostics.zip"), nil
	})
	ctx := LocalClientContext(context.Background(), "worker")
	if _, err := service.GetProblems(ctx); err == nil {
		t.Fatal("worker window received the problem list")
	}
	if _, err := service.GetReport(ctx, ""); err == nil {
		t.Fatal("worker window received a report")
	}
	if _, err := service.ExportBundle(ctx); err == nil {
		t.Fatal("worker window exported a bundle")
	}
	if err := service.OpenLogFolder(ctx); err == nil {
		t.Fatal("worker window opened the log folder")
	}
}

func TestExportBundleCancelledReturnsEmptyResult(t *testing.T) {
	logDir := t.TempDir()
	service := NewDiagnosticsService(diagnostics.New(diagnostics.Config{Dir: logDir}), func(string) error { return nil }, func(string) (string, error) {
		return "", nil
	})
	result, err := service.ExportBundle(LocalClientContext(context.Background(), "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Path != "" || result.Size != 0 || result.Omitted != nil {
		t.Fatalf("cancelled result = %#v, want zero value", result)
	}
	entries, err := os.ReadDir(logDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("cancelled export created files: %v", entries)
	}
}

func TestExportBundleWritesChosenPath(t *testing.T) {
	outputDir := t.TempDir()
	chosenPath := filepath.Join(outputDir, "chosen.zip")
	service := NewDiagnosticsService(diagnostics.New(diagnostics.Config{Dir: t.TempDir()}), func(string) error { return nil }, func(string) (string, error) {
		return chosenPath, nil
	})
	result, err := service.ExportBundle(LocalClientContext(context.Background(), "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Path != chosenPath || result.Size <= 0 {
		t.Fatalf("export result = %#v", result)
	}
	if info, err := os.Stat(chosenPath); err != nil || info.Size() == 0 {
		t.Fatalf("bundle file = %#v, error = %v", info, err)
	}
}
