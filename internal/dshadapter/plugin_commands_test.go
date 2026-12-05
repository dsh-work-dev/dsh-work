package dshadapter

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPluginCommandsBuildProfileScopedDSHArguments(t *testing.T) {
	commands := NewPluginCommands()

	install, err := commands.Install("coding", "@example/plugin@1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := joinArgs(install), "plugin --profile coding add @example/plugin@1.2.3"; got != want {
		t.Fatalf("install args = %q, want %q", got, want)
	}

	remove, err := commands.Remove("coding", "@example/plugin")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := joinArgs(remove), "plugin --profile coding remove @example/plugin"; got != want {
		t.Fatalf("remove args = %q, want %q", got, want)
	}
	list, err := commands.List("coding")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := joinArgs(list), "plugin --profile coding list --depth 0 --json"; got != want {
		t.Fatalf("list args = %q", got)
	}
	// pnpm outdated rejects --registry; the Host passes the registry by environment.
	outdated, err := commands.Outdated("coding")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := joinArgs(outdated), "plugin --profile coding outdated --format json"; got != want {
		t.Fatalf("outdated args = %q", got)
	}
	update, err := commands.Update("coding", "@example/plugin", "https://registry.npmmirror.com/")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := joinArgs(update), "plugin --profile coding update @example/plugin --latest --registry https://registry.npmmirror.com/"; got != want {
		t.Fatalf("update args = %q", got)
	}
}

func TestPluginCommandsRejectUnsafeOrAmbiguousArguments(t *testing.T) {
	commands := NewPluginCommands()
	for _, test := range []struct {
		name string
		call func() ([]string, error)
	}{
		{name: "profile traversal", call: func() ([]string, error) { return commands.Install("..", "@example/plugin") }},
		{name: "profile separator", call: func() ([]string, error) { return commands.Install("coding\\nested", "@example/plugin") }},
		{name: "package flag", call: func() ([]string, error) { return commands.Install("coding", "--registry=https://example.invalid") }},
		{name: "package whitespace", call: func() ([]string, error) { return commands.Remove("coding", "@example/plugin latest") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := test.call(); err == nil {
				t.Fatal("command unexpectedly accepted unsafe argument")
			}
		})
	}
}

func TestPluginVersionApprovalMatchesOnlyGeneratedArguments(t *testing.T) {
	commands := NewPluginCommands()
	approved, err := commands.AllowVersion("web", "@example/plugin@1.2.3", "0.2.2-rc.1")
	if err != nil || !commands.IsVersionApproval(approved) {
		t.Fatalf("generated approval rejected: %v (%v)", approved, err)
	}
	for _, args := range [][]string{
		approved[:7],
		append(append([]string{}, approved...), "--registry=https://example.invalid"),
		{"plugin", "--profile", "web", "revoke-version", "@example/plugin@1.2.3", "--dsh-version", "0.2.2-rc.1", "--accept-risk"},
		{"plugin", "--profile", "..", "allow-version", "@example/plugin@1.2.3", "--dsh-version", "0.2.2-rc.1", "--accept-risk"},
		{"plugin", "--profile", "web", "allow-version", "--help", "--dsh-version", "0.2.2-rc.1", "--accept-risk"},
	} {
		if commands.IsVersionApproval(args) {
			t.Fatalf("invalid approval accepted: %v", args)
		}
	}
}

func TestPackageMaintenanceMatchesManagerOperations(t *testing.T) {
	commands := NewPluginCommands()
	for _, build := range []func() ([]string, error){
		func() ([]string, error) { return commands.Install("web", "is-number@7.0.0") },
		func() ([]string, error) {
			return commands.InstallAt("web", "is-number@7.0.0", "https://example.invalid/")
		},
		func() ([]string, error) { return commands.List("web") },
		func() ([]string, error) { return commands.Outdated("web") },
		func() ([]string, error) { return commands.Update("web", "is-number", "") },
		func() ([]string, error) { return commands.Update("web", "is-number", "https://example.invalid/") },
		func() ([]string, error) { return commands.Remove("web", "is-number") },
		func() ([]string, error) { return commands.RemoveVersions("web", []string{"is-number", "is-odd"}) },
		func() ([]string, error) { return commands.Prepare("web") },
		func() ([]string, error) { return commands.ForceInstall("web", false) },
		func() ([]string, error) { return commands.ForceInstall("web", true) },
	} {
		args, err := build()
		if err != nil || !commands.IsPackageMaintenance(args) {
			t.Fatalf("generated maintenance command rejected: %v (%v)", args, err)
		}
		if commands.IsPackageMaintenance(append(args, "--ignore-scripts=false")) {
			t.Fatalf("unexpected extra option accepted: %v", args)
		}
	}
	for _, args := range [][]string{
		{"plugin", "--profile", "web", "exec", "node"},
		{"plugin", "--profile", "web", "run", "prepare"},
		{"plugin", "--profile", "web", "add", "is-number", "--dir", "https://example.invalid/"},
		{"plugin", "--profile", "..", "install"},
		{"plugin", "--profile", "--help", "list", "--depth", "0", "--json"},
	} {
		if commands.IsPackageMaintenance(args) {
			t.Fatalf("unexpected maintenance command accepted: %v", args)
		}
	}
}

func joinArgs(args []string) string {
	result := ""
	for index, arg := range args {
		if index > 0 {
			result += " "
		}
		result += arg
	}
	return result
}

// incidentStderr is the 2026-09-18 early exit, trimmed. The loader entry names a
// third-party plugin, but the error is DSH rejecting its own session log.
const incidentStderr = `Error: dsh: plugin tree failed to load: failed to apply loader entry workspace-archive-manager (@michengai/dsh-archive-manager/workspace): corrupt Zstandard session log: first frame is not exactly one header line
    at assertZstdHeaderFrame (file:///C:/Users/livei/AppData/Roaming/dsh-work/runtimes/dsh-0.1.5-rc.2/node_modules/@deepseek-ai/dsh-session-persistence-jsonl/lib/index.js:2185:86)
    at async ArchiveWorkspaceRegistry.listStoredHeaders (file:///C:/Users/livei/AppData/Roaming/dsh-work/environment/profiles/web/node_modules/@michengai/dsh-archive-manager/lib/workspace.js:731:13)
Node.js v24.2.0`

func TestStoredDataRejectionIsNotAPluginFault(t *testing.T) {
	if !StoredDataRejected(incidentStderr) {
		t.Fatal("the session-log rejection was not recognized")
	}
	for _, output := range []string{
		"corrupt session log: invalid committed event at line 4",
		"empty or header-less session log",
		`session "s-1" uses log format v9, but this harness reads only v8: upgrade the harness to open it`,
		`session "s-1" contains event type "future.event" unknown to this harness and not marked ignorable`,
		"session artifact \"a.jsonl\" uses the unsupported flat-file layout",
		"session artifact uses .jsonl.zst, but this backend is configured for compression none",
		"cannot encode an empty project path",
	} {
		if !StoredDataRejected(output) {
			t.Errorf("stored-data failure was not recognized: %q", output)
		}
	}
	if StoredDataRejected("dsh: plugin tree failed to load: failed to apply loader entry ui (@acme/widget): boom") {
		t.Fatal("an ordinary plugin failure was read as a stored-data rejection")
	}
	if StoredDataRejected("plugin validation failed: unknown to this harness and not marked ignorable") {
		t.Fatal("an unrelated plugin error was read as a stored-data rejection")
	}
}

func TestPluginFailureCandidatesOrderLoaderEntryFirst(t *testing.T) {
	got := PluginFailureCandidates(incidentStderr)
	want := []string{"@michengai/dsh-archive-manager", "@deepseek-ai/dsh-session-persistence-jsonl"}
	if !slices.Equal(got, want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
}

func TestPluginFailureCandidatesReadLoadAndModuleFailures(t *testing.T) {
	for name, testCase := range map[string]struct {
		output string
		want   []string
	}{
		"web boot failed import list": {
			output: "HARNESS\nFailed to load plugins\ndsh-univer-office",
			want:   []string{"dsh-univer-office"},
		},
		"web boot pending service": {
			output: "web boot: 1 entry did not activate\ndsh-just-chat: pending (waiting for service: settingsScope)",
			want:   []string{"dsh-just-chat"},
		},
		"failed to load list": {
			output: `dsh: 2 plugin(s) failed to load: @acme/widget, plain-plugin`,
			want:   []string{"@acme/widget", "plain-plugin"},
		},
		"missing module blames its importer first": {
			output: `Error [ERR_MODULE_NOT_FOUND]: Cannot find package 'left-pad' imported from C:\dsh\profiles\web\node_modules\.pnpm\@acme+widget@1.0.0\node_modules\@acme\widget\lib\index.js`,
			want:   []string{"@acme/widget", "left-pad"},
		},
		"stack frame through the pnpm store": {
			output: `    at init (file:///C:/dsh/profiles/web/node_modules/.pnpm/widget@1.0.0/node_modules/widget/lib/index.js:1:1)`,
			want:   []string{"widget"},
		},
		"no package evidence": {
			output: `Error: listen EADDRINUSE 127.0.0.1:1`,
			want:   nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := PluginFailureCandidates(testCase.output); !slices.Equal(got, testCase.want) {
				t.Fatalf("candidates = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestPackageRootRejectsPathsAndOptions(t *testing.T) {
	for _, specifier := range []string{"../escape", "--registry", "C:/dsh/x", "@scope", ""} {
		if name, ok := packageRoot(specifier); ok {
			t.Errorf("packageRoot(%q) = %q, want rejection", specifier, name)
		}
	}
	if name, ok := packageRoot("@acme/widget/lib/index.js"); !ok || name != "@acme/widget" {
		t.Errorf("packageRoot subpath = %q %v", name, ok)
	}
}

func TestVersionListRoundTripPreservesUserSettingsAndLock(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profiles", "web")
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(profile, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"dependencies":{"plugin":"^1.0.0"},"devDependencies":{"tool":"2.0.0"},"dsh":{"profile":{"bundles":["base","plugin"],"patchReload":"live"}},"userSetting":"before"}`)
	write("node_modules/plugin/package.json", `{"version":"1.2.0"}`)
	write("node_modules/tool/package.json", `{"version":"2.0.0"}`)
	lock := "lockfileVersion: '9.0'\nimporters:\n  .:\n    dependencies:\n      plugin:\n        specifier: ^1.0.0\n        version: 1.2.0\n    devDependencies:\n      tool:\n        specifier: 2.0.0\n        version: 2.0.0\n"
	write("pnpm-lock.yaml", lock)
	write("pnpm-workspace.yaml", "packages: ['.']\nnodeLinker: hoisted\nautoInstallPeers: false\n")
	a := NewPluginCommands()
	input, err := a.CaptureVersions(context.Background(), profile)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(input)
	if strings.Contains(string(encoded), "manifest") || strings.Contains(string(encoded), "userSetting") || input.Lock != lock || len(input.Plugins) != 2 {
		t.Fatalf("unexpected record: %s", encoded)
	}
	write("package.json", `{"dependencies":{"extra":"3.0.0"},"dsh":{"profile":{"bundles":["extra"],"patchReload":"restart"}},"userSetting":"after"}`)
	write("pnpm-lock.yaml", "changed")
	if err := a.ApplyVersions(context.Background(), profile, input); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(profile, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"after"`) || !strings.Contains(string(raw), `"restart"`) || strings.Contains(string(raw), `"extra"`) {
		t.Fatalf("restore did not preserve current settings: %s", raw)
	}
	actual, err := a.CaptureVersions(context.Background(), profile)
	if err != nil {
		t.Fatal(err)
	}
	result, _ := json.Marshal(actual)
	if string(result) != string(encoded) {
		t.Fatalf("record drift after apply: %s", result)
	}
}

func TestVersionRecordKeepsLockForEmptyPluginSet(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profiles", "web")
	if err := os.MkdirAll(profile, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "package.json"), []byte(`{"dependencies":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	lock := "lockfileVersion: '9.0'\nimporters:\n  .: {}\n"
	if err := os.WriteFile(filepath.Join(profile, "pnpm-lock.yaml"), []byte(lock), 0600); err != nil {
		t.Fatal(err)
	}
	input, err := NewPluginCommands().CaptureVersions(context.Background(), profile)
	if err != nil || input.Lock != lock {
		t.Fatalf("empty profile lost lock: %q %v", input.Lock, err)
	}
}

func TestVersionCaptureRejectsExternalDependencyLink(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profiles", "web")
	if err := os.MkdirAll(filepath.Join(profile, "node_modules"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "package.json"), []byte(`{"dependencies":{"plugin":"1.0.0"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "package.json"), []byte(`{"version":"1.0.0"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(profile, "node_modules", "plugin")); err != nil {
		t.Skip(err)
	}
	if _, err := NewPluginCommands().CaptureVersions(context.Background(), profile); err == nil {
		t.Fatal("read outside the profile through a package link")
	}
}
