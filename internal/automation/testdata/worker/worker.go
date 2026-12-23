//go:build windows || (darwin && arm64 && nativefixture)

// Package worker starts the pinned DSH web profile on a private pipe for integration tests.
package worker

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/hostplugins"
	"github.com/local/dsh-work/internal/workeripc"
)

type Fixture struct {
	CallFor   func(*testing.T, string, string, string) string
	Call      func(action, id, extra string) string
	Reconnect func()
	Kill      func() error
}

func Start(t *testing.T, parent context.Context, home, generation string, config, opts map[string]string, official bool, start func(context.Context, string, http.RoundTripper)) Fixture {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(root, "tools/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js")
	opts["token"], opts["cli"], opts["cwd"] = config["token"], cli, home
	ctx, cancel := context.WithCancel(parent)
	t.Cleanup(cancel)
	overlay := hostplugins.NewOverlay(filepath.Join(home, "plugins"), "development")
	patch, err := overlay.Prepare(generation, map[string]map[string]string{"shell": {"generation": generation}, "automation": config}, hostplugins.OfficialCUAPatch(cli, official)...)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	var patches []any
	if err := json.Unmarshal(data, &patches); err != nil {
		t.Fatal(err)
	}
	fixture := (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(filepath.Join(root, "internal/automation/testdata/worker-fixture.mjs"))}).String()
	patches = append(patches, map[string]any{"insert": []any{map[string]any{"id": "automation-fixture", "name": fixture, "config": opts}}})
	data, err = json.Marshal(patches)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(patch, data, 0600); err != nil {
		t.Fatal(err)
	}
	carrier, err := workeripc.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { carrier.Close() })
	patch, err = carrier.Prepare(filepath.Join(home, "carrier"), cli, patch)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "node", cli, "--profile", "web", "--patch", patch, "--host", "127.0.0.1", "--port", "1", "--no-open")
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "DSH_HOME="+filepath.Join(home, "dsh-home"))
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	urls := make(chan string, 1)
	logs := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		pattern := regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+/\?token=[A-Za-z0-9_-]+`)
		var lines []string
		for scanner.Scan() {
			line := scanner.Text()
			if u := pattern.FindString(line); u != "" {
				select {
				case urls <- u:
				default:
				}
			}
			if len(lines) < 60 {
				lines = append(lines, pattern.ReplaceAllString(line, "[Worker URL]"))
			}
		}
		logs <- strings.Join(lines, "\n")
	}()
	var auth string
	select {
	case auth = <-urls:
	case <-done:
		t.Fatalf("Worker exited: %s", <-logs)
	case <-ctx.Done():
		t.Fatal("Worker startup timed out")
	}
	connect := func() { start(ctx, auth, carrier.HTTP) }
	connect()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: carrier.HTTP, Jar: jar, Timeout: 40 * time.Second}
	resp, err := client.Get(auth)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	call := func(t *testing.T, action, id, extra string) string {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, "GET", workeripc.Origin+"/__dshwork/automation-fixture?action="+action+"&id="+id+extra, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("X-DSH-Work-Token", config["token"])
		resp, e := client.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 200 {
			t.Fatalf("fixture HTTP %d: %s", resp.StatusCode, data)
		}
		return string(data)
	}

	return Fixture{Call: func(action, id, extra string) string { return call(t, action, id, extra) }, CallFor: call, Reconnect: connect, Kill: cmd.Process.Kill}
}
