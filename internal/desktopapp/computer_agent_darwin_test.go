//go:build darwin && arm64 && cgo && nativefixture && !server

package desktopapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/animator"
	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/automation/computerruntime"
	workerfixture "github.com/local/dsh-work/internal/automation/testdata/worker"
	"github.com/local/dsh-work/internal/dshinteraction"
	"github.com/local/dsh-work/internal/embeddedbrowser/macowner"
	"github.com/local/dsh-work/internal/platform"
	"github.com/local/dsh-work/internal/settings"
)

type macWitness struct {
	PID             uint32
	Window          uint64
	Clicks, Scrolls int
	Activated       bool
	Offset          float64
}

func startMacWitness(t *testing.T, ctx context.Context, dir string) (macWitness, func() macWitness) {
	t.Helper()
	bundle := filepath.Join(dir, "e71-witness.app")
	exe := filepath.Join(bundle, "Contents/MacOS/e71-witness")
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>
 <key>CFBundleIdentifier</key><string>dev.dsh-work.fixture.e71</string>
 <key>CFBundleExecutable</key><string>e71-witness</string>
 <key>CFBundleName</key><string>e71-witness</string>
 <key>CFBundlePackageType</key><string>APPL</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(bundle, "Contents/Info.plist"), []byte(plist), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, "clang", "-fobjc-arc", "-framework", "AppKit", "testdata/e71-witness.m", "-o", exe).CombinedOutput(); err != nil {
		t.Fatalf("compile witness: %v %s", err, out)
	}
	file := filepath.Join(dir, "witness.json")
	t.Cleanup(func() { os.WriteFile(file+".stop", nil, 0600); time.Sleep(250 * time.Millisecond) })
	if out, err := exec.CommandContext(ctx, "/usr/bin/open", "-g", "-n", "-a", bundle, "--args", file).CombinedOutput(); err != nil {
		t.Fatalf("open witness: %v %s", err, out)
	}
	read := func() macWitness {
		t.Helper()
		var w macWitness
		b, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(b, &w) != nil || w.Window == 0 || w.PID == 0 || w.Activated {
			t.Fatalf("witness unavailable or activated: %+v %v", w, err)
		}
		return w
	}
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
		if _, err := os.Stat(file); err != nil {
			continue
		}
		w := read()
		target, err := automation.InspectComputerTarget(w.PID, w.Window)
		if err != nil {
			continue
		}
		if target.Level != "full" || target.Executable != exe || target.Title != "Owned Cua acceptance fixture" || w.Clicks+w.Scrolls != 0 {
			t.Fatalf("ineligible target %+v %+v", target, w)
		}
		return w, read
	}
	t.Fatal("witness not registered")
	return macWitness{}, nil
}

func TestMacAgentViews(t *testing.T) {
	if os.Getenv("DSH_WORK_LIVE_COMPUTER_VIEWS") != "1" {
		t.Skip("opt in with DSH_WORK_LIVE_COMPUTER_VIEWS=1 for background fixture input")
	}

	for _, engine := range []string{"official", "auv"} {
		t.Run(engine, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			prefs, err := settings.New(settings.Config{Path: filepath.Join(home, "settings.json")})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = prefs.SetAutomationEnabled(ctx, "computer", true); err != nil {
				t.Fatal(err)
			}
			if _, err = prefs.SetComputerEngine(ctx, engine); err != nil {
				t.Fatal(err)
			}
			prep := platform.NewAutomationPreparer(home)
			s := automation.New(prefs, prep)
			defer s.Close()
			if engine == "auv" {
				var pub macowner.Publication
				if host := os.Getenv("DSH_WORK_TEST_DMG_EXECUTABLE"); host != "" {
					pub, err = macowner.OpenInstalledPublication(ctx, host)
				} else {
					pub, err = macowner.OpenPublication(ctx, os.Getenv("DSH_WORK_CEF_MAC_PUBLICATION"))
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := prep.Prepare(ctx, automation.AUV, func(automation.Progress) {}); err != nil {
					t.Fatal(err)
				}
				deps, err := automation.PublishedPackage(home, automation.AUV)
				if err != nil {
					t.Fatal(err)
				}
				driver, err := automation.AUVExecutable(deps)
				if err != nil {
					t.Fatal(err)
				}
				node, err := exec.LookPath("node")
				if err != nil {
					t.Fatal(err)
				}
				owner := &macComputerSupervisor{cache: home, publication: func() (macowner.Publication, error) { return pub, nil }}
				s.ConfigureComputerGateway(automation.ComputerGatewayConfig{
					Inspect: automation.InspectComputerTarget, Acquire: automation.AcquireComputerDesktopLease, SupportsEngine: computerEngineSupported,
					Factory: computerruntime.NewFactory(computerruntime.Config{Supervisor: owner, Root: computerRuntimeRoot(home), Resolve: func(context.Context, string) (computerruntime.Runtime, error) {
						return computerruntime.Runtime{Node: node, Dependencies: deps, Driver: driver}, nil
					}}),
				})
			}
			s.Worker("live-views", true, true)
			bridge := automation.NewBridge()
			bridge.Attach(s)
			s.OnChange(func(automation.Snapshot) { bridge.Publish() })
			defer bridge.Stop()
			config, err := bridge.Begin("live-views")
			if err != nil {
				t.Fatal(err)
			}
			pages := dshinteraction.New()
			if err := pages.Report("workspace", dshinteraction.Report{Instance: "view", Current: "owned", Visible: true}); err != nil {
				t.Fatal(err)
			}
			views := &computerViews{prefs: prefs, animator: animator.New(), turns: map[string]*visualTurn{}, dismissed: map[viewTarget]bool{}, updates: make(chan struct{}, 1), pages: pages, preferred: func() string { return "workspace" }, cancelTurn: bridge.CancelTurn, stopUse: s.StopComputerUse}
			defer views.animator.Close()
			visuals := make(chan automation.VisualEvent, 64)
			s.OnVisual(func(ctx context.Context, e automation.VisualEvent) {
				views.visual(ctx, e)
				if e.Kind != "reset" {
					visuals <- e
				}
			})
			w, read := startMacWitness(t, ctx, home)
			opts := map[string]string{"computer": "true", "modelContract": "true", "witness": "e71-witness", "window": fmt.Sprint(w.Window), "engine": engine, "pid": fmt.Sprint(w.PID)}
			worker := workerfixture.Start(t, ctx, home, "live-views", config, opts, engine == "official", bridge.Start)
			call := func(action, extra string) string { return worker.Call(action, "owned", extra) }
			for !s.Snapshot().GatewayConnected && ctx.Err() == nil {
				time.Sleep(25 * time.Millisecond)
			}
			if ctx.Err() != nil {
				t.Fatal("gateway did not connect")
			}
			if engine == "auv" {
				call("approval", "&outcome=allowed-once")
				go func() {
					for ctx.Err() == nil {
						if a := s.Snapshot().ComputerAccess; a != nil && len(a.Requests) > 0 {
							r := a.Requests[0]
							if r.Target.PID == w.PID && r.Target.WindowID == w.Window && r.Target.Title == "Owned Cua acceptance fixture" {
								_, _ = s.AnswerComputerConsent(ctx, r.ID, "allow")
							}
							return
						}
						time.Sleep(25 * time.Millisecond)
					}
				}()
			}
			if got := call("create", ""); got != `{"id":"owned"}` {
				t.Fatal(got)
			}
			step := func(op string, clicks, scrolls int) {
				t.Helper()
				raw := call("owned-step", "&op="+op)
				var result struct {
					Approvals  int
					Introduced bool
					Failed     *bool
					Output     string
					Image      bool
				}
				if json.Unmarshal([]byte(raw), &result) != nil || result.Failed == nil || *result.Failed || engine == "official" && (!result.Introduced || result.Approvals != 1) {
					t.Fatalf("%s: %s", op, raw)
				}
				if op == "observe" && (engine == "official" && !strings.Contains(result.Output, "observed 640 400") && !strings.Contains(result.Output, "observed 320 200") || engine == "auv" && !result.Image) {
					t.Fatalf("no screenshot: %s", raw)
				}
				for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(25 * time.Millisecond) {
					after := read()
					if after.PID != w.PID || after.Window != w.Window || after.Clicks > clicks || after.Scrolls > scrolls || time.Now().After(deadline) {
						t.Fatalf("%s: wrong delivery %+v %s", op, after, raw)
					}
					if after.Clicks == clicks && after.Scrolls == scrolls && after.Offset == 24*float64(scrolls) {
						t.Logf("%s: %+v", op, after)
						break
					}
				}
			}
			step("observe", 0, 0)
			id := views.Control().ID
			if id == "" {
				t.Fatal("missing computer controls")
			}
			binding := app.NewAutomationService(s)
			app.SetComputerViews(binding, views)
			click := macControlUI(t, ctx, binding)
			present := macAgentPanel(t, ctx, w)
			step("click", 1, 0)
			workspace := app.LocalClientContext(ctx, "workspace")
			service := &computerWindowService{views: views}
			var cursorSeq uint64
			await := func(phase string) computerDisplay {
				t.Helper()
				for deadline := time.Now().Add(4 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					d, err := service.Current(workspace)
					if err != nil || time.Now().After(deadline) {
						t.Fatalf("waiting for %s: %+v, cursor: %+v %v", phase, d, d.Motion, err)
					}
					// A static marker also passes the AppKit visibility check.
					// Require a fresh native cue each time we enter preview.
					if d.Phase == phase && (phase != "preview" || d.Preview && d.Motion != nil && d.Motion.Sequence > cursorSeq) {
						return d
					}
				}
			}
			watch := func(fromX float64, clicks int) {
				t.Helper()
				d := await("preview")
				m := d.Motion
				if !d.Point || d.X != 160 || d.Y != 100 || d.ID != id || m.X != d.X || m.Y != d.Y ||
					m.FromX != fromX || m.FromY != 100 || m.ToX != d.X || m.ToY != d.Y || m.Clicks != clicks {
					t.Fatalf("wrong preview point or cursor path: %+v, cue: %+v", d, m)
				}
				cursorSeq = m.Sequence
				if m.StartedAt <= 0 || !m.ReducedMotion && m.FromX != m.ToX && m.TravelMs <= 0 {
					t.Fatalf("missing cursor timing: %+v", m)
				}
				t.Logf("native cursor %d: (%.0f,%.0f) → (%.0f,%.0f), clicks=%d, travel=%.1fms", m.Sequence, m.FromX, m.FromY, m.ToX, m.ToY, m.Clicks, m.TravelMs)
				present(d)
				click("旁观")
				d = await("hiding")
				present(d)
				if err := service.Action(workspace, d.ID, d.Revision, "hidden"); err != nil {
					t.Fatal(err)
				}
				await("observing")
			}
			watch(160, 1)
			if engine == "auv" {
				step("observe", 1, 0)
			}
			step("click", 2, 0)
			if engine == "auv" {
				step("observe", 2, 0)
			}
			step("scroll", 2, 1)
			click("折叠")
			// WKWebView can acknowledge the DOM click before the Wails call completes.
			for until := time.Now().Add(3 * time.Second); !views.Control().Collapsed && time.Now().Before(until); {
				time.Sleep(20 * time.Millisecond)
			}
			if !views.Control().Collapsed {
				t.Fatal("control did not collapse")
			}
			click("返回工作台")
			watch(128, 0)
			if engine == "official" {
				click("停止本轮")
			} else {
				click("停止操作")
			}
			present(await(""))
			// The panel closes as soon as Stop is requested. The host still
			// has to terminate the AUV process before returning its lease.
			if engine == "auv" {
				for deadline := time.Now().Add(8 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					access := s.Snapshot().ComputerAccess
					if access == nil || access.Use == nil {
						break
					}
					if !access.Use.Stopping || time.Now().After(deadline) {
						t.Fatalf("AUV failed to finish stopping: %+v", access.Use)
					}
				}
			}
			click("")
			var turn string
			want := []struct {
				action string
				x      float64
			}{{"click", 160}, {"click", 128}, {"scroll", 160}}
			points := 0
			for {
				select {
				case e := <-visuals:
					if e.Session != "owned" || e.Engine != engine || e.Turn == "" || turn != "" && e.Turn != turn {
						t.Fatal("unexpected visual source")
					}
					turn = e.Turn
					if e.Kind == "point" {
						if points >= len(want) || strings.TrimPrefix(e.Action, "computer_") != want[points].action || e.WindowID != w.Window || e.X != want[points].x || e.Y != 100 {
							t.Fatalf("unexpected point %d: %+v", points, e)
						}
						points++
						t.Logf("point %s at %.1f,%.1f", e.Action, e.X, e.Y)
					}
					if e.Kind == "ended" {
						if engine == "auv" {
							checkStoppedMacAUV(t, ctx, s, w, e)
						}
						state := call("owned-finish", "")
						t.Log("after stop:", state)
						if points != len(want) || views.Control().ID != "" || engine == "official" && !strings.Contains(state, `"ended":"aborted"`) || engine == "auv" && !strings.Contains(state, `"status":"running"`) {
							t.Fatal("incorrect stop result")
						}
						time.Sleep(700 * time.Millisecond)
						after := read()
						if after.PID != w.PID || after.Window != w.Window || after.Clicks != 2 || after.Scrolls != 1 || after.Offset != 24 {
							t.Fatalf("extra input %+v", after)
						}
						t.Log("No extra input after stop, target stayed in background")
						return
					}
				case <-time.After(4 * time.Second):
					t.Fatal("missing end event")
				}
			}
		})
	}
}

// Stop on AUV releases computer access while the Agent is still running.
// Retrying authorization on that same turn must fail before another capture.
func checkStoppedMacAUV(t *testing.T, ctx context.Context, s *automation.Service, w macWitness, e automation.VisualEvent) {
	t.Helper()
	retry, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request := automation.Request{
		Capability: automation.Computer, Generation: e.Generation, Epoch: s.Snapshot().Computer.Epoch,
		Session: e.Session, Lifetime: e.Lifetime, Turn: e.Turn, Operation: "computer", Tool: "computer_observe",
		Arguments: map[string]any{"pid": float64(w.PID), "window_id": float64(w.Window)},
	}
	if _, err := s.AuthorizeComputer(retry, request); !errors.Is(err, automation.ErrRevoked) {
		t.Fatalf("expected previous authorization to be revoked: %v", err)
	}
	release, err := automation.AcquireComputerDesktopLease()
	if err != nil {
		t.Fatal("Stop did not release the desktop lease:", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	t.Log("AUV rejected a new observation from the stopped turn and released the desktop lease")
}
