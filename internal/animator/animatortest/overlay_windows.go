// Package animatortest verifies the native overlay independently of its pipe
// acknowledgement. The animator acknowledges even when nothing was drawn.
package animatortest

import (
	"testing"
	"time"
	"unsafe"

	"github.com/local/dsh-work/internal/animator"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

type Overlay struct {
	pointer, border w32.HWND
	client          *animator.Client
	pid             int
}

var dwmFrame = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")

func frame(h w32.HWND) w32.RECT {
	var r w32.RECT
	if status, _, _ := dwmFrame.Call(uintptr(h), 9, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); status != 0 {
		return *w32.GetWindowRect(h)
	}
	return r
}

// AssertShown checks the click-through layers directly above the owned window
// after settle. Read titles and bounds only for this client's child process.
func AssertShown(t testing.TB, client *animator.Client, windowID uint64) *Overlay {
	t.Helper()
	h := w32.HWND(windowID)
	target := frame(h)
	if w32.GetClassName(h) != "OwnedCuaWitness" || target.Right <= target.Left || target.Bottom <= target.Top {
		t.Fatal("expected the owned CUA acceptance window")
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		pid := client.PID()
		if pid == 0 {
			continue
		}
		above := func(anchor w32.HWND, title string) w32.HWND {
			layer := w32.GetWindow(anchor, w32.GW_HWNDPREV)
			if _, owner := w32.GetWindowThreadProcessId(layer); owner != pid || !w32.IsWindowVisible(layer) || w32.GetWindowText(layer) != title || frame(layer) != target {
				return 0
			}
			const style = w32.WS_EX_TRANSPARENT | w32.WS_EX_NOACTIVATE
			if w32.GetWindowLong(layer, w32.GWL_EXSTYLE)&style != style {
				t.Fatalf("%s can intercept user input", title)
			}
			return layer
		}
		if border := above(h, "DSH window border"); border != 0 {
			if pointer := above(border, "DSH window pointer"); pointer != 0 {
				t.Logf("animator pid=%d target=%d frame=%+v pointer=%d border=%d", pid, windowID, target, pointer, border)
				return &Overlay{pointer, border, client, pid}
			}
		}
	}
	t.Fatalf("missing native pointer/border over target=%d frame=%+v animator pid=%d", windowID, target, client.PID())
	return nil
}

// AssertCleared verifies a real owner clear, not cleanup due to process exit.
func (o *Overlay) AssertCleared(t testing.TB) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if o.client.PID() != o.pid {
			t.Fatal("animator exited before releasing the overlay")
		}
		if !w32.IsWindow(o.pointer) && !w32.IsWindow(o.border) {
			return
		}
	}
	t.Fatal("native overlay persisted after clear")
}
