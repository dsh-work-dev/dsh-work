package dshmanager

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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

func TestProfilePreparationPreservesUnavailableUserHomeAndExistingFile(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "user-home")
	if err := prepareProfileWorkingDirectory(DataDirectoryInfo{Path: missing, Ownership: DataDirectoryOwnershipUser}); err == nil {
		t.Fatal("missing user directory was accepted")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("user directory was created: %v", err)
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := prepareProfileWorkingDirectory(DataDirectoryInfo{Path: file, Ownership: DataDirectoryOwnershipDSHWork}); err == nil {
		t.Fatal("file was accepted as working directory")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
}
