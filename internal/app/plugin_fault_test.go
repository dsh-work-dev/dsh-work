package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/dshadapter"
	"github.com/local/dsh-work/internal/dshmanager"
	"github.com/local/dsh-work/internal/lifecycle"
	"github.com/local/dsh-work/internal/supervisor"
)

// The profile has two selected bundles, one installed but unselected bundle
// and one plain library dependency.
const faultProfileManifest = `{
  "dependencies": {"@acme/widget": "1.0.0", "@acme/other": "1.0.0", "@acme/idle": "1.0.0", "@acme/lib": "1.0.0"},
  "dsh": {"profile": {"bundles": ["@deepseek-ai/dsh-web-app", "@acme/widget", "@acme/other"]}}
}
`

var faultBundles = []string{"@acme/widget", "@acme/other", "@acme/idle"}

type faultPluginCommandRunner struct{}

func (faultPluginCommandRunner) Run(context.Context, string, []string, map[string]string, string) (dshmanager.CommandResult, error) {
	return dshmanager.CommandResult{}, nil
}

// exitingSupervisor starts Workers that exit before readiness with the given
// captured stderr, the shape of a plugin tree that failed to load.
type exitingSupervisor struct {
	stderr string
	starts int
}

func (s *exitingSupervisor) Start(context.Context, supervisor.LaunchPlan, supervisor.RawOutputHandler) (supervisor.Worker, error) {
	s.starts++
	worker := &exitingWorker{testWorker: newTestWorker(), stderr: s.stderr}
	worker.once.Do(func() { close(worker.exited) })
	return worker, nil
}

type exitingWorker struct {
	*testWorker
	stderr string
}

func (w *exitingWorker) Diagnostics() supervisor.Diagnostics {
	return supervisor.Diagnostics{StderrTail: w.stderr}
}

func newFaultTestHost(t *testing.T, stderr string) (*Host, *exitingSupervisor, chan lifecycle.Status, string) {
	t.Helper()
	supervisorAdapter := &exitingSupervisor{stderr: stderr}
	host, statuses, profilePath := newFaultTestHostWith(t, supervisorAdapter)
	return host, supervisorAdapter, statuses, profilePath
}

// readyThenExitSupervisor starts one Worker that reaches readiness and exits
// when the test closes it, with the given captured stderr.
type readyThenExitSupervisor struct {
	stderr string
	worker *exitingWorker
}

func (s *readyThenExitSupervisor) Start(_ context.Context, _ supervisor.LaunchPlan, rawHandler supervisor.RawOutputHandler) (supervisor.Worker, error) {
	s.worker = &exitingWorker{testWorker: newTestWorker(), stderr: s.stderr}
	if rawHandler != nil {
		rawHandler(supervisor.StreamStdout, "ready")
	}
	return s.worker, nil
}

func newFaultTestHostWith(t *testing.T, supervisorAdapter supervisor.Adapter) (*Host, chan lifecycle.Status, string) {
	t.Helper()
	root := t.TempDir()
	dataDirectory := filepath.Join(root, "dsh-work")
	profilePath := filepath.Join(dataDirectory, "profiles", "web")
	if err := os.MkdirAll(profilePath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profilePath, "package.json"), []byte(faultProfileManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range append(slices.Clone(faultBundles), "@acme/lib") {
		packagePath := filepath.Join(append([]string{profilePath, "node_modules"}, strings.Split(name, "/")...)...)
		if err := os.MkdirAll(packagePath, 0o700); err != nil {
			t.Fatal(err)
		}
		manifest := `{"name":"` + name + `","version":"1.0.0"}`
		if slices.Contains(faultBundles, name) {
			manifest = `{"name":"` + name + `","version":"1.0.0","dsh":{"bundle":{"patch":"patch.yml"}}}`
		}
		if err := os.WriteFile(filepath.Join(packagePath, "package.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runtimePath := filepath.Join(root, "dsh.cmd")
	if err := os.WriteFile(runtimePath, []byte("test runtime"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := dshmanager.New(dshmanager.Config{
		StatePath:       filepath.Join(root, "manager.json"),
		DataDirectories: []dshmanager.DataDirectoryInfo{{ID: "dsh-work", Name: "dsh-work", Path: dataDirectory, Ownership: dshmanager.DataDirectoryOwnershipDSHWork}},
		Runtimes:        []dshmanager.RuntimeInfo{{ID: "dsh-test", Version: testDSHVersion, Path: runtimePath}},
		DefaultRunContext: dshmanager.RunContext{
			RuntimeID: "dsh-test", Profile: dshmanager.ProfileRef{DataDirectoryID: "dsh-work", Name: "web"},
		},
		CommandRunner:  faultPluginCommandRunner{},
		PluginCommands: dshadapter.NewPluginCommands(),
	})
	if err != nil {
		t.Fatal(err)
	}
	dsh := newTestDSH()
	t.Cleanup(dsh.server.Close)
	host := NewHost(Dependencies{DSH: dsh, Manager: manager, Supervisor: supervisorAdapter, Channel: &testChannel{server: dsh.server}}, Config{
		BootstrapDirectory: t.TempDir(),
		DSHDataDirectory:   t.TempDir(),
		ReadinessTimeout:   time.Second,
		ProbeTimeout:       time.Second,
		EmptyTimeout:       time.Second,
		ShutdownTimeout:    time.Second,
	})
	// Cleanups run last-in first-out, so the Host finishes Worker cleanup
	// before the temporary directories above are removed.
	t.Cleanup(func() { _ = host.ShutdownForApp() })
	statuses := make(chan lifecycle.Status, 32)
	host.SetPublish(func(status lifecycle.Status) { statuses <- status })
	return host, statuses, profilePath
}

func TestStoredDataRejectionOffersNoPlugin(t *testing.T) {
	host, _, statuses, _ := newFaultTestHost(t, "Error: dsh: plugin tree failed to load: failed to apply loader entry ws (@acme/widget/workspace): corrupt Zstandard session log: first frame is not exactly one header line")
	host.Start()
	failed := waitForStatus(t, statuses, lifecycle.StateFailed)
	if failed.PluginFault != nil {
		t.Fatalf("stored-data rejection blamed a plugin: %+v", failed.PluginFault)
	}
}

func TestPluginFaultListsProfilePluginsWithSuspectsFirst(t *testing.T) {
	host, _, statuses, _ := newFaultTestHost(t, "Error: dsh: plugin tree failed to load: failed to apply loader entry ws (@acme/widget/workspace): boom")
	host.Start()
	failed := waitForStatus(t, statuses, lifecycle.StateFailed)
	want := []lifecycle.FaultPlugin{
		{Package: "@acme/widget", Enabled: true, Suspected: true},
		{Package: "@acme/idle"},
		{Package: "@acme/other", Enabled: true},
	}
	if failed.PluginFault == nil || !reflect.DeepEqual(failed.PluginFault.Plugins, want) {
		t.Fatalf("plugins = %+v", failed.PluginFault)
	}
}

type faultThenReadySupervisor struct {
	first  exitingSupervisor
	second readyThenExitSupervisor
	starts int
}

func (s *faultThenReadySupervisor) Start(ctx context.Context, plan supervisor.LaunchPlan, raw supervisor.RawOutputHandler) (supervisor.Worker, error) {
	s.starts++
	if s.starts == 1 {
		return s.first.Start(ctx, plan, raw)
	}
	return s.second.Start(ctx, plan, raw)
}

func TestDisableFaultPluginAndRetryUsesObservedFailedSelection(t *testing.T) {
	supervisor := &faultThenReadySupervisor{first: exitingSupervisor{stderr: "Error: dsh: failed to apply loader entry ws (@acme/widget/workspace): boom"}}
	host, statuses, profilePath := newFaultTestHostWith(t, supervisor)
	host.Start()
	failed := waitForStatus(t, statuses, lifecycle.StateFailed)
	ctx := context.Background()
	service := NewHostService(host, nil)
	if _, err := service.DisableFaultPluginAndRetry(ctx, failed.GenerationID, "@acme/widget"); err == nil {
		t.Fatal("an untrusted surface changed the failed profile")
	}
	ctx = LocalClientContext(ctx, "workspace")
	if _, err := service.DisableFaultPluginAndRetry(ctx, "older-failure", "@acme/widget"); err == nil {
		t.Fatal("an expired generation changed the failed profile")
	}
	if manifest := readFaultProfile(t, profilePath); !slices.Contains(manifest.DSH.Profile.Bundles, "@acme/widget") {
		t.Fatal("rejected requests disabled the plugin")
	}
	other := filepath.Join(filepath.Dir(profilePath), "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "package.json"), []byte(`{"dsh":{"profile":{"bundles":["@deepseek-ai/dsh-web-app"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := host.deps.Manager.(*dshmanager.Manager)
	selection, _, err := manager.RunContextState(ctx)
	if err != nil || selection == nil {
		t.Fatalf("failed selection = %v (%v)", selection, err)
	}
	changed := *selection
	changed.Profile.Name = "other"
	if _, err := manager.SetConfigured(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DisableFaultPluginAndRetry(ctx, failed.GenerationID, "@acme/widget"); err == nil {
		t.Fatal("retry accepted after the configured selection changed")
	}
	if manifest := readFaultProfile(t, profilePath); !slices.Contains(manifest.DSH.Profile.Bundles, "@acme/widget") {
		t.Fatal("stale selection disabled the plugin")
	}
	if _, err := manager.SetConfigured(ctx, *selection); err != nil {
		t.Fatal(err)
	}
	ready, err := service.DisableFaultPluginAndRetry(ctx, failed.GenerationID, "@acme/widget")
	if err != nil || ready.State != lifecycle.StateReady || ready.GenerationID == failed.GenerationID || ready.LaunchSelection == nil || ready.LaunchSelection.ProfileName != "web" {
		t.Fatalf("retry did not start the observed profile: %+v, %v", ready, err)
	}
	if manifest := readFaultProfile(t, profilePath); slices.Contains(manifest.DSH.Profile.Bundles, "@acme/widget") {
		t.Fatal("the failed profile still selects the plugin")
	}
}

func TestPluginFaultWithoutNamedPluginStillOffersPlugins(t *testing.T) {
	host, _, statuses, _ := newFaultTestHost(t, "Error: worker exited")
	host.Start()
	failed := waitForStatus(t, statuses, lifecycle.StateFailed)
	if failed.PluginFault == nil || len(failed.PluginFault.Plugins) != 3 {
		t.Fatalf("plugins = %+v", failed.PluginFault)
	}
	for _, plugin := range failed.PluginFault.Plugins {
		if plugin.Suspected {
			t.Fatalf("unnamed plugin marked suspected: %+v", plugin)
		}
	}
}

func TestDisableFaultPluginsDeselectsEveryThirdPartyBundle(t *testing.T) {
	host, _, statuses, profilePath := newFaultTestHost(t, "Error: worker exited")
	host.Start()
	waitForStatus(t, statuses, lifecycle.StateFailed)
	status, err := host.DisableFaultPlugins(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, plugin := range status.PluginFault.Plugins {
		if plugin.Enabled {
			t.Fatalf("plugin still enabled: %+v", plugin)
		}
	}
	manifest := readFaultProfile(t, profilePath)
	if !reflect.DeepEqual(manifest.DSH.Profile.Bundles, []string{"@deepseek-ai/dsh-web-app"}) {
		t.Fatalf("bundles = %v", manifest.DSH.Profile.Bundles)
	}
	if len(manifest.Dependencies) != 4 {
		t.Fatalf("disabling removed installed packages: %v", manifest.Dependencies)
	}
	if _, err := host.DisableFaultPlugin(context.Background(), "@acme/widget"); err == nil {
		t.Fatal("disabled an already disabled plugin")
	}
}

func TestFaultPluginChangesPublishUpdatedPluginList(t *testing.T) {
	tests := []struct {
		name string
		act  func(*Host) error
		want []lifecycle.FaultPlugin
	}{
		{
			name: "disable",
			act: func(host *Host) error {
				_, err := host.DisableFaultPlugin(context.Background(), "@acme/widget")
				return err
			},
			want: []lifecycle.FaultPlugin{
				{Package: "@acme/widget", Enabled: false, Suspected: true},
				{Package: "@acme/idle"},
				{Package: "@acme/other", Enabled: true},
			},
		},
		{
			name: "remove",
			act: func(host *Host) error {
				_, err := host.RemoveFaultPlugin(context.Background(), "@acme/widget")
				return err
			},
			want: []lifecycle.FaultPlugin{
				{Package: "@acme/idle"},
				{Package: "@acme/other", Enabled: true},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, _, statuses, _ := newFaultTestHost(t, "Error: dsh: failed to apply loader entry ws (@acme/widget/workspace): boom")
			defer host.ShutdownForApp()
			host.Start()
			initial := waitForStatus(t, statuses, lifecycle.StateFailed)
			if initial.PluginFault == nil {
				t.Fatal("failed startup did not publish the plugin list")
			}
			if err := test.act(host); err != nil {
				t.Fatal(err)
			}
			published := waitForPublishedPluginFault(t, statuses, test.want)
			if published.State != lifecycle.StateFailed {
				t.Fatalf("published plugin update in state %s, want Failed", published.State)
			}
		})
	}
}

func waitForPublishedPluginFault(t *testing.T, statuses <-chan lifecycle.Status, want []lifecycle.FaultPlugin) lifecycle.Status {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case status := <-statuses:
			if status.PluginFault != nil && reflect.DeepEqual(status.PluginFault.Plugins, want) {
				return status
			}
		case <-deadline.C:
			t.Fatalf("timed out waiting for published PluginFault %+v", want)
		}
	}
}

func TestReadyWorkerExitOffersProfilePlugins(t *testing.T) {
	supervisorAdapter := &readyThenExitSupervisor{stderr: "Error: dsh: failed to apply loader entry ws (@acme/widget/workspace): boom"}
	host, statuses, profilePath := newFaultTestHostWith(t, supervisorAdapter)
	host.Start()
	waitForStatus(t, statuses, lifecycle.StateReady)
	supervisorAdapter.worker.once.Do(func() { close(supervisorAdapter.worker.exited) })
	failed := waitForStatus(t, statuses, lifecycle.StateFailed)
	if failed.PluginFault == nil || len(failed.PluginFault.Plugins) != 3 || !failed.PluginFault.Plugins[0].Suspected || failed.PluginFault.Plugins[0].Package != "@acme/widget" {
		t.Fatalf("plugins = %+v", failed.PluginFault)
	}
	if _, err := host.DisableFaultPlugin(context.Background(), "@acme/widget"); err != nil {
		t.Fatalf("disable after a ready Worker exit: %v", err)
	}
	if bundles := readFaultProfile(t, profilePath).DSH.Profile.Bundles; slices.Contains(bundles, "@acme/widget") {
		t.Fatalf("widget still selected: %v", bundles)
	}
}

type faultProfile struct {
	Dependencies map[string]string `json:"dependencies"`
	DSH          struct {
		Profile struct {
			Bundles []string `json:"bundles"`
		} `json:"profile"`
	} `json:"dsh"`
}

func readFaultProfile(t *testing.T, profilePath string) faultProfile {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(profilePath, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest faultProfile
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func TestApplyBundleState(t *testing.T) {
	const name = "@deepseek-ai/dsh-plugin-example"
	tests := []struct {
		name          string
		bundles       []pluginManagerBundle
		wantDisabled  bool
		wantCanToggle bool
	}{
		{name: "not reported by DSH", bundles: nil},
		{name: "not installed", bundles: []pluginManagerBundle{{Name: name, Installed: false}}},
		{
			name:          "installed and readable",
			bundles:       []pluginManagerBundle{{Name: name, Installed: true, Enabled: true, Availability: "profile"}},
			wantCanToggle: true,
		},
		{
			name:         "declared but files missing",
			bundles:      []pluginManagerBundle{{Name: name, Installed: true, Enabled: false, Availability: "missing"}},
			wantDisabled: true,
		},
		{
			name:    "read-only",
			bundles: []pluginManagerBundle{{Name: name, Installed: true, Enabled: true, Availability: "profile", ReadOnlyReason: "managed"}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plugins := []dshmanager.PluginInfo{{Package: name, Disabled: false, CanToggle: false}}
			applyBundleState(plugins, test.bundles)
			if plugins[0].Disabled != test.wantDisabled || plugins[0].CanToggle != test.wantCanToggle {
				t.Fatalf("Disabled=%v CanToggle=%v, want Disabled=%v CanToggle=%v", plugins[0].Disabled, plugins[0].CanToggle, test.wantDisabled, test.wantCanToggle)
			}
		})
	}
}

func TestApplyBundleStateMarksIncompatible(t *testing.T) {
	const name = "@scope/pkg"
	plugins := []dshmanager.PluginInfo{{Package: name}}
	bundles := []pluginManagerBundle{{
		Name: name, Installed: true, Enabled: false, Availability: "profile",
		Error: &pluginManagerErr{
			Code: "incompatible-version",
			Incompatible: []struct {
				Name           string            `json:"name"`
				Version        string            `json:"version"`
				RuntimeVersion string            `json:"runtimeVersion"`
				Requirements   map[string]string `json:"requirements"`
			}{{
				Name: name, Version: "1.0.20", RuntimeVersion: "0.2.1-rc.2",
				Requirements: map[string]string{"dsh": "^0.3.0"},
			}},
		},
	}}
	applyBundleState(plugins, bundles)
	got := plugins[0].Incompatible
	if got == nil || got.Version != "1.0.20" || got.DSHVersion != "0.2.1-rc.2" || got.Requirements["dsh"] != "^0.3.0" {
		t.Fatalf("Incompatible = %#v, want DSH's version and requirement", got)
	}
	if plugins[0].CanToggle {
		t.Fatal("incompatible plugin must not be toggleable")
	}
}
