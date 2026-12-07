package automationpackages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/local/dsh-work/internal/acquisition"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/dshadapter"
	"github.com/local/dsh-work/internal/dshmanager"
)

type testFileReplacer struct{}

func (testFileReplacer) Replace(source, destination string) error {
	return os.Rename(source, destination)
}

type recordingNPMExecutor struct {
	registries []string
	lockfiles  []string
	run        func(attempt int, env map[string]string, directory string) (dshadapter.CommandResult, error)
}

func (e *recordingNPMExecutor) Run(_ context.Context, _ string, _ []string, env map[string]string, directory string) (dshadapter.CommandResult, error) {
	attempt := len(e.registries) + 1
	e.registries = append(e.registries, env["npm_config_registry"])
	lockData, _ := os.ReadFile(filepath.Join(directory, "package-lock.json"))
	e.lockfiles = append(e.lockfiles, string(lockData))
	return e.run(attempt, env, directory)
}

func TestRegistryCandidatesIncludeOfficialAndNPMMirror(t *testing.T) {
	got := registryCandidates()
	want := []acquisition.SourceCandidate{
		{Route: acquisition.RouteOfficial, Location: "https://registry.npmjs.org/"},
		{Route: acquisition.RouteMirror, Location: "https://registry.npmmirror.com/"},
	}
	if len(got) != len(want) {
		t.Fatalf("candidates = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidate[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestInstallerFallsBackToNPMMirrorAndPreservesCanonicalLockfile(t *testing.T) {
	root := t.TempDir()
	fakeNPM := filepath.Join(root, "npm")
	if err := os.WriteFile(fakeNPM, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatalf("write fake npm: %v", err)
	}

	executor := &recordingNPMExecutor{
		run: func(attempt int, _ map[string]string, directory string) (dshadapter.CommandResult, error) {
			if attempt == 1 {
				return dshadapter.CommandResult{Stderr: "npm error code ECONNRESET"}, errors.New("exit status 1")
			}
			packages := map[string]string{
				"@modelcontextprotocol/sdk": automation.SDKVersion,
				"@playwright/mcp":           automation.MCPVersion,
				"ws":                        automation.BrowserWebSocketVersion,
			}
			for name, version := range packages {
				pkgDir := filepath.Join(directory, "node_modules", filepath.FromSlash(name))
				if err := os.MkdirAll(pkgDir, 0o700); err != nil {
					return dshadapter.CommandResult{}, err
				}
				if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"version":"`+version+`"}`), 0o600); err != nil {
					return dshadapter.CommandResult{}, err
				}
			}
			return dshadapter.CommandResult{}, nil
		},
	}

	installer := &Installer{
		Root:     root,
		Executor: executor,
		Replacer: testFileReplacer{},
		Resolve: func(context.Context) (dshmanager.ResolvedNode, error) {
			return dshmanager.ResolvedNode{NodePath: fakeNPM, NPMPath: fakeNPM}, nil
		},
	}

	if err := installer.Prepare(context.Background(), automation.Browser, func(automation.Progress) {}, false); err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	if len(executor.registries) != 2 {
		t.Fatalf("attempt count = %d, want 2 (%#v)", len(executor.registries), executor.registries)
	}
	if executor.registries[0] != "https://registry.npmjs.org/" || executor.registries[1] != "https://registry.npmmirror.com/" {
		t.Fatalf("registries = %#v, want official then npmmirror", executor.registries)
	}
	if !strings.Contains(executor.lockfiles[0], `"https://registry.npmjs.org/`) {
		t.Fatalf("official attempt lockfile did not use registry.npmjs.org")
	}
	if !strings.Contains(executor.lockfiles[1], `"https://registry.npmmirror.com/`) {
		t.Fatalf("mirror attempt lockfile did not rewrite resolved URLs to registry.npmmirror.com")
	}
	if !installer.Ready(automation.Browser) {
		t.Fatal("Installer.Ready(automation.Browser) = false after mirror fallback")
	}
}
