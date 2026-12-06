package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/dshadapter"
	"github.com/local/dsh-work/internal/dshmanager"
	"github.com/local/dsh-work/internal/lifecycle"
	"github.com/local/dsh-work/internal/supervisor"
)

type blockedHealthManager struct {
	*dshmanager.Manager
	entered chan struct{}
	release chan struct{}
	done    chan struct{}
}

func (m *blockedHealthManager) CommitHealthy(ctx context.Context, _ dshmanager.ResolvedLaunch) (dshmanager.Snapshot, error) {
	close(m.entered)
	defer close(m.done)
	select {
	case <-ctx.Done():
	case <-m.release:
	}
	return dshmanager.Snapshot{}, ctx.Err()
}

func (m *blockedHealthManager) BeginRunContextSwitch(ctx context.Context) error {
	<-m.done // Like the real manager, wait for the commit operation to release its gate.
	return m.Manager.BeginRunContextSwitch(ctx)
}

func TestCancelInterruptsHealthCommitBeforeWaitingForManagerGuard(t *testing.T) {
	f := newRunContextSwitchFixture(t)
	m := &blockedHealthManager{Manager: f.manager, entered: make(chan struct{}), release: make(chan struct{}), done: make(chan struct{})}
	f.host.deps.Manager = m
	defer f.close()
	defer close(m.release)
	f.host.Start()
	select {
	case <-m.entered:
	case <-time.After(time.Second):
		t.Fatal("startup did not reach health commit")
	}
	if state := f.host.Status(); state.State != lifecycle.StateStarting || state.Phase != lifecycle.PhaseCheckpoint {
		t.Fatalf("health commit published premature readiness: %+v", state)
	}
	result := make(chan lifecycle.Status, 1)
	go func() { result <- f.host.Cancel() }()
	select {
	case state := <-result:
		if state.State != lifecycle.StateStopping {
			t.Fatalf("cancel returned %s", state.State)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel waited for the commit before cancelling it")
	}
	f.waitForHostState(t, lifecycle.StateStopped)
}

func TestColdStartupRestoresPersistedVersionRecord(t *testing.T) {
	f := newRunContextSwitchFixture(t)
	defer f.close()
	f.startReady(t)
	if err := f.host.ShutdownForApp(); err != nil {
		t.Fatal(err)
	}
	snapshot, err := f.manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	runtime := snapshot.Runtimes[0]
	statePath := filepath.Join(filepath.Dir(runtime.Path), "manager.json")
	installer := &versionRecoveryFixtureInstaller{runtime: runtime}
	manager, err := dshmanager.New(dshmanager.Config{StatePath: statePath, PluginCommands: switchVersionCommands{}, CommandRunner: versionRecoveryFixtureRunner{}, RuntimeInstaller: installer})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(runtime.Path); err != nil {
		t.Fatal(err)
	}
	f.host = NewHost(Dependencies{DSH: f.dsh, Manager: manager, Supervisor: f.supervisor, Channel: &testChannel{server: f.dsh.server}}, f.host.config)
	f.host.Start()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snapshot, err = manager.Snapshot(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.LastSwitchAttempt != nil && snapshot.LastSwitchAttempt.Rollback == dshmanager.RollbackRestored {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if snapshot.LastSwitchAttempt == nil || snapshot.LastSwitchAttempt.Rollback != dshmanager.RollbackRestored {
		t.Fatalf("cold recovery did not complete: %#v, status %#v", snapshot.LastSwitchAttempt, f.host.Status())
	}
	assertRunContext(t, snapshot.Current, f.target("alpha"), "recovered current")
	if installer.calls != 1 || f.host.Status().State != lifecycle.StateReady {
		t.Fatal("version recovery did not reinstall and reach Ready")
	}
}

type filePluginManager struct {
	*dshmanager.Manager
	path string
	host *Host
}

func (m *filePluginManager) ApplyPlugin(ctx context.Context, launch dshmanager.ResolvedLaunch, spec, operation string) (dshmanager.PluginResult, error) {
	if run := m.host.activeRun(); run != nil && run.cleanupPending() {
		return dshmanager.PluginResult{}, errors.New("plugin ran before worker cleanup")
	}
	return dshmanager.PluginResult{Profile: launch.Target.Profile}, os.WriteFile(m.path, []byte("broken"), 0o600)
}

type fileHealthDSH struct {
	*switchTestDSH
	path string
}

func (d *fileHealthDSH) Probe(ctx context.Context, announcement dshadapter.ReadyAnnouncement, plan supervisor.LaunchPlan, client *http.Client) error {
	data, err := os.ReadFile(d.path)
	if err != nil || string(data) != "healthy" {
		return errors.New("plugin failed to load")
	}
	return d.switchTestDSH.Probe(ctx, announcement, plan, client)
}

func TestPluginChangesReinstallVersionsThroughSwitchTransaction(t *testing.T) {
	for _, operation := range []string{"add", "update", "remove"} {
		t.Run(operation, func(t *testing.T) {
			f := newRunContextSwitchFixture(t, func(c *dshmanager.Config) {
				profile := filepath.Join(c.DataDirectories[0].Path, "profiles", "alpha")
				c.PluginCommands = dshadapter.NewPluginCommands()
				c.CommandRunner = versionRecoveryFixtureRunner{profile: profile}
				for name, contents := range map[string]string{"package.json": `{"dependencies":{"plugin":"1.0.0"}}`, "pnpm-lock.yaml": "lockfileVersion: '9.0'\n", "node_modules/plugin/package.json": `{"version":"1.0.0"}`} {
					path := filepath.Join(profile, name)
					if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
						t.Fatal(err)
					}
				}
			})
			defer f.close()
			snapshot, err := f.manager.Snapshot(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(snapshot.DataDirectories[0].Path, "profiles", "alpha", "plugin-state")
			if err := os.WriteFile(path, []byte("healthy"), 0o600); err != nil {
				t.Fatal(err)
			}
			f.host.deps.Manager = &filePluginManager{Manager: f.manager, path: path, host: f.host}
			f.host.deps.DSH = &fileHealthDSH{switchTestDSH: f.dsh, path: path}
			f.startReady(t)
			target := dshmanager.PluginTarget{Profile: f.target("alpha").Profile}
			switch operation {
			case "add":
				_, err = f.host.InstallPlugin(context.Background(), dshmanager.PluginInstallRequest{Target: target, Package: "plugin"})
			case "update":
				_, err = f.host.UpgradePlugin(context.Background(), dshmanager.PluginUpgradeRequest{Target: target, Package: "plugin"})
			case "remove":
				_, err = f.host.RemovePlugin(context.Background(), dshmanager.PluginRemoveRequest{Target: target, Package: "plugin"})
			}
			if err == nil {
				t.Fatal("broken plugin was accepted")
			}
			snapshot, err = f.manager.Snapshot(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if snapshot.LastSwitchAttempt == nil || snapshot.LastSwitchAttempt.Rollback != dshmanager.RollbackRestored {
				t.Fatalf("plugin recovery = %#v", snapshot.LastSwitchAttempt)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "healthy" {
				t.Fatalf("plugin contents = %q, %v", data, err)
			}
			if f.host.Status().State != lifecycle.StateReady {
				t.Fatal("restored plugin worker is not Ready")
			}
		})
	}
}

type batchPluginManager struct {
	*dshmanager.Manager
	host        *Host
	calls       []string
	generations []string
	fail        string
}

func (m *batchPluginManager) ApplyPlugin(ctx context.Context, launch dshmanager.ResolvedLaunch, spec, operation string) (dshmanager.PluginResult, error) {
	if run := m.host.activeRun(); run != nil && run.cleanupPending() {
		return dshmanager.PluginResult{}, errors.New("plugin ran before worker cleanup")
	}
	m.calls = append(m.calls, operation+":"+spec)
	m.generations = append(m.generations, m.host.Status().GenerationID)
	if spec == m.fail {
		return dshmanager.PluginResult{}, errors.New("upgrade rejected")
	}
	return dshmanager.PluginResult{Profile: launch.Target.Profile}, nil
}

func TestUpgradePluginsRestartsWorkerOnce(t *testing.T) {
	for _, fail := range []string{"", "beta"} {
		t.Run("fail="+fail, func(t *testing.T) {
			f := newRunContextSwitchFixture(t)
			defer f.close()
			manager := &batchPluginManager{Manager: f.manager, host: f.host, fail: fail}
			f.host.deps.Manager = manager
			f.startReady(t)
			before := f.host.Status().GenerationID
			target := dshmanager.PluginTarget{Profile: f.target("alpha").Profile}
			request := dshmanager.PluginUpgradeAllRequest{Target: target, Packages: []string{"alpha", " beta ", "alpha", "gamma"}, ExpectedGeneration: before}
			_, err := f.host.UpgradePlugins(context.Background(), request)
			want := []string{"update:alpha", "update:beta", "update:gamma"}
			if fail != "" {
				want = want[:2]
				if err == nil {
					t.Fatal("failed batch upgrade was accepted")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if strings.Join(manager.calls, ",") != strings.Join(want, ",") {
				t.Fatalf("calls = %v, want %v", manager.calls, want)
			}
			for _, generation := range manager.generations[1:] {
				if generation != manager.generations[0] {
					t.Fatalf("worker restarted between upgrades: %v", manager.generations)
				}
			}
			status := f.host.Status()
			if status.State != lifecycle.StateReady || status.GenerationID == before {
				t.Fatalf("status after batch = %#v", status)
			}
			_, err = f.host.UpgradePlugins(context.Background(), request)
			assertFailureCode(t, err, lifecycle.ErrorManagerOperationBusy)
			if len(manager.calls) != len(want) || f.host.Status().GenerationID != status.GenerationID {
				t.Fatalf("duplicate request mutated replacement Worker: %v", manager.calls)
			}
		})
	}
}

func TestUpgradePluginsRejectsEmptyBatch(t *testing.T) {
	f := newRunContextSwitchFixture(t)
	defer f.close()
	f.startReady(t)
	before := f.host.Status().GenerationID
	target := dshmanager.PluginTarget{Profile: f.target("alpha").Profile}
	if _, err := f.host.UpgradePlugins(context.Background(), dshmanager.PluginUpgradeAllRequest{Target: target, Packages: []string{" ", ""}}); err == nil {
		t.Fatal("empty batch was accepted")
	}
	if f.host.Status().GenerationID != before {
		t.Fatal("empty batch restarted the worker")
	}
}

func TestStartupMissingRuntimePreservesConfiguredEnvironment(t *testing.T) {
	f := newRunContextSwitchFixture(t)
	defer f.close()
	before, err := f.manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, runtime := range before.Runtimes {
		if runtime.ID == before.Configured.RuntimeID {
			if err := os.Rename(runtime.Path, runtime.Path+".unavailable"); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.host.Start()
	f.waitForHostState(t, lifecycle.StateFailed)
	after, err := f.manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if after.Current != nil || after.Configured == nil || *after.Configured != *before.Configured {
		t.Fatalf("missing runtime changed environment: %#v", after)
	}
}

type versionRecoveryFixtureInstaller struct {
	runtime dshmanager.RuntimeInfo
	calls   int
}

func (i *versionRecoveryFixtureInstaller) Install(context.Context, string) (dshmanager.RuntimeInfo, error) {
	return i.runtime, nil
}
func (i *versionRecoveryFixtureInstaller) ForceInstall(context.Context, string, dshmanager.ResolvedNode) (dshmanager.RuntimeInfo, error) {
	i.calls++
	if err := os.WriteFile(i.runtime.Path, []byte("test runtime"), 0600); err != nil {
		return dshmanager.RuntimeInfo{}, err
	}
	return i.runtime, nil
}

type versionRecoveryFixtureRunner struct{ profile string }

func (r versionRecoveryFixtureRunner) Run(_ context.Context, _ string, args []string, _ map[string]string, _ string) (dshmanager.CommandResult, error) {
	if len(args) > 3 && args[3] == "install" {
		if err := os.WriteFile(filepath.Join(r.profile, "plugin-state"), []byte("healthy"), 0600); err != nil {
			return dshmanager.CommandResult{}, err
		}
	}
	return dshmanager.CommandResult{}, nil
}

func TestVersionRecoveryHostPolicyAndReadyLifetime(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		t.Run(map[bool]string{true: "automatic", false: "choose"}[automatic], func(t *testing.T) {
			installer := &versionRecoveryFixtureInstaller{}
			var profile string
			f := newRunContextSwitchFixture(t, func(c *dshmanager.Config) {
				c.PluginCommands = dshadapter.NewPluginCommands()
				installer.runtime = c.Runtimes[0]
				c.RuntimeInstaller = installer
				profile = filepath.Join(c.DataDirectories[0].Path, "profiles", "alpha")
				c.CommandRunner = versionRecoveryFixtureRunner{profile: profile}
				if err := os.WriteFile(filepath.Join(profile, "package.json"), []byte(`{"dependencies":{"plugin":"1.0.0"}}`), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Join(profile, "node_modules", "plugin"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(profile, "node_modules", "plugin", "package.json"), []byte(`{"version":"1.0.0"}`), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(profile, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\nimporters:\n  .:\n    dependencies:\n      plugin:\n        specifier: 1.0.0\n        version: 1.0.0\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(profile, "plugin-state"), []byte("healthy"), 0600); err != nil {
					t.Fatal(err)
				}
			})
			defer f.close()
			f.host.deps.AutomaticRuntimeRollback = func() bool { return automatic }
			f.host.deps.DSH = &fileHealthDSH{switchTestDSH: f.dsh, path: filepath.Join(profile, "plugin-state")}
			f.startReady(t)
			s, err := f.manager.Snapshot(context.Background())
			if err != nil || s.RestorePoints.LastRunning == "" {
				t.Fatalf("no startup point: %+v %v", s.RestorePoints, err)
			}
			// A candidate that fails readiness uses the saved point despite an identical
			// runtime/profile selection. Tuple equality is not a recovery shortcut.
			target := f.target("alpha")
			var mutate = func(context.Context, dshmanager.ResolvedLaunch) error {
				return os.WriteFile(filepath.Join(profile, "plugin-state"), []byte("broken"), 0600)
			}
			if !automatic {
				target = f.target("beta")
				f.dsh.setFailure("beta", true)
				mutate = nil
			}
			_, err = f.host.applyRunContext(context.Background(), target, mutate, nil, false)
			if err == nil {
				t.Fatal("candidate failure was lost")
			}
			s, _ = f.manager.Snapshot(context.Background())
			if automatic {
				if installer.calls != 1 || s.Current == nil || f.host.Status().State != lifecycle.StateReady {
					t.Fatalf("automatic restore did not complete: calls=%d snapshot=%+v", installer.calls, s)
				}
			} else {
				if installer.calls != 0 || s.Current != nil {
					t.Fatal("choose mode performed automatic installation")
				}
				if _, err = f.host.RestoreKnownGood(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			run := f.host.activeRun()
			select {
			case <-run.done:
				t.Fatal("restored Worker died after request completed")
			case <-time.After(20 * time.Millisecond):
			}
			s, _ = f.manager.Snapshot(context.Background())
			if s.RestorePoints.Operation == nil || s.RestorePoints.Operation.Status != "completed" {
				t.Fatal("recovery was not committed")
			}
		})
	}
}

func TestWebBootMustCompleteBeforeSuccessPoint(t *testing.T) {
	for _, outcome := range []string{"success", "plugin failure", "timeout", "cancel"} {
		t.Run(outcome, func(t *testing.T) {
			f := newRunContextSwitchFixture(t)
			defer f.dsh.server.Close()
			f.host.config.RequireWebBoot = true
			// Leave time for assertions and reporting on a busy CI runner.
			f.host.config.ReadinessTimeout = 10 * time.Second
			if outcome == "timeout" {
				f.host.config.ReadinessTimeout = time.Second
			}
			started := f.host.Start()
			defer f.host.Cancel()
			waitForWebBootPending(t, f.host)
			// HTTP readiness must leave the generation in Starting and no success point.
			if status := f.host.Status(); status.State != lifecycle.StateStarting {
				t.Fatalf("HTTP shell incorrectly completed startup: %+v", status)
			}
			snapshot, err := f.manager.Snapshot(context.Background())
			if err != nil || snapshot.RestorePoints.LastRunning != "" {
				t.Fatalf("HTTP shell recorded success: %+v, %v", snapshot.RestorePoints, err)
			}
			if err := f.host.ReportWebBoot("old-generation", ""); err == nil {
				t.Fatal("accepted old WebView result")
			}
			switch outcome {
			case "success", "plugin failure":
				detail := ""
				if outcome == "plugin failure" {
					detail = "web boot: 1 entry did not activate dsh-just-chat: pending (waiting for service: settingsScope)"
				}
				if err := f.host.ReportWebBoot(started.GenerationID, detail); err != nil {
					t.Fatal(err)
				}
				if outcome == "success" {
					f.waitForHostState(t, lifecycle.StateReady)
					snapshot, err = f.manager.Snapshot(context.Background())
					if err != nil || snapshot.RestorePoints.LastRunning == "" {
						t.Fatalf("mount did not record success: %v", err)
					}
					return
				}
				// A later success cannot override the first terminal failure.
				_ = f.host.ReportWebBoot(started.GenerationID, "")
			case "cancel":
				f.host.Cancel()
				f.waitForHostState(t, lifecycle.StateStopped)
			}
			if outcome != "cancel" {
				failed := f.waitForHostState(t, lifecycle.StateFailed)
				if failed.Error == nil {
					t.Fatal("missing web boot failure")
				}
				if outcome == "timeout" && (failed.Error.Code != lifecycle.ErrorDSHReadinessTimeout || failed.Error.Summary != "DSH did not finish loading its workspace.") {
					t.Fatalf("expected WebView boot timeout, got: %+v", failed.Error)
				}
			}
			snapshot, err = f.manager.Snapshot(context.Background())
			if err != nil || snapshot.RestorePoints.LastRunning != "" {
				t.Fatalf("failed boot recorded success: %+v %v", snapshot.RestorePoints, err)
			}
		})
	}
}

func TestCheckpointPublishSeesWebBootURL(t *testing.T) {
	f := newRunContextSwitchFixture(t)
	defer f.close()
	f.host.config.RequireWebBoot = true

	checkpointURL := make(chan string, 1)
	f.host.SetPublish(func(status lifecycle.Status) {
		f.statuses <- status
		if status.Phase == lifecycle.PhaseCheckpoint {
			checkpointURL <- f.host.WebBootURL()
		}
	})
	if status := f.host.Start(); status.State != lifecycle.StateStarting {
		t.Fatalf("Start() status = %+v", status)
	}
	waitForWebBootPending(t, f.host)
	select {
	case got := <-checkpointURL:
		if got != "/?generation=test-session" {
			t.Fatalf("WebBootURL at Checkpoint publish = %q, want %q", got, "/?generation=test-session")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Checkpoint status was not published")
	}
}

func waitForWebBootPending(t *testing.T, host *Host) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(time.Millisecond)
	defer poll.Stop()
	// Starting also covers Worker preparation. Wait for the candidate URL,
	// which is published after HTTP readiness and gates ReportWebBoot.
	// The deadline only bounds a broken startup; elapsed time is not readiness.
	for host.WebBootURL() == "" {
		status := host.Status()
		if status.State != lifecycle.StateStarting {
			t.Fatalf("startup ended before web boot became pending: %+v", status)
		}
		select {
		case <-poll.C:
		case <-deadline.C:
			t.Fatalf("timed out waiting for pending web boot: %+v", host.Status())
		}
	}
}

type appMigrationTestManager struct {
	*dshmanager.Manager
	calls   int
	launch  dshmanager.ResolvedLaunch
	request dshmanager.AppProfileMigrationRequest
	report  dshmanager.AppProfileMigrationReport
}

func (m *appMigrationTestManager) MigrateIntoAppProfile(_ context.Context, launch dshmanager.ResolvedLaunch, request dshmanager.AppProfileMigrationRequest) (dshmanager.AppProfileMigrationReport, error) {
	m.calls++
	m.launch = launch
	m.request = request
	return m.report, nil
}

type hostMigrationAppProfile struct{}

func (hostMigrationAppProfile) AppProfileBundles() []string { return nil }

func (hostMigrationAppProfile) InitializeAppProfile(profilePath string) error {
	if err := os.MkdirAll(profilePath, 0o700); err != nil {
		return err
	}
	manifest, err := json.Marshal(map[string]any{"name": "dsh-work-profile", "dependencies": map[string]string{}})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(profilePath, "package.json"), manifest, 0o600)
}

func TestHostMigrationRequiresCurrentAppProfile(t *testing.T) {
	fixture := newRunContextSwitchFixture(t)
	defer fixture.close()
	migrationManager := &appMigrationTestManager{Manager: fixture.manager}
	fixture.host.deps.Manager = migrationManager
	fixture.startReady(t)

	_, err := fixture.host.MigrateToAppProfile(context.Background(), dshmanager.AppProfileMigrationRequest{})
	if err == nil {
		t.Fatal("MigrateToAppProfile() error = nil, want busy failure outside DSH Work")
	}
	var failure *lifecycle.Failure
	if !errors.As(err, &failure) || failure == nil || failure.Code != lifecycle.ErrorManagerOperationBusy {
		t.Fatalf("MigrateToAppProfile() error = %v, want MANAGER_OPERATION_BUSY", err)
	}
	if migrationManager.calls != 0 {
		t.Fatalf("migration calls = %d, want 0", migrationManager.calls)
	}
}

func TestHostMigrationRunsOnceInsideReadyAppProfileSwitch(t *testing.T) {
	fixture := newRunContextSwitchFixture(t, func(config *dshmanager.Config) {
		managed := config.DataDirectories[0]
		managed.ID = "dsh-work"
		managed.Name = "DSH Work"
		config.DataDirectories = []dshmanager.DataDirectoryInfo{managed}
		config.DefaultRunContext = dshmanager.RunContext{
			RuntimeID: "dsh-alpha",
			Node:      dshmanager.NodeSelection{Kind: dshmanager.NodeSelectionSystem},
			Profile:   dshmanager.ProfileRef{DataDirectoryID: "dsh-work", Name: dshmanager.AppProfileName},
		}
		config.AppProfile = hostMigrationAppProfile{}
	})
	defer fixture.close()
	migrationManager := &appMigrationTestManager{
		Manager: fixture.manager,
		report:  dshmanager.AppProfileMigrationReport{Applied: []string{"patch"}},
	}
	fixture.host.deps.Manager = migrationManager
	fixture.startReady(t)
	request := dshmanager.AppProfileMigrationRequest{Source: dshmanager.AppProfileMigrationSource{Home: "source-home", Profile: "src"}, Patch: true}

	result, err := fixture.host.MigrateToAppProfile(context.Background(), request)
	if err != nil {
		t.Fatalf("MigrateToAppProfile() error = %v", err)
	}
	if migrationManager.calls != 1 || migrationManager.launch.Target.Profile != (dshmanager.ProfileRef{DataDirectoryID: "dsh-work", Name: dshmanager.AppProfileName}) || !reflect.DeepEqual(migrationManager.request, request) {
		t.Fatalf("migration calls/launch/request = %d / %#v / %#v", migrationManager.calls, migrationManager.launch.Target, migrationManager.request)
	}
	if len(result.Report.Applied) != 1 || result.Report.Applied[0] != "patch" {
		t.Fatalf("report = %#v, want migration result report", result.Report)
	}
	if result.Snapshot.Current == nil || result.Snapshot.Current.Profile != migrationManager.launch.Target.Profile {
		t.Fatalf("post-migration current context = %#v, want app profile", result.Snapshot.Current)
	}
	if fixture.supervisor.starts != 2 {
		t.Fatalf("Worker starts = %d, want one restart (2 total)", fixture.supervisor.starts)
	}
}
