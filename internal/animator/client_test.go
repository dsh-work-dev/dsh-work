//go:build windows || darwin

package animator

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Exercise the built helper on its real pipes. A null window never draws on
// the desktop, but still traverses both platforms' gesture parsers.
func TestBundledProtocol(t *testing.T) {
	name := "dsh-cua-animator"
	if runtime.GOOS == "windows" {
		name = filepath.Join("animator", name+".exe")
	}
	path, err := filepath.Abs(filepath.Join("..", "..", "bin", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		t.Skip("build the native animator first")
	} else if err != nil {
		t.Fatal(err)
	}
	c := &Client{path: path}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, request := range []map[string]any{
		{"method": "configure", "reducedMotion": true},
		{"method": "point", "owner": "test", "window": "0", "timeoutMs": 400, "pointer": map[string]any{
			"x": 5, "y": 8, "gesture": map[string]any{"kind": "click", "count": 1, "holdMs": 0},
		}},
		{"method": "settle", "owner": "test", "window": "0"},
		{"method": "clear", "owner": "test"},
	} {
		if err := c.Send(ctx, request); err != nil {
			t.Fatalf("%v: %v", request["method"], err)
		}
	}
	if err := c.Send(ctx, map[string]any{"method": "configure"}); err == nil {
		t.Fatal("configure without reducedMotion should be refused")
	}
}
