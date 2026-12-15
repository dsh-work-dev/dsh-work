package animator_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/animator"
	"github.com/local/dsh-work/internal/animator/animatortest"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

// Compile this test into bin/ beside the production animator. The witness
// remains off desktop; this test sends animation cues, never OS input.
func TestOwnedFeedback(t *testing.T) {
	root := os.Getenv("DSH_WORK_CUA_TEST_ROOT")
	if root == "" {
		t.Skip("start the owned CUA acceptance fixture first")
	}
	var state struct {
		PID    int
		Window uint64 `json:"window_id"`
		Width  int    `json:"clientWidth"`
		Height int    `json:"clientHeight"`
	}
	data, err := os.ReadFile(filepath.Join(root, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	h := w32.HWND(state.Window)
	if _, pid := w32.GetWindowThreadProcessId(h); pid != state.PID || pid == 0 || w32.GetClassName(h) != "OwnedCuaWitness" {
		t.Fatal("owned witness unavailable")
	}
	client := animator.New()
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	client.Post(map[string]any{"method": "configure", "reducedMotion": false})
	window := strconv.FormatUint(state.Window, 10)
	var overlay *animatortest.Overlay
	for _, cue := range []struct {
		gesture json.RawMessage
		y       int
	}{
		{json.RawMessage(`{"kind":"click","count":1,"holdMs":0}`), state.Height / 2},
		{json.RawMessage(`{"kind":"move"}`), state.Height * 4 / 5},
	} {
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
		err := client.Send(ctx, map[string]any{"method": "point", "owner": "test", "window": window, "timeoutMs": 350,
			"pointer": map[string]any{"x": state.Width / 2, "y": cue.y, "gesture": cue.gesture}})
		cancel()
		if err != nil && err != animator.ErrPending {
			t.Fatal(err)
		}
		t.Logf("point %d,%d %s input wait=%s pending=%t", state.Width/2, cue.y, cue.gesture, time.Since(start), err == animator.ErrPending)
		client.Post(map[string]any{"method": "settle", "window": window, "owner": "test"})
		overlay = animatortest.AssertShown(t, client, state.Window)
	}
	client.Post(map[string]any{"method": "clear", "owner": "test"})
	overlay.AssertCleared(t)
}
