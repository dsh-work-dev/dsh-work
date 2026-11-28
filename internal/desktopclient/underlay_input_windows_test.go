//go:build windows

package desktopclient

import (
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"github.com/local/dsh-work/internal/embeddedbrowser"
	"golang.org/x/sys/windows"
)

func TestUnderlayFenceInterceptsFollowingInputBeforeCommit(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	create := underlayUser32.NewProc("CreateWindowExW")
	destroy := underlayUser32.NewProc("DestroyWindow")
	class, _ := windows.UTF16PtrFromString("STATIC")
	// Owned offscreen fixture, never activated. Only its pressed-message
	// entry and native hit lookup are exercised; no desktop cursor movement.
	parent, _, err := create.Call(0x08000000, uintptr(unsafe.Pointer(class)), 0, 0x90000000, uintptr(uint32(0xffff8300)), 0, 640, 480, 0, 0, 0, 0)
	if parent == 0 {
		t.Fatal(err)
	}
	defer func() {
		destroy.Call(parent)
		if _, ok := underlayFences.Load(parent); ok {
			t.Error("destroying the parent retained its input fence")
		}
	}()
	guest, _, err := create.Call(0, uintptr(unsafe.Pointer(class)), 0, 0x50000100, 40, 140, 320, 240, parent, 0, 0, 0)
	if guest == 0 {
		t.Fatal(err)
	}
	bounds := embeddedbrowser.PixelBounds{X: 40, Y: 140, Width: 320, Height: 240}
	fence, err := installUnderlayFence(parent)
	if err != nil {
		t.Fatal(err)
	}
	fence.ack["browser-a"] = bounds
	fence.ack["different-pane"] = embeddedbrowser.PixelBounds{X: 480, Y: 140, Width: 120, Height: 240}
	fence.regions = []underlaySwitchPixels{{key: "a", control: embeddedbrowser.PixelBounds{X: 40, Y: 80, Width: 320, Height: 30}, pane: embeddedbrowser.PixelBounds{X: 40, Y: 80, Width: 440, Height: 330}}}
	point := func(x, y uint32) uintptr { return uintptr(x) | uintptr(y)<<32 }
	hit := func(x, y uint32) uintptr {
		h, _, _ := underlayUser32.NewProc("ChildWindowFromPointEx").Call(parent, point(x, y), 3)
		return h
	}
	press := func(x, y uintptr) {
		underlayUser32.NewProc("SendMessageW").Call(parent, underlayWMLButtonDown, 1, x|y<<16)
	}
	if got := hit(120, 200); got != guest {
		t.Fatalf("precondition: expected CEF stand-in %x, hit %x", guest, got)
	}
	press(13, 93)
	if len(fence.active) != 0 {
		t.Fatal("a press outside the tab strip armed the fence")
	}
	fence.proposed["in-flight"] = embeddedbrowser.PixelBounds{X: 40, Y: 140, Width: 420, Height: 240}
	press(130, 93)
	first := fence.press
	if len(fence.active) != 1 || hit(120, 200) != fence.shield || hit(420, 200) != fence.shield {
		t.Fatal("the first strip press left the stale browser reachable")
	}
	press(130, 93)
	second := fence.press
	if second <= first || fence.claim(130, 93, "first") != first || fence.retirement(first) != nil || hit(120, 200) != fence.shield {
		t.Fatal("the first claim at the same position cannot retire the newer press")
	}
	if fence.claim(130, 93, "second") != second || fence.claim(130, 93, "second") != second {
		t.Fatal("second press lost its receipt")
	}
	if got := fence.retirement(second); !slices.Equal(got, []string{"browser-a", "in-flight"}) {
		t.Fatalf("wrong affected slots: %v", got)
	}
	if got := fence.retirement(second); len(got) != 2 {
		t.Fatal("retirement must stay retryable until native hide succeeds")
	}
	// Start a second pane before A's selection commits. Completing B must
	// not expose A, even if the B confirmation arrives first.
	fence.regions = append(fence.regions, underlaySwitchPixels{key: "b", control: embeddedbrowser.PixelBounds{X: 480, Y: 80, Width: 120, Height: 30}, pane: embeddedbrowser.PixelBounds{X: 480, Y: 80, Width: 120, Height: 330}})
	press(500, 93)
	other := fence.press
	if fence.claim(500, 93, "other") != other || !slices.Equal(fence.retirement(other), []string{"different-pane"}) {
		t.Fatal("B lost pane identity")
	}
	if ok, err := fence.release(other); err != nil || !ok {
		t.Fatal("B failed independently of A", err)
	}
	if hit(120, 200) != fence.shield || hit(500, 200) != parent {
		t.Fatal("B release invalidated A's shield or left B fenced")
	}

	if ok, err := fence.release(second); err != nil || !ok || hit(120, 200) != guest {
		t.Fatal("the current acknowledgement did not restore native hit testing")
	}
}
