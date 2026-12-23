//go:build windows

package desktopapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	dshapp "github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/daemon"
	"github.com/local/dsh-work/internal/desktopclient"
	"github.com/local/dsh-work/internal/dshinteraction"
	"github.com/local/dsh-work/internal/nativeui"
	"github.com/local/dsh-work/internal/settings"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// Keep the DWM source outside the presenting process, as required by Panel.
func TestComputerCDPSource(t *testing.T) {
	if os.Getenv("DSH_WORK_TEST_CDP_SOURCE") != "1" {
		t.Skip("CDP child process")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := w32.CreateWindowEx(w32.WS_EX_NOACTIVATE|w32.WS_EX_TOOLWINDOW, windows.StringToUTF16Ptr("STATIC"), nil, w32.WS_POPUP, -24000, -24000, 1200, 800, 0, 0, w32.GetModuleHandle(""), nil)
	if h == 0 {
		t.Fatal("offscreen source creation failed")
	}
	defer w32.DestroyWindow(h)
	w32.ShowWindow(h, w32.SW_SHOWNOACTIVATE)
	fmt.Println(uint64(h))
	var msg w32.MSG
	for w32.GetMessage(&msg, 0, 0, 0) > 0 {
		w32.DispatchMessage(&msg)
	}
}

type viewControlTransport struct{ server *daemon.Server }

func (tr viewControlTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	tr.server.ServeHTTP(rec, req)
	return rec.Result(), nil
}

// The preview's whale layer is only shown when the real DWM thumbnail
// has been bound and its source rectangle can be mapped without guessing.
func previewLayers() int {
	count := 0
	find := windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")
	class := windows.StringToUTF16Ptr("DSHWorkComputerPreview")
	var handle uintptr
	for {
		handle, _, _ = find.Call(0, handle, uintptr(unsafe.Pointer(class)), 0)
		if handle == 0 {
			break
		}
		h := w32.HWND(handle)
		if _, pid := w32.GetWindowThreadProcessId(h); pid == os.Getpid() && w32.IsWindowVisible(h) {
			count++
		}
	}
	return count
}

// TestComputerControlsCDP exercises the real WebView, generated bindings,
// acknowledgement and cancellation routes with a private, off-desktop window.
// Opt in with DSH_WORK_CONTROL_EVIDENCE=<directory> and a free WebView port.
func TestComputerControlsCDP(t *testing.T) {
	if os.Getenv("DSH_WORK_CONTROL_EVIDENCE") == "" || os.Getenv("DSH_WORK_WEBVIEW_DEBUG_PORT") == "" {
		t.Skip("requires isolated CDP port and evidence directory")
	}
	home := t.TempDir()
	manager, err := settings.New(settings.Config{Path: filepath.Join(home, "settings.json")})
	if err != nil {
		t.Fatal(err)
	}
	service := automation.New(manager, overlayPreparedFixture{})
	defer service.Close()
	row := &visualTurn{event: automation.VisualEvent{Session: "demo", Turn: "first", Engine: "official"}, surface: "workspace", instance: "page",
		control: dshapp.ComputerView{ID: "demo", App: "Excel", Title: "整理季度销售数据", Summary: "已筛选本季度的销售记录，正在生成各地区的对比图表。", CanSwitch: true, Official: true, Action: "scroll"},
		display: computerDisplay{ID: "demo", Phase: "preview"}}
	stopped := make(chan string, 1)
	c := &computerViews{selected: row, turns: map[string]*visualTurn{"demo": row}, updates: make(chan struct{}, 1), pages: dshinteraction.New(),
		cancelTurn: func(_ context.Context, session, turn string) error { stopped <- session + "/" + turn; return nil }}
	if err := c.pages.Report("workspace", dshinteraction.Report{Instance: "page", Current: "demo", Visible: true}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	sourceCtx, closeSource := context.WithCancel(ctx)
	source := exec.CommandContext(sourceCtx, os.Args[0], "-test.run=^TestComputerCDPSource$")
	source.Env = append(os.Environ(), "DSH_WORK_TEST_CDP_SOURCE=1")
	pipe, err := source.StdoutPipe()
	if err != nil {
		closeSource()
		t.Fatal(err)
	}
	if err = source.Start(); err != nil {
		closeSource()
		t.Fatal(err)
	}
	defer func() { closeSource(); _ = source.Wait() }()
	if _, err = fmt.Fscanln(pipe, &row.display.WindowID); err != nil {
		t.Fatal(err)
	}
	row.display.PID = uint32(source.Process.Pid)
	runControlWebviews(t, service, c, closeSource, nil)
	select {
	case id := <-stopped:
		if id != "demo/first" {
			t.Fatal("wrong turn cancelled", id)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

// Stop during desktop watch in live tests. The control-only scenario closes
// its source instead and stops from the restored workspace.
func runControlWebviews(t *testing.T, service *automation.Service, c *computerViews, closeSource func(), live func(*testing.T, string)) {
	t.Helper()
	out := os.Getenv("DSH_WORK_CONTROL_EVIDENCE")
	port := os.Getenv("DSH_WORK_WEBVIEW_DEBUG_PORT")
	if out == "" || port == "" {
		t.Fatal("requires isolated CDP port and evidence directory")
	}
	probe, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	probe.Close()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer ole.CoUninitialize()
	repo, _ := filepath.Abs("../..")
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}
	web, err := fs.Sub(os.DirFS(repo), "frontend/dist")
	if err != nil {
		t.Fatal(err)
	}
	binding := dshapp.NewAutomationService(service)
	dshapp.SetComputerViews(binding, c)
	a := application.New(application.Options{Name: "DSH Work control acceptance", Windows: application.WindowsOptions{WebviewUserDataPath: filepath.Join(out, "profile"), AdditionalBrowserArgs: append(webviewDebugArgs(), "--disable-backgrounding-occluded-windows", "--disable-features=CalculateNativeWinOcclusion", "--disable-renderer-backgrounding"), DisableQuitOnLastWindowClosed: true}, Services: []application.Service{application.NewService(&desktopclient.AutomationService{Local: binding})}, Assets: application.AssetOptions{Handler: application.AssetFileServerFS(web)}})
	w := a.Window.NewWithOptions(application.WebviewWindowOptions{Name: "computer-control", URL: "/computer-control.html", Width: 460, Height: 72, Frameless: true, Hidden: true, DisableResize: true, AlwaysOnTop: true, InitialPosition: application.WindowXY, X: -24000, Y: -24000, Windows: application.WindowsWindow{HiddenOnTaskbar: true, DisableFramelessWindowDecorations: true}})
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	owner := a.Window.NewWithOptions(application.WebviewWindowOptions{Name: "workspace", URL: "/branding/agent-pointer.svg", Width: 780, Height: 550, Frameless: true, Hidden: true, InitialPosition: application.WindowXY, X: -26000, Y: -25000, Windows: application.WindowsWindow{HiddenOnTaskbar: true}})
	server := &daemon.Server{Services: map[string]any{"ComputerWindowService": &computerWindowService{views: c}}}
	client := &daemon.Client{HTTP: &http.Client{Transport: viewControlTransport{server}}}
	presenter := &workspaceComputerView{app: a, window: owner, surface: "workspace", client: client, assets: os.DirFS(repo),
		closing: func() bool { return ctx.Err() != nil }, wake: make(chan struct{}, 1), hide: func() { owner.Hide() },
		restore: func(bool) { nativeui.RestoreWorkspace(owner) }}
	done := make(chan error, 1)
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "node", append([]string{filepath.Join(repo, "scripts/dev-cdp.mjs")}, args...)...)
		cmd.Env = append(os.Environ(), "DSH_WORK_CDP_PORT="+port, "DSH_WORK_CDP_PAGE=/computer-control.html")
		b, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%v: %s", err, b)
		}
		return strings.TrimSpace(string(b)), nil
	}
	check := func() error {
		var other computerDisplay
		if err := client.Call(ctx, "ComputerWindowService", "Current", "workspace-2", nil, &other); err != nil || other.ID != "" || other.WindowID != 0 {
			return fmt.Errorf("other workspace received %+v, error: %v", other, err)
		}
		type stepSpec struct {
			name     string
			buttons  int
			selector string
		}
		steps := []stepSpec{
			{"bar", 2, ".computer-control-actions button:first-child"},
			{"watch", 4, ".computer-control-header button"},
			{"folded", 3, ".computer-control-actions button:first-child"},
			{"back", 2, ".computer-control-actions button:first-child"},
			{"lost", 1, ".button-primary"},
		}
		if live != nil {
			steps[len(steps)-1] = stepSpec{"stop", 4, ".button-primary"}
		}
		var cursorSeq uint64
		for _, step := range steps {
			for {
				if ctx.Err() != nil {
					return fmt.Errorf("%s: %w", step.name, ctx.Err())
				}
				result, e := run("eval", "shell", fmt.Sprintf("document.querySelectorAll('button').length === %d && innerWidth === (%d === 4 ? 348 : 460) && document.querySelector('main')?.scrollWidth <= innerWidth && document.querySelector('main')?.scrollHeight <= innerHeight", step.buttons, step.buttons))
				if e == nil && result == "true" {
					break
				}
				if ctx.Err() != nil {
					return fmt.Errorf("%s: %s %v", step.name, result, e)
				}
			}
			// An offscreen WebView2 can suspend compositor frames. Save the actual
			// rendered document for inspection without capturing the user's screen.
			raw, e := run("eval", "shell", "(() => { const root = document.documentElement.cloneNode(true); root.querySelectorAll('script').forEach(s => s.remove());return '<!doctype html>'+root.outerHTML })()")
			if e != nil {
				return e
			}
			var doc string
			if e := json.Unmarshal([]byte(raw), &doc); e != nil {
				return e
			}
			if e := os.WriteFile(filepath.Join(out, step.name+".html"), []byte(doc), 0600); e != nil {
				return e
			}
			if owner.IsVisible() != (step.name == "bar" || step.name == "back" || step.name == "lost") {
				return fmt.Errorf("workspace visibility incorrect at %s", step.name)
			}
			if live != nil && (step.name == "bar" || step.name == "watch") {
				if !t.Run(step.name, func(t *testing.T) { live(t, step.name) }) {
					return fmt.Errorf("native step %s failed", step.name)
				}
			}
			if live != nil {
				want := 0
				if step.name == "bar" || step.name == "back" {
					want = 2
				}
				deadline := time.Now().Add(time.Second)
				for layers := previewLayers(); layers != want; layers = previewLayers() {
					if time.Now().After(deadline) {
						return fmt.Errorf("%s: expected %d native preview layers, saw %d", step.name, want, layers)
					}
					time.Sleep(25 * time.Millisecond)
				}
				if want == 2 {
					// A static fallback can also create two HWNDs. Require a fresh
					// native cue through the same route the preview consumes.
					for {
						var d computerDisplay
						if err := client.Call(ctx, "ComputerWindowService", "Current", "workspace", nil, &d); err != nil {
							return err
						}
						m := d.Motion
						if d.Preview && d.Point && m != nil && m.Sequence > cursorSeq && m.X == d.X && m.Y == d.Y {
							if step.name == "bar" && m.Clicks != 1 || step.name == "back" && (m.FromX != 360 || m.FromY != 300 || m.ToX != 450) {
								return fmt.Errorf("%s: wrong cursor path: %+v", step.name, m)
							}
							cursorSeq = m.Sequence
							t.Logf("%s: native cursor %d: (%.0f,%.0f) → (%.0f,%.0f), clicks=%d", step.name, m.Sequence, m.FromX, m.FromY, m.ToX, m.ToY, m.Clicks)
							break
						}
						if time.Now().After(deadline) {
							return fmt.Errorf("%s: missing fresh native cursor: %+v", step.name, m)
						}
						time.Sleep(25 * time.Millisecond)
					}
				}
			}
			if _, e := run("eval", "shell", "document.querySelector('"+step.selector+"').click()"); e != nil {
				return e
			}
			if step.name == "bar" || step.name == "back" {
				for {
					var d computerDisplay
					if err := client.Call(ctx, "ComputerWindowService", "Current", "workspace", nil, &d); err != nil {
						return err
					}
					if d.Phase == "observing" {
						break
					}
					if ctx.Err() != nil {
						return fmt.Errorf("ready: %w", ctx.Err())
					}
					time.Sleep(20 * time.Millisecond)
				}
				w.SetSize(348, 196)
				if step.name == "back" {
					if owner.IsVisible() {
						return fmt.Errorf("second hide failed")
					}
					if closeSource != nil {
						closeSource()
						w.SetSize(460, 72)
					}
				}
			} else if step.name == "watch" {
				w.SetSize(460, 72)
			}
		}
		if live != nil {
			for !owner.IsVisible() || c.Control().ID != "" {
				if ctx.Err() != nil {
					return fmt.Errorf("stop did not release the controls and restore the workspace")
				}
				time.Sleep(25 * time.Millisecond)
			}
			result, err := run("eval", "shell", "document.querySelector('.button-primary')?.disabled && !document.querySelector('.computer-control-progress')")
			if err != nil || result != "true" {
				return fmt.Errorf("control did not settle after stopping: %s, %v", result, err)
			}
		}
		return nil
	}
	// These windows are queued before Run. WebView2 pumps native messages
	// during startup, so a visible HWND alone does not make GetZoom safe.
	var ownerReady, controlReady atomic.Bool
	owner.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) { ownerReady.Store(true) })
	w.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) { controlReady.Store(true) })
	a.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			defer a.Quit()
			for {
				visible := ownerReady.Load() && controlReady.Load() && application.InvokeSyncWithResult(func() bool {
					for _, window := range []*application.WebviewWindow{owner, w} {
						if window.NativeWindow() == nil {
							return false
						}
						if !window.IsVisible() {
							nativeui.ShowComputerOverlay(window, -24000, -24000, false)
						}
						if _, ok := visualFrame(uint64(uintptr(window.NativeWindow()))); !ok {
							return false
						}
					}
					return true
				})
				if visible {
					break
				}
				if ctx.Err() != nil {
					done <- fmt.Errorf("offscreen windows not ready")
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			go presenter.watch(ctx)
			presenter.refresh()
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-c.updates:
						presenter.refresh()
					}
				}
			}()
			done <- check()
			cancel()
			application.InvokeSync(func() {
				if presenter.panel != nil {
					presenter.panel.Close()
				}
			})
		}()
	})
	if err := a.Run(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
