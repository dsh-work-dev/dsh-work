//go:build darwin && arm64 && cgo && nativefixture && !server

package desktopapp

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/app"
)

// WKWebView has no CDP port. Serve the production control entry to a private
// headless Chromium profile. Only the two computer-control bindings are routed
// to the live service, and only for this instance of the acceptance test.
func macControlUI(t *testing.T, ctx context.Context, binding *app.AutomationService) func(string) {
	t.Helper()
	if os.Getenv("DSH_WORK_TEST_WK_CONTROL") == "1" {
		return macNativeControlUI(t, ctx, binding)
	}
	key := rand.Text()
	mux := http.NewServeMux()
	assets := http.FileServer(http.Dir("../../frontend/dist"))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("launch") == key {
			http.SetCookie(w, &http.Cookie{Name: "launch", Value: key, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
		assets.ServeHTTP(w, r)
	})
	mux.HandleFunc("POST /wails/runtime", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("launch")
		if err != nil || cookie.Value != key || r.Header.Get("Origin") != "http://"+r.Host {
			http.Error(w, "forbidden", 403)
			return
		}
		var req struct {
			Args struct {
				MethodID uint32
				Args     []string
			}
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
			http.Error(w, "invalid call", 400)
			return
		}
		current := app.LocalClientContext(r.Context(), "computer-control")
		var value any
		switch req.Args.MethodID {
		case 4069882317:
			value, err = binding.GetComputerControl(current)
		case 4118683913:
			a := req.Args.Args
			if len(a) != 2 || (a[1] != "ready" && a[1] != "observe" && a[1] != "fold" && a[1] != "return" && a[1] != "stop") {
				http.Error(w, "unexpected action", 400)
				return
			}
			err = binding.ComputerViewAction(current, a[0], a[1])
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(value)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	profile := t.TempDir()
	chrome := exec.CommandContext(ctx, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "--headless=new", "--disable-background-networking", "--no-first-run", "--no-default-browser-check", "--user-data-dir="+profile, "--remote-debugging-port=0", server.URL+"/computer-control.html?launch="+key)
	if err := chrome.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { chrome.Process.Kill(); chrome.Wait() })
	port := ""
	for deadline := time.Now().Add(8 * time.Second); port == "" && time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
		port, _, _ = strings.Cut(string(b), "\n")
	}
	if port == "" {
		t.Fatal("CDP port unavailable")
	}
	return func(label string) {
		t.Helper()
		// An empty label checks the disabled post-stop state.
		expr := macControlExpression(label)
		bounded, stop := context.WithTimeout(ctx, 7*time.Second)
		defer stop()
		cmd := exec.CommandContext(bounded, "node", "../../scripts/dev-cdp.mjs", "eval", "shell", expr)
		cmd.Env = append(os.Environ(), "DSH_WORK_CDP_PAGE=/computer-control.html", "DSH_WORK_CDP_PORT="+port, "DSH_WORK_WEBVIEW_DEBUG_PORT="+port)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "true" {
			t.Fatalf("control %q: %v %s", label, err, out)
		}
		if label != "" {
			t.Logf("CDP clicked %q", label)
		} else {
			t.Log("CDP verified inactive controls")
		}
	}
}

func macAgentPanel(t *testing.T, ctx context.Context, w macWitness) func(computerDisplay) {
	t.Helper()
	path := buildMacPreview(t, ctx)
	cmd := exec.CommandContext(ctx, path, fmt.Sprint(w.PID), fmt.Sprint(w.Window), "../animator/agent-pointer.png", "--agent")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close(); cmd.Wait() })
	lines := bufio.NewScanner(out)
	return func(d computerDisplay) {
		t.Helper()
		if d.ID != "" && (d.PID != w.PID || d.WindowID != w.Window) {
			t.Fatal("preview target changed")
		}
		op := "restore"
		if d.Preview {
			op = "preview"
		} else if d.Phase == "hiding" {
			op = "hide"
		} else if d.ID != "" {
			t.Fatal("unexpected workspace phase", d.Phase)
		}
		if _, err := fmt.Fprintln(in, op, d.X, d.Y); err != nil || !lines.Scan() || lines.Text() != op {
			t.Fatalf("AppKit workspace: %s failed %v %v", op, err, lines.Err())
		}
		t.Log("AppKit workspace", op)
	}
}

func macControlExpression(label string) string {
	return fmt.Sprintf(`(async()=>{const name=%q;
    for(let i=0;i<100;i++){
      const buttons=[...document.querySelectorAll('button')];
      if(!name && buttons.length===1 && buttons[0].disabled) return true;
      const b=buttons.find(b=>(b.ariaLabel||b.innerText)===name);
      if(name && b && !b.disabled && b.getClientRects().length){b.click();return true}
      await new Promise(resolve=>setTimeout(resolve,30))
    }
    return [...document.querySelectorAll('button')].map(b=>b.ariaLabel||b.innerText)
  })()`, label)
}
