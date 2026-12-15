package hostplugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverlayMountsEveryHostPluginWithItsLaunchConfig(t *testing.T) {
	root := t.TempDir()
	overlay := NewOverlay(root, "1.2.3")
	patch, err := overlay.Prepare("g2", map[string]map[string]string{
		"shell": {"generation": "g2"},
		"pet":   {"generation": "g2", "token": "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(patch) != root {
		t.Fatalf("patch escaped the host plugin root: %s", patch)
	}
	content, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(content, &rows); err != nil || len(rows) != 1 {
		t.Fatalf("invalid launch patch: %s (%v)", content, err)
	}
	insert, ok := rows[0]["insert"].([]any)
	if !ok || len(insert) != 5 {
		t.Fatalf("launch patch did not mount five host plugins: %#v", rows)
	}
	want := []struct {
		id     string
		config map[string]any
	}{
		{"dsh-work-shell", map[string]any{"generation": "g2"}},
		{"dsh-work-account", map[string]any{}},
		{"dsh-work-pet", map[string]any{"generation": "g2", "token": "secret"}},
		{"dsh-work-automation", map[string]any{}},
		{"dsh-work-overview", map[string]any{}},
	}
	for i, expected := range want {
		entry, _ := insert[i].(map[string]any)
		if entry["id"] != expected.id {
			t.Fatalf("plugin %d = %#v, want %s", i, entry, expected.id)
		}
		name, _ := entry["name"].(string)
		if !strings.HasPrefix(name, "file:///") || !strings.Contains(name, "/versions/1.2.3/") {
			t.Fatalf("%s is not a versioned module URL: %s", expected.id, name)
		}
		config, _ := entry["config"].(map[string]any)
		if len(config) != len(expected.config) {
			t.Fatalf("%s config = %#v, want %#v", expected.id, config, expected.config)
		}
		for key, value := range expected.config {
			if config[key] != value {
				t.Fatalf("%s config = %#v, want %#v", expected.id, config, expected.config)
			}
		}
	}
}

func TestOverlayRemovesEarlierLaunchesAndPluginVersions(t *testing.T) {
	root := t.TempDir()
	first, err := NewOverlay(root, "1.0.0").Prepare("g1", nil)
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(root, "versions", "1.1.0", "old-digest")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	second, err := NewOverlay(root, "1.2.0").Prepare("g2", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatalf("earlier launch patch kept: %v", err)
	}
	if _, err := os.Stat(second); err != nil {
		t.Fatalf("current launch patch missing: %v", err)
	}
	versions, err := os.ReadDir(filepath.Join(root, "versions"))
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0].Name() != "1.2.0" {
		t.Fatalf("plugin versions after prune = %v, want only 1.2.0", versions)
	}
}

func TestOverlayRejectsUnsafeGenerations(t *testing.T) {
	for _, generation := range []string{"", "../escape", "a/b", strings.Repeat("x", 65)} {
		if _, err := NewOverlay(t.TempDir(), "1.0.0").Prepare(generation, nil); err == nil {
			t.Fatalf("accepted generation %q", generation)
		}
	}
}

func TestOverlayInstallsPluginsOncePerProcess(t *testing.T) {
	root := t.TempDir()
	overlay := NewOverlay(root, "1.0.0")
	installs := 0
	overlay.install = func(root, version string) (map[string]Package, error) {
		installs++
		return Install(root, version)
	}
	for _, generation := range []string{"g1", "g2", "g3"} {
		if _, err := overlay.Prepare(generation, nil); err != nil {
			t.Fatal(err)
		}
	}
	if installs != 1 {
		t.Fatalf("plugins installed %d times for three launches, want once", installs)
	}
	patches, _ := filepath.Glob(filepath.Join(root, "launch-*.patch.yml"))
	if len(patches) != 1 || filepath.Base(patches[0]) != "launch-g3.patch.yml" {
		t.Fatalf("launch patches = %v, want only the current one", patches)
	}
}

func TestOfficialCUAPatchDetectionAndOverlayOverride(t *testing.T) {
	makeRuntime := func(t *testing.T, withCUAPatch bool) string {
		t.Helper()
		dir := t.TempDir()
		binDir := filepath.Join(dir, "node_modules", ".bin")
		if err := os.MkdirAll(binDir, 0o700); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(binDir, "dsh")
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if withCUAPatch {
			webApp := filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh-web-app")
			if err := os.MkdirAll(webApp, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(webApp, "cua.patch.yml"), []byte("- insert:\n    - id: ui-cua\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return exe
	}

	rc2Exe := makeRuntime(t, true)
	for _, goos := range []string{"darwin", "windows"} {
		for _, enabled := range []bool{true, false} {
			got := officialCUAPatchForOS(rc2Exe, goos, enabled)
			if len(got) != 1 || got[0]["id"] != "ui-cua" {
				t.Fatalf("%s enabled=%v patch = %#v", goos, enabled, got)
			}
			cfg, _ := got[0]["config"].(map[string]any)
			if cfg["enabled"] != enabled {
				t.Fatalf("%s enabled=%v config = %#v", goos, enabled, cfg)
			}
		}
	}
	if got := officialCUAPatchForOS(rc2Exe, "linux", true); got != nil {
		t.Fatalf("linux should skip official CUA patch, got %#v", got)
	}
	if got := officialCUAPatchForOS(makeRuntime(t, false), "windows", true); got != nil {
		t.Fatalf("runtime without dsh-web-app/cua.patch.yml should skip official CUA patch, got %#v", got)
	}

	cuaPatch := officialCUAPatchForOS(rc2Exe, "windows", true)
	patch, err := NewOverlay(t.TempDir(), "1.2.3").Prepare("g-cua", nil, cuaPatch...)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(content, &rows); err != nil || len(rows) != 2 {
		t.Fatalf("invalid launch patch: %s (%v)", content, err)
	}
	insert, _ := rows[0]["insert"].([]any)
	if len(insert) != len(packageNames) {
		t.Fatalf("launch patch insert entries = %d, want %d host plugins", len(insert), len(packageNames))
	}
	if rows[1]["id"] != "ui-cua" {
		t.Fatalf("override row = %#v, want id=ui-cua", rows[1])
	}
	cfg, _ := rows[1]["config"].(map[string]any)
	if cfg["enabled"] != true {
		t.Fatalf("override config = %#v, want enabled=true", cfg)
	}
}
