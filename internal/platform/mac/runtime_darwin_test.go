//go:build darwin && cgo

package mac

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/dshmanager"
	"github.com/local/dsh-work/internal/localipc"
	"github.com/local/dsh-work/internal/supervisor"
	"github.com/local/dsh-work/internal/workeripc"
	"golang.org/x/sys/unix"
)

func TestUnpackagedMacRuntimeContract(t *testing.T) {
	t.Setenv("DSH_WORK_EMBEDDED_CHECKPOINT", "")
	t.Setenv("DSH_WORK_EMBEDDED_ROOT", "")
	t.Setenv("DSH_WORK_CEF_MAC_PUBLICATION", "")
	t.Setenv("DSH_WORK_EXECUTABLE", "")

	rt, err := NewRuntime()
	if err != nil {
		t.Fatalf("NewRuntime() without CEF publication failed: %v", err)
	}
	storeRoot := t.TempDir()
	if rt.DSHInstaller(storeRoot) == nil {
		t.Fatal("DSHInstaller returned nil")
	}
	if rt.NodeResolver(storeRoot) == nil {
		t.Fatal("NodeResolver returned nil")
	}
	if NewManagedNodeInstaller(storeRoot).root != storeRoot {
		t.Fatal("NewManagedNodeInstaller did not preserve store root")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	t.Run("supervisor process group lifecycle", func(t *testing.T) {
		workDir := t.TempDir()
		var mu sync.Mutex
		var rawStdout []string
		var rawStderr []string
		childPIDCh := make(chan int, 1)

		worker, err := rt.Start(ctx, supervisor.LaunchPlan{
			GenerationID: "test-direct-supervisor",
			Executable:   "/bin/sh",
			Args: []string{
				"-c",
				"sleep 30 & echo CHILD_PID=$!; echo ready-line; echo err-line >&2; wait",
			},
			Env: map[string]string{
				"PATH": "/usr/bin:/bin",
			},
			WorkingDirectory: workDir,
			ExpectedOrigin:   workeripc.Origin,
		}, func(stream supervisor.OutputStream, line string) {
			mu.Lock()
			defer mu.Unlock()
			if stream == supervisor.StreamStdout {
				rawStdout = append(rawStdout, line)
				if pidText, ok := strings.CutPrefix(line, "CHILD_PID="); ok {
					if pid, convErr := strconv.Atoi(strings.TrimSpace(pidText)); convErr == nil {
						select {
						case childPIDCh <- pid:
						default:
						}
					}
				}
			} else {
				rawStderr = append(rawStderr, line)
			}
		})
		if err != nil {
			t.Fatalf("Runtime.Start() failed: %v", err)
		}
		defer func() { _ = worker.Close() }()

		var grandchildPID int
		select {
		case grandchildPID = <-childPIDCh:
		case <-ctx.Done():
			t.Fatal("timed out waiting for grandchild PID output")
		}

		diag := worker.Diagnostics()
		if diag.PID == 0 {
			t.Fatal("Diagnostics().PID = 0")
		}
		started, err := localipc.ProcessStarted(diag.PID)
		if err != nil || diag.ProcessStarted == 0 || diag.ProcessStarted != started {
			t.Fatalf("Diagnostics().ProcessStarted = %d (err=%q), want %d (err=%v)", diag.ProcessStarted, diag.ProcessStartedError, started, err)
		}
		if diag.ActiveProcesses == 0 {
			t.Fatal("Diagnostics().ActiveProcesses = 0 while worker is running")
		}

		if err := worker.ForceStop(ctx); err != nil {
			t.Fatalf("ForceStop() failed: %v", err)
		}
		if err := worker.WaitEmpty(ctx); err != nil {
			t.Fatalf("WaitEmpty() failed: %v", err)
		}
		if err := worker.Close(); err != nil {
			t.Fatalf("Close() failed: %v", err)
		}
		if err := unix.Kill(grandchildPID, 0); err != unix.ESRCH {
			t.Fatalf("grandchild PID %d still alive after WaitEmpty (kill err=%v)", grandchildPID, err)
		}

		mu.Lock()
		gotStdout := strings.Join(rawStdout, "\n")
		gotStderr := strings.Join(rawStderr, "\n")
		mu.Unlock()
		if !strings.Contains(gotStdout, "ready-line") {
			t.Fatalf("raw stdout missing ready-line: %q", gotStdout)
		}
		if !strings.Contains(gotStderr, "err-line") {
			t.Fatalf("raw stderr missing err-line: %q", gotStderr)
		}
	})

	t.Run("command executor direct commands and cancellation", func(t *testing.T) {
		cases := []struct {
			name       string
			args       []string
			wantErr    bool
			wantStdout string
			wantStderr string
		}{
			{
				name:       "captures stdout and stderr",
				args:       []string{"-c", "printf 'hello-out\\n'; printf 'hello-err\\n' >&2"},
				wantStdout: "hello-out",
				wantStderr: "hello-err",
			},
			{
				name:    "surfaces non-zero exit status",
				args:    []string{"-c", "echo fail-msg >&2; exit 7"},
				wantErr: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				res, err := rt.Run(ctx, "/bin/sh", tc.args, nil, t.TempDir())
				if (err != nil) != tc.wantErr {
					t.Fatalf("Run() error = %v, wantErr = %v (stdout=%q stderr=%q)", err, tc.wantErr, res.Stdout, res.Stderr)
				}
				if tc.wantStdout != "" && !strings.Contains(res.Stdout, tc.wantStdout) {
					t.Fatalf("Stdout = %q, want %q", res.Stdout, tc.wantStdout)
				}
				if tc.wantStderr != "" && !strings.Contains(res.Stderr, tc.wantStderr) {
					t.Fatalf("Stderr = %q, want %q", res.Stderr, tc.wantStderr)
				}
			})
		}

		cancelCtx, cancelCmd := context.WithTimeout(ctx, 150*time.Millisecond)
		defer cancelCmd()
		if _, err := rt.Run(cancelCtx, "/bin/sh", []string{"-c", "sleep 10"}, nil, t.TempDir()); err == nil {
			t.Fatal("Run() with timed-out context unexpectedly succeeded")
		}
	})

	t.Run("node resolver and js entry execution when system node exists", func(t *testing.T) {
		if rt.node == "" {
			t.Skip("system node not installed in environment")
		}
		resolved, err := rt.NodeResolver(storeRoot).Resolve(ctx, dshmanager.NodeSelection{Kind: dshmanager.NodeSelectionSystem}, nil)
		if err != nil {
			t.Fatalf("NodeResolver.Resolve(system) failed: %v", err)
		}
		if resolved.NodePath == "" || resolved.Version == "" {
			t.Fatalf("unexpected resolved system node: %+v", resolved)
		}

		scriptDir := t.TempDir()
		script := filepath.Join(scriptDir, "probe.js")
		if err := os.WriteFile(script, []byte("console.log('dsh-direct-js-ok');\n"), 0600); err != nil {
			t.Fatal(err)
		}
		res, err := rt.Run(ctx, script, nil, resolved.ChildEnvironment, scriptDir)
		if err != nil {
			t.Fatalf("Run(.js) failed: %v (stderr=%q)", err, res.Stderr)
		}
		if !strings.Contains(res.Stdout, "dsh-direct-js-ok") {
			t.Fatalf("Run(.js) stdout = %q, want dsh-direct-js-ok", res.Stdout)
		}
	})
}

func TestUnpackagedMacRuntimeFailsClosedOnExplicitPreviewManifest(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DSH_WORK_EMBEDDED_CHECKPOINT", "1")
	t.Setenv("DSH_WORK_EMBEDDED_ROOT", root)
	t.Setenv("DSH_WORK_CEF_MAC_PUBLICATION", filepath.Join(root, "missing-publication.json"))
	t.Setenv("DSH_WORK_EXECUTABLE", "")

	if _, err := NewRuntime(); err == nil {
		t.Fatal("NewRuntime() succeeded despite explicit missing preview CEF publication")
	}
}
