//go:build darwin && arm64 && cgo && nativefixture && !server

package desktopapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/desktopclient"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// AppKit requires the initial thread. Run one engine per process, using
// Wails' real WKWebView, generated bindings and window identity.
var runMacControl = make(chan func())

func TestMain(m *testing.M) {
	if os.Getenv("DSH_WORK_TEST_WK_CONTROL") != "1" {
		os.Exit(m.Run())
	}
	go func() { os.Exit(m.Run()) }()
	run := <-runMacControl
	run()
	os.Exit(1)
}

func macNativeControlUI(t *testing.T, ctx context.Context, binding *app.AutomationService) func(string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	assets := filepath.Join(filepath.Dir(exe), "../Resources/dist")
	if _, err := os.Stat(filepath.Join(assets, "computer-control.html")); err != nil {
		t.Fatal(err)
	}
	ready := make(chan *application.WebviewWindow, 1)
	result := make(chan string, 1)
	start := func() {
		a := application.New(application.Options{
			Name: "E71 Control Test", Mac: application.MacOptions{ActivationPolicy: application.ActivationPolicyProhibited},
			Services: []application.Service{application.NewService(&desktopclient.AutomationService{Local: binding})},
			Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(os.DirFS(assets))},
			RawMessageHandler: func(w application.Window, msg string, _ *application.OriginInfo) {
				if w.Name() == "computer-control" {
					result <- msg
				}
			},
		})
		w := a.Window.NewWithOptions(application.WebviewWindowOptions{Name: "computer-control", URL: "/computer-control.html", Width: 460, Height: 72, Hidden: true, Frameless: true, DisableResize: true, InitialPosition: application.WindowXY, X: -24000, Y: -24000})
		w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { ready <- w })
		if err := a.Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	select {
	case runMacControl <- start:
	case <-time.After(2 * time.Second):
		t.Fatal("Run a single WKWebView engine per process")
	}
	var w *application.WebviewWindow
	select {
	case w = <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("WKWebView runtime did not start")
	}
	return func(label string) {
		t.Helper()
		width, height := 460, 72
		if label == "折叠" || label == "停止本轮" || label == "停止操作" {
			width, height = 348, 196
		}
		w.SetSize(width, height)
		if x, y := w.Size(); x != width || y != height {
			t.Fatalf("native window mismatch %dx%d", x, y)
		}
		w.ExecJS(fmt.Sprintf(`(async()=>{
          const width=%d,height=%d;
          let main;
          for(let i=0;i<30;i++){
            main=document.querySelector("main");
            if(main?.offsetHeight===height && Math.abs(innerWidth-width)<=1 && Math.abs(innerHeight-height)<=1) break;
            await new Promise(r=>setTimeout(r,50))
          }
          const dimensions=[innerWidth,innerHeight,main?.scrollWidth,main?.scrollHeight];
          const ok=main?.offsetHeight===height && main.scrollWidth<=main.clientWidth && main.scrollHeight<=main.clientHeight &&
            [...document.querySelectorAll("button")].every(b=>{const r=b.getBoundingClientRect();return r.left>=0 && r.top>=0 && r.right<=width && r.bottom<=height});
          const outcome=ok?await %s:dimensions;
          window._wails.invoke(JSON.stringify(outcome))
        })().catch(e=>window._wails.invoke(String(e)))`, width, height, macControlExpression(label)))
		select {
		case got := <-result:
			if got != "true" {
				t.Fatalf("WKWebView %q: %s", label, got)
			}
			t.Logf("WKWebView %dx%d action %q", width, height, label)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(9 * time.Second):
			t.Fatalf("no WKWebView response to %q", label)
		}
	}
}
