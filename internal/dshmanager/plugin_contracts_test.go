package dshmanager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/local/dsh-work/internal/lifecycle"
)

func TestApplyPluginListJSONReadsPnpmArray(t *testing.T) {
	plugins := []PluginInfo{{Package: "billion-context"}}
	applyPluginListJSON(plugins, `[{"name":"dsh-profile-web","private":true,"dependencies":{"billion-context":{"from":"billion-context","version":"0.1.199","resolved":"https://registry.npmjs.org/billion-context/-/billion-context-0.1.199.tgz"}}}]`)
	if plugins[0].Version != "0.1.199" || plugins[0].CurrentVersion != "0.1.199" {
		t.Fatalf("array version = (%q, %q), want 0.1.199", plugins[0].Version, plugins[0].CurrentVersion)
	}

	single := []PluginInfo{{Package: "x"}}
	applyPluginListJSON(single, `{"dependencies":{"x":{"version":"1.2.3"}}}`)
	if single[0].Version != "1.2.3" {
		t.Fatalf("single-object version = %q, want 1.2.3", single[0].Version)
	}
}

const incompatibleRefusal = "dsh: to accept the risk, run: dsh plugin --profile web allow-version @scope/pkg@1.0.20 --dsh-version 0.2.1-rc.2 --accept-risk"

func TestParseIncompatiblePlugins(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   []IncompatiblePluginVersion
	}{
		{
			name:   "scoped package",
			output: incompatibleRefusal,
			want:   []IncompatiblePluginVersion{{Name: "@scope/pkg", Version: "1.0.20", DSHVersion: "0.2.1-rc.2"}},
		},
		{
			name:   "unscoped package",
			output: "dsh: to accept the risk, run: dsh plugin --profile web allow-version package@2.3.4 --dsh-version 0.2.1-rc.2 --accept-risk",
			want:   []IncompatiblePluginVersion{{Name: "package", Version: "2.3.4", DSHVersion: "0.2.1-rc.2"}},
		},
		{
			name:   "duplicate lines",
			output: incompatibleRefusal + "\n" + incompatibleRefusal,
			want:   []IncompatiblePluginVersion{{Name: "@scope/pkg", Version: "1.0.20", DSHVersion: "0.2.1-rc.2"}},
		},
		{name: "no match", output: "plugin failed", want: nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := parseIncompatiblePlugins(test.output); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("parseIncompatiblePlugins() = %#v, want %#v", got, test.want)
			}
		})
	}
}

type incompatibleCommandRunner struct {
	calls          [][]string
	updateFailures int
}

func (r *incompatibleCommandRunner) Run(_ context.Context, _ string, args []string, _ map[string]string, _ string) (CommandResult, error) {
	r.calls = append(r.calls, append([]string(nil), args...))
	if strings.Contains(strings.Join(args, " "), "allow-version") {
		return CommandResult{}, nil
	}
	if strings.Contains(strings.Join(args, " "), " update ") && r.updateFailures > 0 {
		r.updateFailures--
		return CommandResult{Stderr: incompatibleRefusal}, errors.New("exit status 1")
	}
	return CommandResult{}, nil
}

func newIncompatiblePluginTestManager(t *testing.T, runner CommandRunner) (*Manager, PluginTarget) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "dsh-home")
	profile := filepath.Join(home, "profiles", "web")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "package.json"), []byte(`{"dependencies":{"@scope/pkg":"1.0.20"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimePath := filepath.Join(root, "dsh.cmd")
	if err := os.WriteFile(runtimePath, []byte("test runtime"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Config{
		StatePath:       filepath.Join(root, "manager.json"),
		DataDirectories: []DataDirectoryInfo{{ID: "home", Name: "test", Path: home, Ownership: DataDirectoryOwnershipDSHWork}},
		Runtimes:        []RuntimeInfo{{ID: "dsh-test", Version: "0.2.1-rc.2", Path: runtimePath}},
		CommandRunner:   runner,
		PluginCommands:  testPluginCommands{},
		DefaultRunContext: RunContext{
			RuntimeID: "dsh-test",
			Profile:   ProfileRef{DataDirectoryID: "home", Name: "web"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	current := RunContext{RuntimeID: "dsh-test", Profile: ProfileRef{DataDirectoryID: "home", Name: "web"}}
	if _, err := manager.CommitCurrent(context.Background(), &current); err != nil {
		t.Fatal(err)
	}
	return manager, PluginTarget{Profile: current.Profile}
}

func TestRunPluginCommandReportsIncompatible(t *testing.T) {
	runner := &incompatibleCommandRunner{updateFailures: 1}
	manager, target := newIncompatiblePluginTestManager(t, runner)
	_, err := manager.runPluginCommand(context.Background(), target, "@scope/pkg@1.0.20", "update")
	assertFailureCode(t, err, lifecycle.ErrorPluginIncompatible)
	if len(runner.calls) != 1 || strings.Contains(strings.Join(runner.calls[0], " "), "allow-version") {
		t.Fatalf("runner calls = %#v, want one update and no allow-version", runner.calls)
	}
}

func TestRunPluginCommandAllowsIncompatibleWhenAccepted(t *testing.T) {
	runner := &incompatibleCommandRunner{updateFailures: 1}
	manager, target := newIncompatiblePluginTestManager(t, runner)
	result, err := manager.runPluginCommand(WithAcceptIncompatible(context.Background()), target, "@scope/pkg@1.0.20", "update")
	if err != nil {
		t.Fatal(err)
	}
	if result.Profile.Name != "web" {
		t.Fatalf("result profile = %q, want web", result.Profile.Name)
	}
	want := [][]string{
		{"plugin", "--profile", "web", "update", "@scope/pkg@1.0.20", "--registry", defaultPluginOfficialRegistry},
		{"plugin", "--profile", "web", "allow-version", "@scope/pkg@1.0.20", "--dsh-version", "0.2.1-rc.2", "--accept-risk"},
		{"plugin", "--profile", "web", "update", "@scope/pkg@1.0.20", "--registry", defaultPluginOfficialRegistry},
	}
	if !reflect.DeepEqual(runner.calls, want) {
		t.Fatalf("runner calls = %#v, want %#v", runner.calls, want)
	}
}

type nodeCheckingPluginRunner struct {
	t         *testing.T
	path      string
	home      string
	calls     int
	failFirst bool
}

func (r *nodeCheckingPluginRunner) Run(_ context.Context, _ string, args []string, env map[string]string, _ string) (CommandResult, error) {
	r.calls++
	if env["PATH"] != r.path || env["DSH_HOME"] != r.home {
		r.t.Errorf("plugin command %v environment = %v; want selected Node PATH %q and home %q", args, env, r.path, r.home)
	}
	if r.failFirst && r.calls == 1 {
		return CommandResult{}, errors.New("ECONNRESET")
	}
	return CommandResult{}, nil
}

func TestPluginOperationsUseCurrentNode(t *testing.T) {
	for _, operation := range []string{"add", "update", "remove", "local", "private", "list", "mirror", "unavailable"} {
		t.Run(operation, func(t *testing.T) {
			_, node := nodeFixture(t)
			root := t.TempDir()
			home := filepath.Join(root, "home")
			profilePath := filepath.Join(home, "profiles", "alpha")
			if err := os.MkdirAll(profilePath, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(profilePath, "package.json"), []byte(`{"dependencies":{"example":"1.0.0"}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if operation == "private" {
				if err := os.WriteFile(filepath.Join(profilePath, ".npmrc"), []byte("registry=https://private.example/\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			runtimePath := filepath.Join(root, "dsh.cmd")
			if err := os.WriteFile(runtimePath, []byte("fixture"), 0o600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Dir(node.NodePath)
			runner := &nodeCheckingPluginRunner{t: t, path: path, home: home, failFirst: operation == "mirror"}
			verifier := &recordingRuntimeVerifier{}
			manager, err := New(Config{
				StatePath: filepath.Join(root, "manager.json"), Nodes: []NodeInstallationInfo{node},
				NodeResolver:    &nodeResolverFake{resolved: ResolvedNode{ChildEnvironment: map[string]string{"PATH": path}}},
				Runtimes:        []RuntimeInfo{{ID: "dsh", Version: "1.2.3", Path: runtimePath, ToolchainPath: filepath.Join(root, "old-node")}},
				DataDirectories: []DataDirectoryInfo{{ID: "home", Path: home, Ownership: DataDirectoryOwnershipDSHWork}},
				RuntimeVerifier: verifier, CommandRunner: runner, PluginCommands: testPluginCommands{},
			})
			if err != nil {
				t.Fatal(err)
			}
			current := RunContext{RuntimeID: "dsh", Node: NodeSelection{Kind: NodeSelectionManaged, InstallationID: node.ID}, Profile: ProfileRef{DataDirectoryID: "home", Name: "alpha"}}
			if _, err := manager.CommitCurrent(context.Background(), &current); err != nil {
				t.Fatal(err)
			}
			target := PluginTarget{Profile: current.Profile}
			if operation == "unavailable" {
				manager.config.NodeResolver = nil
				if err := os.Remove(node.NodePath); err != nil {
					t.Fatal(err)
				}
			}
			switch operation {
			case "list":
				_, err = manager.ListPlugins(context.Background(), PluginListRequest{Target: target})
			case "remove":
				_, err = manager.RemovePlugin(context.Background(), PluginRemoveRequest{Target: target, Package: "example"})
			case "update":
				_, err = manager.UpgradePlugin(context.Background(), PluginUpgradeRequest{Target: target, Package: "example"})
			default:
				pkg := "example"
				if operation == "local" {
					pkg = "file:./plugin"
				}
				_, err = manager.InstallPlugin(context.Background(), PluginInstallRequest{Target: target, Package: pkg})
			}
			if operation == "unavailable" {
				assertFailureCode(t, err, lifecycle.ErrorRuntimeInstallUnavailable)
				if runner.calls != 0 {
					t.Fatal("plugin mutation ran with unavailable selected Node")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if operation == "mirror" && runner.calls != 2 {
				t.Fatalf("mirror command count = %d", runner.calls)
			}
			if runner.calls == 0 {
				t.Fatal("no plugin command executed")
			}
			if verifier.env["PATH"] != path {
				t.Errorf("runtime verified with PATH %q, want %q", verifier.env["PATH"], path)
			}
		})
	}
}

// The layer patches mirror DSH's shape: an insert list introduces rows, and
// later id-targeted rows override them. Row names are package names.
const basePatch = `# base
- insert:
    - id: web-search-deepseek
      name: '@deepseek-ai/dsh-web-search-deepseek'
      config:
        apiKeyEnv: DEEPSEEK_API_KEY
    - id: tool-bash
      name: '@deepseek-ai/dsh-bash-sandbox'
    - id: plugin-manager
      name: '@deepseek-ai/dsh-plugin-manager'
      disabled: !!js "!ctx.get('profileContext')"
`

const appPatch = `- id: tool-bash
  disabled: true
- insert:
    - id: workspace
      name: '@deepseek-ai/dsh-api-workspace-controller'
`

const userPatchDefault = `# Your patch layer for this dsh profile.
[]
`

func writeLayer(t *testing.T, root, name, patch string) {
	t.Helper()
	dir := filepath.Join(append([]string{root, "node_modules"}, strings.Split(name, "/")...)...)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"` + name + `","dsh":{"bundle":{"patch":"./cordis.patch.yml"}}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cordis.patch.yml"), []byte(patch), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newLoaderTestProfile(t *testing.T) (ResolvedLaunch, string) {
	t.Helper()
	root := t.TempDir()
	profilePath := filepath.Join(root, "dsh-home", "profiles", "web")
	if err := os.MkdirAll(profilePath, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "dependencies": {"@acme/widget": "1.0.0"},
  "dsh": {"profile": {"bundles": ["@deepseek-ai/dsh-base", "@deepseek-ai/dsh-web-app", "@acme/widget"]}}
}
`
	if err := os.WriteFile(filepath.Join(profilePath, "package.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	launch := ResolvedLaunch{Runtime: RuntimeInfo{Path: filepath.Join(root, "dsh.cmd")}}
	runtimeRoot := filepath.Dir(launch.Runtime.Path)
	writeLayer(t, runtimeRoot, "@deepseek-ai/dsh-base", basePatch)
	writeLayer(t, runtimeRoot, "@deepseek-ai/dsh-web-app", appPatch)
	// A third-party layer may override an official row too.
	writeLayer(t, profilePath, "@acme/widget", "- id: workspace\n  disabled: true\n")
	if err := os.WriteFile(filepath.Join(profilePath, "cordis.patch.yml"), []byte(userPatchDefault), 0o600); err != nil {
		t.Fatal(err)
	}
	return launch, profilePath
}

func loaderEntry(t *testing.T, layers []LoaderLayer, id string) LoaderEntry {
	t.Helper()
	for _, layer := range layers {
		for _, entry := range layer.Entries {
			if entry.ID == id {
				return entry
			}
		}
	}
	t.Fatalf("loader entry %s is missing from %#v", id, layers)
	return LoaderEntry{}
}

func TestOfficialLoaderEntriesAreGroupedByTheLayerThatInsertsThem(t *testing.T) {
	launch, profilePath := newLoaderTestProfile(t)
	layers, err := officialLoaderLayers(profilePath, launch.Runtime, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(layers) != 2 || layers[0].Package != "@deepseek-ai/dsh-base" || layers[1].Package != "@deepseek-ai/dsh-web-app" {
		t.Fatalf("layers = %#v", layers)
	}
	if got := len(layers[0].Entries); got != 3 {
		t.Fatalf("base entries = %d", got)
	}
	search := loaderEntry(t, layers, "web-search-deepseek")
	if search.Package != "@deepseek-ai/dsh-web-search-deepseek" || search.DefaultDisabled || search.Disabled || search.Conditional || search.UserModified {
		t.Fatalf("web search = %#v", search)
	}
	// A later layer's override decides the default, not the inserting layer.
	if bash := loaderEntry(t, layers, "tool-bash"); !bash.DefaultDisabled || bash.UserModified {
		t.Fatalf("tool-bash = %#v", bash)
	}
	if manager := loaderEntry(t, layers, "plugin-manager"); manager.DefaultDisabled || !manager.Conditional || manager.UserModified {
		t.Fatalf("plugin-manager = %#v", manager)
	}
	if workspace := loaderEntry(t, layers, "workspace"); !workspace.DefaultDisabled || workspace.UserModified {
		t.Fatalf("third-party override was ignored: %#v", workspace)
	}
}

func TestOfficialLoaderEntriesIdentifyOnlyProfileOverrides(t *testing.T) {
	launch, profilePath := newLoaderTestProfile(t)
	patch := `- id: web-search-deepseek
  disabled: true
- id: tool-bash
  disabled: false
- id: plugin-manager
  config:
    custom: true
- id: workspace
`
	if err := os.WriteFile(filepath.Join(profilePath, userPatchName), []byte(patch), 0o600); err != nil {
		t.Fatal(err)
	}
	layers, err := officialLoaderLayers(profilePath, launch.Runtime, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"web-search-deepseek", "tool-bash", "plugin-manager"} {
		if entry := loaderEntry(t, layers, id); !entry.UserModified {
			t.Fatalf("explicit override not marked: %#v", entry)
		}
	}
	if entry := loaderEntry(t, layers, "workspace"); entry.UserModified {
		t.Fatalf("ID-only selector counted as modification: %#v", entry)
	}
	// Match shell defaults from their provider rather than marking its automatic
	// edits as user changes. Other fields on the same entry must still count.
	defaults := "- id: web-search-deepseek\n  disabled: true\n- id: tool-bash\n  disabled: true\n- id: plugin-manager\n  disabled: false\n"
	layers, err = officialLoaderLayers(profilePath, launch.Runtime, defaults)
	if err != nil {
		t.Fatal(err)
	}
	if entry := loaderEntry(t, layers, "web-search-deepseek"); entry.UserModified {
		t.Fatalf("shell default counted as modification: %#v", entry)
	}
	if entry := loaderEntry(t, layers, "tool-bash"); !entry.UserModified {
		t.Fatalf("override of shell default not marked: %#v", entry)
	}
	if entry := loaderEntry(t, layers, "plugin-manager"); !entry.UserModified {
		t.Fatalf("custom configuration not marked: %#v", entry)
	}
	// DSH removes simple enablement overrides on restoring the bundle default.
	if err := os.WriteFile(filepath.Join(profilePath, userPatchName), []byte("[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	layers, err = officialLoaderLayers(profilePath, launch.Runtime, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, layer := range layers {
		for _, entry := range layer.Entries {
			if entry.UserModified {
				t.Fatalf("restored entry still modified: %#v", entry)
			}
		}
	}
}

func TestProfileEntryOverrideDistinguishesManagedSearchDefaults(t *testing.T) {
	defaults, err := parsePatchSequence([]byte("- id: web\n  config: {searchProvider: deepseek-search-api, fetchProvider: http}\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		config   string
		modified bool
	}{
		{"{fetchProvider: http, searchProvider: deepseek-search-api}", false},
		{"{fetchProvider: http, searchProvider: deepseek-official}", true},
		{"{fetchProvider: http, searchProvider: !!js deepseek-search-api}", true},
		{"{searchProvider: deepseek-search-api}", true},
	} {
		patch, err := parsePatchSequence([]byte("- id: web\n  config: " + tc.config + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, modified := profileEntryOverride(patch, defaults, "web", "@deepseek-ai/dsh-web"); modified != tc.modified {
			t.Errorf("config %s: modified = %v, want %v", tc.config, modified, tc.modified)
		}
	}
}

func TestProfileEntryOverrideUsesLastValueAndModuleQualifier(t *testing.T) {
	patch, err := parsePatchSequence([]byte(`- id: x
  disabled: true
- id: x
  disabled: false
- id: x
  name: other-module
  disabled: true
`))
	if err != nil {
		t.Fatal(err)
	}
	defaults, _ := parsePatchSequence(nil)
	disabled, modified := profileEntryOverride(patch, defaults, "x", "module")
	if disabled || !modified {
		t.Fatalf("disabled=%v modified=%v", disabled, modified)
	}
}

func TestOfficialLoaderEntriesReadBundlePatchArraysInOrder(t *testing.T) {
	launch, profilePath := newLoaderTestProfile(t)
	bundleDir := filepath.Join(filepath.Dir(launch.Runtime.Path), "node_modules", "@deepseek-ai", "dsh-web-app")
	manifest := `{"dsh":{"bundle":{"patch":["./cordis.patch.yml","./preset.patch.yml"]}}}`
	if err := os.WriteFile(filepath.Join(bundleDir, "package.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "preset.patch.yml"), []byte("- id: tool-bash\n  disabled: false\n- insert:\n    - id: preset\n      name: '@deepseek-ai/dsh-agent-preset'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	layers, err := officialLoaderLayers(profilePath, launch.Runtime, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(layers) != 2 || len(layers[1].Entries) != 2 {
		t.Fatalf("bundle patches did not compose into one layer: %#v", layers)
	}
	if entry := loaderEntry(t, layers, "tool-bash"); entry.DefaultDisabled {
		t.Fatalf("later patch override was ignored: %#v", entry)
	}
	loaderEntry(t, layers, "preset")
}
