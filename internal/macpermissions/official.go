package macpermissions

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// helperTimeout bounds one helper operation; the helper's own operation
// deadline is 30 s, so the transport waits slightly longer for its reply.
const helperTimeout = 45 * time.Second

// helperPackages lists the macOS provider packages a DSH runtime can ship,
// newest name first.
var helperPackages = []string{"dsh-cua-macos", "dsh-experimental-cua-macos"}

var errHelperClosed = errors.New("the Computer Use helper closed its connection")

// officialGuide drives the DSH helper's own permission guide through its
// stdio proxy, which attaches to the per-user shared helper service.
type officialGuide struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	lines  chan []byte
	mu     sync.Mutex
	nextID int
	closed bool
}

// helperExecutable resolves the published helper application inside the
// resolved DSH runtime and returns its bundle executable.
func helperExecutable(runtimePath string) (string, error) {
	if strings.TrimSpace(runtimePath) == "" {
		return "", unavailableError{UnavailableHelper}
	}
	arch := "darwin-arm64"
	if runtime.GOARCH == "amd64" {
		arch = "darwin-x64"
	}
	candidates := []string{runtimePath}
	if resolved, err := filepath.EvalSymlinks(runtimePath); err == nil && resolved != runtimePath {
		candidates = append(candidates, resolved)
	}
	for _, candidate := range candidates {
		dir := candidate
		if info, err := os.Stat(dir); err == nil && !info.IsDir() {
			dir = filepath.Dir(dir)
		} else if err != nil {
			dir = filepath.Dir(dir)
		}
		for range 8 {
			for _, pkg := range helperPackages {
				bin := filepath.Join(dir, "node_modules", "@deepseek-ai", pkg, "native", "bin", arch)
				if executable, ok := publishedHelper(bin); ok {
					return executable, nil
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", unavailableError{UnavailableHelper}
}

// publishedHelper reads the content-addressed receipt that selects the
// current helper generation.
func publishedHelper(binDir string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(binDir, "current.json"))
	if err != nil {
		return "", false
	}
	var receipt struct {
		Bundle string `json:"bundle"`
	}
	if json.Unmarshal(data, &receipt) != nil || receipt.Bundle == "" {
		return "", false
	}
	matches, err := filepath.Glob(filepath.Join(binDir, receipt.Bundle, "*.app"))
	if err != nil || len(matches) != 1 {
		return "", false
	}
	executable := filepath.Join(matches[0], "Contents", "MacOS", "dsh-cua-native")
	if info, err := os.Stat(executable); err != nil || info.IsDir() {
		return "", false
	}
	return executable, true
}

func startOfficialGuide(helper string) (*officialGuide, error) {
	cmd := exec.Command(helper)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	started := &officialGuide{cmd: cmd, stdin: stdin, lines: make(chan []byte, 8)}
	go func() {
		defer close(started.lines)
		reader := bufio.NewReader(stdout)
		for {
			line, err := reader.ReadBytes('\n')
			if len(bytes.TrimSpace(line)) > 0 {
				started.lines <- bytes.TrimRight(line, "\n")
			}
			if err != nil {
				return
			}
		}
	}()
	return started, nil
}

type helperReply struct {
	ID     string          `json:"id"`
	Type   string          `json:"type"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (g *officialGuide) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, errHelperClosed
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, helperTimeout)
		defer cancel()
	}
	g.nextID++
	id := strconv.Itoa(g.nextID)
	frame, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	if _, err := g.stdin.Write(append(frame, '\n')); err != nil {
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case line, ok := <-g.lines:
			if !ok {
				return nil, errHelperClosed
			}
			var reply helperReply
			if err := json.Unmarshal(line, &reply); err != nil {
				return nil, err
			}
			if reply.Type == "error" || reply.Error != nil {
				return nil, unavailableError{UnavailableGuide}
			}
			if reply.ID != id {
				continue
			}
			return reply.Result, nil
		}
	}
}

type helperStatus struct {
	Accessibility     bool `json:"accessibility"`
	ScreenRecording   bool `json:"screenRecording"`
	LaunchApplication struct {
		Name string `json:"name"`
		Path string `json:"path"`
	} `json:"launchApplication"`
}

func (g *officialGuide) decode(raw json.RawMessage, engine string) (Status, error) {
	var reported helperStatus
	if err := json.Unmarshal(raw, &reported); err != nil {
		return Status{}, unavailableError{UnavailableGuide}
	}
	status := Status{
		Supported: true, Engine: engine,
		Accessibility:   reported.Accessibility,
		ScreenRecording: reported.ScreenRecording,
	}
	if reported.LaunchApplication.Path != "" {
		status.Application = Application{
			Name: reported.LaunchApplication.Name,
			Path: reported.LaunchApplication.Path,
		}
		if status.Application.Name == "" {
			status.Application.Name = filepath.Base(reported.LaunchApplication.Path)
		}
	}
	return status, nil
}

func (g *officialGuide) status(ctx context.Context) (Status, error) {
	raw, err := g.call(ctx, "permissionStatus", map[string]any{})
	if err != nil {
		return Status{}, err
	}
	return g.decode(raw, EngineOfficial)
}

func (g *officialGuide) request(ctx context.Context, kind Kind, copy Copy) (Status, error) {
	interval := copy.PollIntervalMS
	if interval < 100 {
		interval = 1000
	}
	if interval > 60000 {
		interval = 60000
	}
	raw, err := g.call(ctx, "requestPermission", map[string]any{
		"permission":         string(kind),
		"settingsMessage":    copy.SettingsMessage,
		"instruction":        copy.Instruction,
		"backLabel":          copy.BackLabel,
		"finderLabel":        copy.FinderLabel,
		"unavailableMessage": copy.UnavailableMessage,
		"pollIntervalMs":     interval,
	})
	if err != nil {
		return Status{}, err
	}
	return g.decode(raw, EngineOfficial)
}

// probeOfficialStatus opens a short-lived helper connection, reads its
// permission status, and closes immediately so the helper app is not left
// running while the user toggles macOS Screen Recording in System Settings.
func probeOfficialStatus(ctx context.Context, helper string) (Status, error) {
	started, err := startOfficialGuide(helper)
	if err != nil {
		return Status{}, unavailableError{UnavailableHelper}
	}
	defer started.close()
	status, err := started.status(ctx)
	if err != nil {
		return Status{}, err
	}
	if status.Application.Path == "" {
		bundle := helperBundlePath(helper)
		if bundle != "" {
			status.Application = Application{Name: filepath.Base(bundle), Path: bundle}
		}
	}
	return status, nil
}

func helperBundlePath(executable string) string {
	// <bundle>.app/Contents/MacOS/dsh-cua-native -> <bundle>.app
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(executable)))
	if strings.HasSuffix(bundle, ".app") {
		return bundle
	}
	return ""
}

func (g *officialGuide) close() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	_ = g.stdin.Close()
	g.mu.Unlock()
	// The reader goroutine ends with the helper's stdout; drain it so a late
	// reply cannot block that goroutine forever.
	go func() {
		for range g.lines {
		}
	}()
	done := make(chan struct{})
	go func() {
		_ = g.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		if g.cmd.Process != nil {
			_ = g.cmd.Process.Kill()
		}
		<-done
	}
}
