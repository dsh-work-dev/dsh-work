package dshmanager

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/local/dsh-work/internal/lifecycle"
)

type nodeCatalogFake struct {
	release NodeReleaseInfo
	calls   int
}

func (f *nodeCatalogFake) RefreshLatest(context.Context) (NodeReleaseInfo, error) {
	f.calls++
	return f.release, nil
}

type nodeInstallerFake struct {
	installation NodeInstallationInfo
	installCalls int
	removeCalls  int
	cancel       context.CancelFunc
}

type nodeResolverFake struct {
	selection NodeSelection
	resolved  ResolvedNode
}

type nodeRequiringRuntimeInstaller struct {
	path          string
	receivedNodes []NodeInstallationInfo
}

func (f *nodeRequiringRuntimeInstaller) Install(ctx context.Context, version string) (RuntimeInfo, error) {
	return f.InstallWithNodes(ctx, version, nil, nil)
}

func (*nodeRequiringRuntimeInstaller) RequiresNodeAcquisition(context.Context, []NodeInstallationInfo) (bool, error) {
	return true, nil
}

func (f *nodeRequiringRuntimeInstaller) InstallWithNodes(_ context.Context, version string, nodes []NodeInstallationInfo, _ RuntimeInstallObserver) (RuntimeInfo, error) {
	f.receivedNodes = cloneNodes(nodes)
	return RuntimeInfo{ID: "dsh-" + version, Version: version, Path: f.path, Source: RuntimeSourceManaged}, nil
}

func (f *nodeResolverFake) Resolve(_ context.Context, selection NodeSelection, _ []NodeInstallationInfo) (ResolvedNode, error) {
	f.selection = selection
	return f.resolved, nil
}

func (f *nodeInstallerFake) Install(context.Context, NodeReleaseInfo, RuntimeInstallObserver) (NodeInstallationInfo, error) {
	f.installCalls++
	if f.cancel != nil {
		f.cancel()
	}
	return f.installation, nil
}

func (f *nodeInstallerFake) Remove(context.Context, NodeInstallationInfo) error {
	f.removeCalls++
	return nil
}

func nodeFixture(t *testing.T) (NodeReleaseInfo, NodeInstallationInfo) {
	t.Helper()
	root := t.TempDir()
	nodePath := filepath.Join(root, "node.exe")
	npmPath := filepath.Join(root, "npm.cmd")
	for _, path := range []string{nodePath, npmPath} {
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	release := NodeReleaseInfo{
		Version: "v26.0.0", Platform: "windows", Architecture: "x64",
		Filename: "node-v26.0.0-win-x64.zip", SHA256: "abc123",
		Source: RuntimeArtifactSourceOfficial, ObservedAt: "2026-09-06T00:00:00Z",
	}
	installation := NodeInstallationInfo{
		ID: "node-v26.0.0-windows-x64", Version: release.Version,
		Platform: release.Platform, Architecture: release.Architecture,
		NodePath: nodePath, NPMPath: npmPath, Ownership: NodeOwnershipManaged,
		InstallSource: RuntimeArtifactSourceOfficial, SHA256: release.SHA256,
		Installed: true, Removable: true, Verified: true,
	}
	return release, installation
}

func TestManagerNodeCatalogRefreshIsExplicit(t *testing.T) {
	release, _ := nodeFixture(t)
	catalog := &nodeCatalogFake{release: release}
	manager, err := New(Config{StatePath: filepath.Join(t.TempDir(), "manager.json"), NodeCatalog: catalog})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if catalog.calls != 0 || snapshot.LatestNode != nil {
		t.Fatalf("Snapshot refreshed remote Node metadata: calls=%d latest=%#v", catalog.calls, snapshot.LatestNode)
	}
	snapshot, err = manager.RefreshLatestNode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if catalog.calls != 1 || snapshot.LatestNode == nil || snapshot.LatestNode.Version != release.Version {
		t.Fatalf("explicit refresh result: calls=%d latest=%#v", catalog.calls, snapshot.LatestNode)
	}
}

func TestSnapshotIncludesLocalSystemNodeObservationWithoutAcquisition(t *testing.T) {
	resolver := &nodeResolverFake{resolved: ResolvedNode{Version: "23.4.5", NodePath: `C:\Program Files\nodejs\node.exe`}}
	verifier := &recordingRuntimeVerifier{nodeCompatibilityErr: errors.New("incompatible Node")}
	manager, err := New(Config{StatePath: filepath.Join(t.TempDir(), "manager.json"), NodeResolver: resolver,
		MinimumDSHVersion: "0.3.0-rc.2", RuntimeVerifier: verifier})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.SystemNode == nil || !snapshot.SystemNode.Unsupported || snapshot.SystemNode.Version != "23.4.5" || snapshot.SystemNode.Selection.Kind != NodeSelectionSystem {
		t.Fatalf("system Node observation = %#v", snapshot.SystemNode)
	}
}

func TestManagerInstallsLatestNodeWithoutSwitchingRunContext(t *testing.T) {
	release, installation := nodeFixture(t)
	catalog := &nodeCatalogFake{release: release}
	installer := &nodeInstallerFake{installation: installation}
	manager, err := New(Config{
		StatePath: filepath.Join(t.TempDir(), "manager.json"), NodeCatalog: catalog, NodeInstaller: installer,
	})
	if err != nil {
		t.Fatal(err)
	}

	first, err := manager.InstallLatestNode(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.InstallLatestNode(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.calls != 2 || installer.installCalls != 2 {
		t.Fatalf("latest resolution/install calls = %d/%d", catalog.calls, installer.installCalls)
	}
	if len(second.Nodes) != 1 || second.Nodes[0].ID != installation.ID {
		t.Fatalf("idempotent Node catalog = %#v", second.Nodes)
	}
	if first.Configured != nil || first.Current != nil || first.KnownGood != nil {
		t.Fatalf("Node download switched Run context: %#v", first)
	}
}

func TestManagerCleansNewNodeWhenCancellationArrivesAfterInstall(t *testing.T) {
	release, installation := nodeFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	installer := &nodeInstallerFake{installation: installation, cancel: cancel}
	manager, err := New(Config{
		StatePath: filepath.Join(t.TempDir(), "manager.json"), NodeCatalog: &nodeCatalogFake{release: release}, NodeInstaller: installer,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.InstallLatestNode(ctx, nil); err == nil {
		t.Fatal("InstallLatestNode() error = nil")
	}
	if installer.removeCalls != 1 {
		t.Fatalf("candidate cleanup calls = %d, want 1", installer.removeCalls)
	}
	snapshot, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Nodes) != 0 {
		t.Fatalf("cancelled Node was registered: %#v", snapshot.Nodes)
	}
}

func TestManagerCleansNewNodeWhenCatalogPersistenceFails(t *testing.T) {
	release, installation := nodeFixture(t)
	installer := &nodeInstallerFake{installation: installation}
	manager, err := New(Config{
		StatePath: filepath.Join(t.TempDir(), "manager.json"), NodeCatalog: &nodeCatalogFake{release: release}, NodeInstaller: installer,
	})
	if err != nil {
		t.Fatal(err)
	}
	manager.store = failingStateStore{}
	if _, err := manager.InstallLatestNode(context.Background(), nil); err == nil {
		t.Fatal("InstallLatestNode() error = nil")
	}
	if installer.removeCalls != 1 {
		t.Fatalf("candidate cleanup calls = %d, want 1", installer.removeCalls)
	}
}

func TestExplicitDSHInstallAcquiresNodeOnlyWhenInstallerRequiresIt(t *testing.T) {
	release, installation := nodeFixture(t)
	root := t.TempDir()
	runtimePath := filepath.Join(root, "dsh.cmd")
	if err := os.WriteFile(runtimePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	nodeInstaller := &nodeInstallerFake{installation: installation}
	runtimeInstaller := &nodeRequiringRuntimeInstaller{path: runtimePath}
	manager, err := New(Config{
		StatePath:        filepath.Join(root, "manager.json"),
		DSHReleases:      []DSHReleaseInfo{{Version: "2.4.6", Source: RuntimeArtifactSourceOfficial, ObservedAt: "2026-09-06T00:00:00Z"}},
		RuntimeInstaller: runtimeInstaller, NodeCatalog: &nodeCatalogFake{release: release}, NodeInstaller: nodeInstaller,
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := manager.InstallRuntimeWithProgress(context.Background(), "2.4.6", nil)
	if err != nil {
		t.Fatal(err)
	}
	if nodeInstaller.installCalls != 1 || len(runtimeInstaller.receivedNodes) != 1 || runtimeInstaller.receivedNodes[0].ID != installation.ID {
		t.Fatalf("Node acquisition handoff: calls=%d nodes=%#v", nodeInstaller.installCalls, runtimeInstaller.receivedNodes)
	}
	if len(snapshot.Nodes) != 1 || len(snapshot.Runtimes) != 1 || snapshot.Configured != nil {
		t.Fatalf("independent installation snapshot = %#v", snapshot)
	}
}

func TestManagerRemovesOnlyManagedRemovableNode(t *testing.T) {
	_, installation := nodeFixture(t)
	installer := &nodeInstallerFake{installation: installation}
	manager, err := New(Config{
		StatePath: filepath.Join(t.TempDir(), "manager.json"), Nodes: []NodeInstallationInfo{installation}, NodeInstaller: installer,
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := manager.RemoveNode(context.Background(), installation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if installer.removeCalls != 1 || len(snapshot.Nodes) != 0 {
		t.Fatalf("remove result: calls=%d nodes=%#v", installer.removeCalls, snapshot.Nodes)
	}
}

func TestManagerResolveLaunchCarriesCompleteManagedNodeSelection(t *testing.T) {
	_, installation := nodeFixture(t)
	root := t.TempDir()
	runtimePath := filepath.Join(root, "dsh.cmd")
	profileRoot := filepath.Join(root, "dsh", "profiles", "web")
	if err := os.MkdirAll(profileRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtimePath, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	selection := NodeSelection{Kind: NodeSelectionManaged, InstallationID: installation.ID}
	resolver := &nodeResolverFake{resolved: ResolvedNode{
		Version: installation.Version, NodePath: installation.NodePath, NPMPath: installation.NPMPath,
		ChildEnvironment: map[string]string{"PATH": filepath.Dir(installation.NodePath)},
	}}
	manager, err := New(Config{
		StatePath: filepath.Join(root, "manager.json"), Nodes: []NodeInstallationInfo{installation}, NodeResolver: resolver,
		Runtimes:        []RuntimeInfo{{ID: "dsh-test", Version: "1.2.3", Path: runtimePath}},
		DataDirectories: []DataDirectoryInfo{{ID: "dsh-work", Name: "dsh-work", Path: filepath.Join(root, "dsh"), Ownership: DataDirectoryOwnershipDSHWork}},
		ProfileCatalog:  testProfileCatalog{definitions: []ProfileDefinition{{Name: "web", Kind: ProfileKindBuiltIn}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := manager.ResolveLaunch(context.Background(), LaunchRequest{
		RuntimeID: "dsh-test", Node: selection, Profile: ProfileRef{DataDirectoryID: "dsh-work", Name: "web"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Target.Node != selection || resolved.Node.Selection != selection || resolver.selection != selection {
		t.Fatalf("resolved Node selection = target %#v node %#v resolver %#v", resolved.Target.Node, resolved.Node.Selection, resolver.selection)
	}
	if resolved.Node.ChildEnvironment["PATH"] != filepath.Dir(installation.NodePath) {
		t.Fatalf("resolved child environment = %#v", resolved.Node.ChildEnvironment)
	}
}

type removingRuntimeInstaller struct {
	removed []string
	err     error
}

func (i *removingRuntimeInstaller) Install(context.Context, string) (RuntimeInfo, error) {
	return RuntimeInfo{}, errors.New("not used")
}

func (i *removingRuntimeInstaller) Remove(_ context.Context, runtime RuntimeInfo) error {
	if i.err != nil {
		return i.err
	}
	i.removed = append(i.removed, runtime.ID)
	return nil
}

func newRemovableRuntimeManager(t *testing.T, installer RuntimeInstaller) *Manager {
	t.Helper()
	manager := newTestManager(t)
	manager.config.RuntimeInstaller = installer
	if _, err := manager.RegisterRuntime(context.Background(), RuntimeInfo{
		ID: "dsh-9.9.9", Version: "9.9.9", Path: filepath.Join(t.TempDir(), "dsh.cmd"), Source: RuntimeSourceManaged,
	}); err != nil {
		t.Fatal(err)
	}
	return manager
}

func TestRemoveRuntimeDeletesManagedInstallation(t *testing.T) {
	installer := &removingRuntimeInstaller{}
	manager := newRemovableRuntimeManager(t, installer)
	snapshot, err := manager.RemoveRuntime(context.Background(), "dsh-9.9.9")
	if err != nil {
		t.Fatal(err)
	}
	if len(installer.removed) != 1 || installer.removed[0] != "dsh-9.9.9" {
		t.Fatalf("installation removals = %#v", installer.removed)
	}
	if _, exists := findRuntime(snapshot.Runtimes, "dsh-9.9.9"); exists {
		t.Fatalf("runtime still listed: %#v", snapshot.Runtimes)
	}
}

func TestRemoveRuntimeKeepsCatalogWhenInstallationRemovalFails(t *testing.T) {
	installer := &removingRuntimeInstaller{err: errors.New("file in use")}
	manager := newRemovableRuntimeManager(t, installer)
	if _, err := manager.RemoveRuntime(context.Background(), "dsh-9.9.9"); err == nil {
		t.Fatal("RemoveRuntime() error = nil, want removal failure")
	}
	snapshot, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := findRuntime(snapshot.Runtimes, "dsh-9.9.9"); !exists {
		t.Fatalf("failed removal dropped runtime: %#v", snapshot.Runtimes)
	}
}

func TestStartupDoesNotSubstituteUnverifiedEnvironment(t *testing.T) {
	for _, component := range []string{"runtime", "node"} {
		t.Run(component, func(t *testing.T) {
			m := newTestManager(t)
			target := *m.configured
			if component == "runtime" {
				target.RuntimeID = "removed-runtime"
			} else {
				target.Node = NodeSelection{Kind: NodeSelectionManaged, InstallationID: "removed-node"}
			}
			req := LaunchRequest{RuntimeID: target.RuntimeID, Node: target.Node, Profile: target.Profile}
			if _, err := m.ResolveLaunch(context.Background(), req); err == nil {
				t.Fatal("explicit selection unexpectedly changed")
			}
			if _, err := m.ResolveStartupLaunch(context.Background(), req); err == nil {
				t.Fatal("startup substituted an unverified environment")
			}
		})
	}
}

func TestManagerPersistsOnlyRuntimeDataDirectoryAndProfile(t *testing.T) {
	root := t.TempDir()
	dataDirectory := filepath.Join(root, "dsh-data")
	if err := os.MkdirAll(filepath.Join(dataDirectory, "profiles", "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	runtimePath := filepath.Join(root, "dsh.cmd")
	if err := os.WriteFile(runtimePath, []byte("test runtime"), 0o600); err != nil {
		t.Fatal(err)
	}

	manager, err := New(Config{
		StatePath: filepath.Join(root, "manager.json"),
		DataDirectories: []DataDirectoryInfo{{
			ID: "dsh-work", Name: "dsh-work managed", Path: dataDirectory, Ownership: DataDirectoryOwnershipDSHWork,
		}},
		Runtimes: []RuntimeInfo{{
			ID: "dsh-test", Version: "0.1.2-alpha.3", Path: runtimePath,
		}},
		DefaultRunContext: RunContext{
			RuntimeID: "dsh-test",
			Profile:   ProfileRef{DataDirectoryID: "dsh-work", Name: "web"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	target := RunContext{
		RuntimeID: "dsh-test",
		Node:      NodeSelection{Kind: NodeSelectionSystem},
		Profile:   ProfileRef{DataDirectoryID: "dsh-work", Name: "web"},
	}
	if _, err := manager.SetConfigured(context.Background(), target); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(root, "manager.json"))
	if err != nil {
		t.Fatal(err)
	}
	contents := string(data)
	if strings.Contains(contents, "workspace") {
		t.Fatalf("persisted launch target contains workspace state: %s", contents)
	}
	if !strings.Contains(contents, "dataDirectoryId") || !strings.Contains(contents, "dataDirectories") || !strings.Contains(contents, `"version": "0.1.2-alpha.3"`) {
		t.Fatalf("persisted launch target does not contain the new data-directory shape: %s", contents)
	}
	var persisted map[string]json.RawMessage
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatalf("persisted launch target is invalid JSON: %v", err)
	}
	if _, exists := persisted["version"]; exists {
		t.Fatalf("persisted launch target contains a state version: %s", contents)
	}

	snapshot, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Configured == nil || *snapshot.Configured != target {
		t.Fatalf("configured Run context = %#v, want %#v", snapshot.Configured, target)
	}
}

func TestFileStateStoreReadsSelectionWithoutStateVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager.json")
	contents := `{"dataDirectories":[{"id":"dsh-work","name":"dsh-work","path":"C:/dsh-work","ownership":"dsh-work","futureDirectoryField":true}],"runtimes":[],"configured":{"runtimeId":"dsh-test","profile":{"dataDirectoryId":"dsh-work","name":"web"},"futureContextField":{"anything":"goes"}},"futureTopLevelField":[1,2,3]}`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	state, err := (FileStateStore{}).Load(context.Background(), path)
	if err != nil {
		t.Fatalf("Load() error = %v, want compatible state", err)
	}
	if state == nil || state.Configured == nil || state.Configured.Node.Kind != NodeSelectionSystem {
		t.Fatalf("loaded state = %#v, want selection and system Node default", state)
	}
}

func TestFileStateStoreReadsForwardStateFieldsNeededByTheCurrentCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager.json")
	contents := `{"dataDirectories":[{"id":"dsh-work","name":"dsh-work","path":"C:/dsh-work","ownership":"dsh-work"}],"runtimes":[{"id":"dsh-test","version":"0.1.2-alpha.3","path":"C:/dsh.cmd","source":"development-fixture","toolchain":"none","installSource":"none","installed":true,"removable":false}],"nodes":[],"dshReleases":[],"pluginProvenance":[],"configured":{"runtimeId":"dsh-test","node":{"kind":"system"},"profile":{"dataDirectoryId":"dsh-work","name":"web"}}}`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	state, err := (FileStateStore{}).Load(context.Background(), path)
	if err != nil {
		t.Fatalf("Load() error = %v, want current catalog fields to be readable", err)
	}
	if state == nil || len(state.Runtimes) != 1 || state.Runtimes[0].ID != "dsh-test" || state.Configured == nil || state.Configured.Node.Kind != NodeSelectionSystem {
		t.Fatalf("loaded state = %#v, want runtime and configured selection", state)
	}
}

func TestFileStateStoreRejectsAProfileWithoutDataDirectoryIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager.json")
	if err := os.WriteFile(path, []byte(`{"configured":{"runtimeId":"dsh-test","profile":{"name":"web"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := (FileStateStore{}).Load(context.Background(), path)
	if err == nil {
		t.Fatal("Load() error = nil, want malformed target rejection")
	}
	var failure lifecycle.Failure
	if !errors.As(err, &failure) || failure.Code != lifecycle.ErrorManagerStateInvalid {
		t.Fatalf("Load() error = %v, want manager state invalid", err)
	}
}

func TestFileStateStoreRejectsAConfiguredRuntimeWithoutRequiredIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager.json")
	if err := os.WriteFile(path, []byte(`{"runtimes":[{"id":"dsh-test"}],"configured":{"runtimeId":"dsh-test","node":{"kind":"system"},"profile":{"dataDirectoryId":"dsh-work","name":"web"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := (FileStateStore{}).Load(context.Background(), path)
	if err == nil {
		t.Fatal("Load() error = nil, want malformed runtime rejection")
	}
	var failure lifecycle.Failure
	if !errors.As(err, &failure) || failure.Code != lifecycle.ErrorManagerStateInvalid {
		t.Fatalf("Load() error = %v, want manager state invalid", err)
	}
}

func TestFileStateStoreIgnoresUnknownStateFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager.json")
	if err := os.WriteFile(path, []byte(`{"version":4,"dataDirectories":[],"workspace":"project","future":{"state":"ignored"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	state, err := (FileStateStore{}).Load(context.Background(), path)
	if err != nil {
		t.Fatalf("Load() error = %v, want unknown fields to be ignored", err)
	}
	if state == nil {
		t.Fatalf("loaded state = %#v, want readable state", state)
	}
}

func TestFileThemeReaderReadsDshYamlPreference(t *testing.T) {
	home := t.TempDir()
	settings := []byte("ui-theme:\n  preference: dark\n  fontSize: 14\n")
	if err := os.WriteFile(filepath.Join(home, "settings.yaml"), settings, 0o600); err != nil {
		t.Fatal(err)
	}

	preference, err := (FileThemeReader{}).Read(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	if preference != ThemePreferenceDark {
		t.Fatalf("preference = %q, want %q", preference, ThemePreferenceDark)
	}
}

func TestFileThemeReaderAcceptsDshJsonSettings(t *testing.T) {
	home := t.TempDir()
	data, err := json.Marshal(map[string]any{
		"ui-theme": map[string]any{"preference": "light", "fontSize": 14},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}

	preference, err := (FileThemeReader{}).Read(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	if preference != ThemePreferenceLight {
		t.Fatalf("preference = %q, want %q", preference, ThemePreferenceLight)
	}
}

func TestFileThemeReaderDefaultsToSystem(t *testing.T) {
	preference, err := (FileThemeReader{}).Read(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if preference != ThemePreferenceSystem {
		t.Fatalf("preference = %q, want %q", preference, ThemePreferenceSystem)
	}
}

func TestManagerThemeReReadsTheSelectedDataDirectory(t *testing.T) {
	root := t.TempDir()
	homePath := filepath.Join(root, "dsh-home")
	if err := os.MkdirAll(filepath.Join(homePath, "profiles", "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(homePath, "settings.yaml"), []byte("ui-theme:\n  preference: dark\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimePath := filepath.Join(root, "dsh.cmd")
	if err := os.WriteFile(runtimePath, []byte("test runtime"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{
		StatePath:       filepath.Join(root, "manager.json"),
		DataDirectories: []DataDirectoryInfo{{ID: "dsh-work", Name: "dsh-work", Path: homePath, Ownership: DataDirectoryOwnershipDSHWork}},
		Runtimes:        []RuntimeInfo{{ID: "dsh-test", Version: "0.1.2-alpha.3", Path: runtimePath}},
		DefaultRunContext: RunContext{
			RuntimeID: "dsh-test",
			Profile:   ProfileRef{DataDirectoryID: "dsh-work", Name: "web"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	preference, err := manager.Theme(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if preference != ThemePreferenceDark {
		t.Fatalf("preference = %q, want %q", preference, ThemePreferenceDark)
	}
	if err := os.WriteFile(filepath.Join(homePath, "settings.yaml"), []byte("ui-theme:\n  preference: light\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	preference, err = manager.Theme(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if preference != ThemePreferenceLight {
		t.Fatalf("updated preference = %q, want %q", preference, ThemePreferenceLight)
	}
}
