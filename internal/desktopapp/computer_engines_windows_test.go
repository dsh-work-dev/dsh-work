package desktopapp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/animator"
	"github.com/local/dsh-work/internal/animator/animatortest"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/automation/computerruntime"
	workerfixture "github.com/local/dsh-work/internal/automation/testdata/worker"
	"github.com/local/dsh-work/internal/dshinteraction"
	win "github.com/local/dsh-work/internal/platform/windows"
	"github.com/local/dsh-work/internal/settings"
	"golang.org/x/sys/windows"
)

type ownedWitness struct {
	PID                       uint32
	WindowID                  uint64 `json:"window_id"`
	Clicks, Scrolls, FirstRow int
	Title                     string
	Activated                 bool
}

func readOwned(t *testing.T, dir string) ownedWitness {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var w ownedWitness
	if err = json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestOfficialComputerViews(t *testing.T)    { testLiveComputerViews(t, "official", "screenshot") }
func TestAUVComputerViews(t *testing.T)         { testLiveComputerViews(t, "auv", "screenshot") }
func TestOfficialComputerViewsUIA(t *testing.T) { testLiveComputerViews(t, "official", "uia") }

func testLiveComputerViews(t *testing.T, engine, observation string) {
	root := os.Getenv("DSH_WORK_CUA_TEST_ROOT")
	if root == "" || os.Getenv("DSH_WORK_CONTROL_EVIDENCE") == "" {
		t.Skip("requires dedicated offscreen acceptance app")
	}
	// Match Wails from the first target inspection. A plain go test binary
	// starts DPI-unaware, before the UI initializes per-monitor coordinates.
	windows.NewLazySystemDLL("user32.dll").NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3))
	w := readOwned(t, root)
	target, err := automation.InspectComputerTarget(w.PID, w.WindowID)
	expected, _ := filepath.Abs("../../bin/e71-witness.exe")
	if err != nil || !strings.EqualFold(target.Executable, expected) || target.Title != "Owned Cua acceptance fixture" || target.Level == "blocked" || w.Clicks != 0 || w.Scrolls != 0 {
		t.Fatalf("fresh test-only application required: %v, want %q %+v, got exe=%q title=%q level=%q", err, expected, w, target.Executable, target.Title, target.Level)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	home := t.TempDir()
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
	s := automation.New(prefs, overlayPreparedFixture{})
	defer s.Close()
	if engine == "auv" {
		node, err := exec.LookPath("node")
		if err != nil {
			t.Fatal(err)
		}
		deps := os.Getenv("DSH_WORK_CUA_TEST_DEPENDENCIES")
		driver, err := automation.AUVExecutable(deps)
		if err != nil {
			t.Fatal(err)
		}
		s.ConfigureComputerGateway(automation.ComputerGatewayConfig{Inspect: automation.InspectComputerTarget, Acquire: automation.AcquireComputerDesktopLease, Factory: computerruntime.NewFactory(computerruntime.Config{Supervisor: win.NewJobObjectAdapter(), Root: filepath.Join(home, "sidecars"), Resolve: func(context.Context, string) (computerruntime.Runtime, error) {
			return computerruntime.Runtime{Node: node, Dependencies: deps, Driver: driver}, nil
		}})})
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
	if err = pages.Report("workspace", dshinteraction.Report{Instance: "view", Current: "owned", Visible: true}); err != nil {
		t.Fatal(err)
	}
	c := &computerViews{prefs: prefs, animator: animator.New(), turns: map[string]*visualTurn{}, dismissed: map[viewTarget]bool{}, updates: make(chan struct{}, 1), pages: pages, preferred: func() string { return "workspace" }, cancelTurn: bridge.CancelTurn, stopUse: s.StopComputerUse}
	defer c.animator.Close()
	visuals := make(chan automation.VisualEvent, 64)
	s.OnVisual(func(ctx context.Context, e automation.VisualEvent) {
		c.visual(ctx, e)
		if e.Kind != "reset" {
			visuals <- e
		}
	})
	opts := map[string]string{"computer": "true", "modelContract": "true", "witness": expected, "window": strconv.FormatUint(w.WindowID, 10)}
	opts["engine"] = engine
	opts["observation"] = observation
	opts["pid"] = fmt.Sprint(w.PID)
	worker := workerfixture.Start(t, ctx, home, "live-views", config, opts, engine == "official", bridge.Start)
	call := func(action, extra string) string { return worker.Call(action, "owned", extra) }
	for !s.Snapshot().GatewayConnected && ctx.Err() == nil {
		time.Sleep(20 * time.Millisecond)
	}
	if ctx.Err() != nil {
		t.Fatal("automation gateway did not connect")
	}
	var overlay *animatortest.Overlay
	if got := call("create", ""); got != `{"id":"owned"}` {
		t.Fatal(got)
	}

	if engine == "auv" {
		call("approval", "&outcome=allowed-once")
		go func() {
			for ctx.Err() == nil {
				if a := s.Snapshot().ComputerAccess; a != nil && len(a.Requests) > 0 {
					p := a.Requests[0]
					if p.Target.PID == w.PID && p.Target.WindowID == w.WindowID && p.Target.Title == w.Title {
						_, _ = s.AnswerComputerConsent(ctx, p.ID, "allow")
					}
					return
				}
				time.Sleep(25 * time.Millisecond)
			}
		}()
	}
	step := func(t *testing.T, op string, clicks, scrolls int) {
		t.Helper()
		raw := worker.CallFor(t, "owned-step", "owned", "&op="+op)
		var result struct {
			Approvals  int
			Introduced bool
			Failed     *bool
			Output     string
			Image      bool
		}
		if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Failed == nil || *result.Failed || engine == "official" && (!result.Introduced || result.Approvals != 1) {
			t.Fatalf("%s: %s", op, raw)
		}
		if op == "observe" {
			switch {
			case observation == "uia":
				if !strings.Contains(result.Output, "observed Scroll rows screenshot 900 600") &&
					!strings.Contains(result.Output, "observed Scroll rows screenshot unavailable 0x80070057") {
					t.Fatal("missing accessibility observation or unexpected screenshot", raw)
				}
				t.Log(result.Output)
			case engine == "official" && !strings.Contains(result.Output, "observed 900 600"), engine == "auv" && !result.Image:
				t.Fatal("real capture missing", raw)
			}
		}
		if op != "observe" {
			overlay = animatortest.AssertShown(t, c.animator, w.WindowID)
		}
		var after ownedWitness
		deadline := time.Now().Add(2 * time.Second)
		for {
			after = readOwned(t, root)
			if after.PID != w.PID || after.WindowID != w.WindowID || after.Activated || after.Clicks > clicks || after.Scrolls > scrolls {
				t.Fatalf("wrong target, focus or duplicate input: %+v", after)
			}
			if after.Clicks == clicks && after.Scrolls == scrolls && after.FirstRow == 100+scrolls {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s effect: %+v", op, after)
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Logf("%s: clicks=%d scrolls=%d firstRow=%d activated=%v", op, after.Clicks, after.Scrolls, after.FirstRow, after.Activated)
	}
	step(t, "observe", 0, 0)
	id := c.Control().ID
	if id == "" {
		t.Fatal("no control for authorized target")
	}
	runControlWebviews(t, s, c, nil, func(t *testing.T, stage string) {
		if c.Control().ID != id {
			t.Fatal("control changed during turn")
		}
		if stage == "bar" {
			now, _ := automation.InspectComputerTarget(w.PID, w.WindowID)
			if now != target {
				t.Fatalf("target changed across UI startup: %s => %s", target.WindowIdentity, now.WindowIdentity)
			}
			step(t, "click", 1, 0)
		} else {
			if engine == "auv" {
				step(t, "observe", 1, 0)
			}
			step(t, "click", 2, 0)
			if engine == "auv" {
				step(t, "observe", 2, 0)
			}
			step(t, "scroll", 2, 1)
		}
	})
	points := 0
	var turn string
	for {
		select {
		case e := <-visuals:
			if e.Session != "owned" || e.Engine != engine || e.Turn == "" || turn != "" && turn != e.Turn {
				t.Fatalf("stale event %s", e.Kind)
			}
			turn = e.Turn
			switch e.Kind {
			case "point":
				points++
				wantX := 450.0
				if points == 2 {
					wantX = 360
				}
				if e.WindowID != w.WindowID || e.X != wantX || points <= 2 && e.Y != 300 || points == 3 && (engine == "auv" && e.Y != 300 || engine == "official" && (e.Y < 400 || e.Y > 590)) {
					t.Fatalf("unexpected point: %+v", e)
				}
				t.Logf("%s: (%.0f,%.0f)", e.Action, e.X, e.Y)
			case "ended":
				if points != 3 || overlay == nil {
					t.Fatalf("expected exactly three point events, got %d", points)
				}
				overlay.AssertCleared(t)
				state := call("owned-finish", "")
				if engine == "official" && !strings.Contains(state, `"ended":"aborted"`) || engine == "auv" && !strings.Contains(state, `"status":"running"`) {
					t.Fatal("wrong Stop scope", state)
				}
				t.Log("Agent after Stop:", state)
				after := readOwned(t, root)
				if after.Clicks != 2 || after.Scrolls != 1 || after.Activated || after.FirstRow != 101 {
					t.Fatal("unexpected input after stop", after)
				}
				t.Log("Stop acknowledged; original window restored; no extra input")
				return
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing turn end")
		}
	}
}
