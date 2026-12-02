//go:build windows && amd64

package embeddedbrowser_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/local/dsh-work/internal/app"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/embeddedbrowser"
	win "github.com/local/dsh-work/internal/platform/windows"
	"golang.org/x/sys/windows"
)

// This intentionally exercises the real out-of-process HWND and its admitted
// route. The offscreen parent does not prove DSH's whole-window composition.
func TestLiveWindowsUnderlayKeepsFramesAndRetiresInput(t *testing.T) {
	exe := os.Getenv("DSH_WORK_CEF_TEST_EXECUTABLE")
	if exe == "" {
		t.Skip("requires actual CEF")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var frames atomic.Int64
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/frame" {
			n, _ := strconv.ParseInt(r.URL.Query().Get("n"), 10, 64)
			frames.Store(n)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><body>Frame 0<script>
		let n=0; function frame(){ document.body.firstChild.textContent='Frame '+(++n);
		fetch('/frame?n='+n).then(()=>requestAnimationFrame(frame)); } requestAnimationFrame(frame);
		</script>`)
	}))
	defer page.Close()
	parent, peer, closeParent := policyParent(t)
	defer closeParent()
	acquire := func(dir string) (io.Closer, error) {
		return app.AcquireManagerProcessLock(filepath.Join(dir, "instance.json"))
	}
	store, err := embeddedbrowser.OpenInstanceStore(filepath.Join(t.TempDir(), "instances"), acquire)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	adapter := &policyAdapter{Adapter: win.NewJobObjectAdapter()}
	registry, err := embeddedbrowser.NewInstancePresenterRegistry(embeddedbrowser.InstanceRegistryConfig{
		Store: store, AcquireProfile: acquire,
		StartBroker: func(ctx context.Context, instance embeddedbrowser.InstanceConfig) (*embeddedbrowser.Broker, error) {
			return embeddedbrowser.Start(ctx, embeddedbrowser.Config{Executable: exe, Profile: instance.Profile, Supervisor: adapter})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer registry.Close()
	const surface, slot = "window", "dsh/browser"
	admission, err := registry.RegisterInstanceWindow(ctx, peer, "underlay-live", surface, parent)
	if err != nil {
		t.Fatal(err)
	}
	present := func(url string, revision uint64) embeddedbrowser.ViewState {
		t.Helper()
		state, err := registry.Update(ctx, peer, surface, parent, admission.Lease, slot, url,
			embeddedbrowser.SlotBounds{X: 100, Y: 75, Width: 500, Height: 320}, 1, true, revision)
		if err != nil || !state.Visible {
			t.Fatalf("failed to present live guest: %+v %v", state, err)
		}
		return state
	}
	waitFrames := func(after int64) int64 {
		t.Helper()
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			if n := frames.Load(); n > after {
				return n
			}
			select {
			case <-tick.C:
			case <-ctx.Done():
				t.Fatalf("no further frame after %d: %v", after, ctx.Err())
			}
		}
	}
	state := present(page.URL, 1)
	waitFrames(0)
	for state.State != "ready" {
		select {
		case <-ctx.Done():
			t.Fatalf("browser view was not admitted after the first frame: %+v %v", state, ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
		state, err = registry.State(ctx, peer, surface, slot)
		if err != nil {
			t.Fatal(err)
		}
	}
	target, err := registry.OwnedWindowViewTarget(peer, surface, parent, admission.Lease, slot, state.Lease)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := target.OwnedIdentity(ctx)
	if err != nil {
		t.Fatal(err)
	}
	finish, err := target.BeginOwnedCall(ctx, automation.OwnedBrowserCall{Identity: identity, Token: "before-occlusion"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if finish != nil {
			_ = finish()
		}
	}()
	user := windows.NewLazySystemDLL("user32.dll")
	hitPoint := user.NewProc("ChildWindowFromPointEx")
	hit := func() uintptr {
		// POINT passed by value on Windows amd64. Skip invisible and disabled children.
		// Coordinates are safely inside the acknowledged native rectangle at any fixture DPI.
		p := state.Bounds
		point := uintptr(uint32(p.X+p.Width/2)) | uintptr(uint32(p.Y+p.Height/2))<<32
		hwnd, _, _ := hitPoint.Call(parent, point, 3)
		return hwnd
	}
	guest := hit()
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(guest, uintptr(unsafe.Pointer(&pid)))
	if guest == 0 || pid != adapter.worker.Diagnostics().PID {
		t.Fatalf("initial hit did not identify the CEF broker child: HWND %x PID %d", guest, pid)
	}
	if err := registry.OccludeNative(ctx, peer, surface); err != nil {
		t.Fatal(err)
	}
	covered, err := registry.State(ctx, peer, surface, slot)
	show, _, _ := user.NewProc("IsWindowVisible").Call(guest)
	enable, _, _ := user.NewProc("IsWindowEnabled").Call(guest)
	if err != nil || covered.Visible || !covered.RetainedPixels || covered.Epoch == state.Epoch ||
		show == 0 || enable != 0 || hit() != parent {
		t.Fatalf("occlusion did not preserve native pixels and return hits to parent: %+v visible=%d enabled=%d hit=%x err=%v",
			covered, show, enable, hit(), err)
	}
	// Require several fresh animation callbacks after the native ACK, not
	// just a single HTTP request that may have been in flight before it.
	before := frames.Load()
	after := waitFrames(before + 2)
	t.Logf("same native child %x remains visible and disabled; covered frames advanced %d -> %d", guest, before, after)
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	finish = nil
	restored := present("", 2)
	if restored.Epoch == covered.Epoch || hit() != guest {
		t.Fatalf("presentation did not restore the same native hit and advance the epoch: %+v hit=%x", restored, hit())
	}
	current, err := target.OwnedIdentity(ctx)
	if err != nil || current.Document != identity.Document || current.PresentationEpoch == identity.PresentationEpoch {
		t.Fatalf("restore did not preserve document and renew presentation: %+v %v", current, err)
	}
	if end, err := target.BeginOwnedCall(ctx, automation.OwnedBrowserCall{Identity: identity, Token: "stale-presentation"}); err == nil {
		_ = end()
		t.Fatal("stale presentation identity was admitted after restore")
	}
	finish, err = target.BeginOwnedCall(ctx, automation.OwnedBrowserCall{Identity: current, Token: "current-presentation"})
	if err != nil {
		t.Fatal("fresh presentation identity was rejected", err)
	}
}
