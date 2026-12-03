//go:build darwin && cgo

package mac

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/local/dsh-work/internal/localipc"
	"github.com/local/dsh-work/internal/redact"
	"github.com/local/dsh-work/internal/supervisor"
	"golang.org/x/sys/unix"
)

const (
	directMaxLineBytes = 64 * 1024
	directMaxTailBytes = 8192
)

// directSupervisor owns child processes in dedicated macOS process groups when
// no signed CEF host publication is present (for example unpackaged dev runs).
type directSupervisor struct{}

func newDirectSupervisor() *directSupervisor {
	return &directSupervisor{}
}

func (s *directSupervisor) Start(ctx context.Context, plan supervisor.LaunchPlan, raw supervisor.RawOutputHandler) (supervisor.Worker, error) {
	if err := plan.Validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(plan.Executable) || !filepath.IsAbs(plan.WorkingDirectory) {
		return nil, errors.New("absolute macOS launch paths required")
	}

	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stderrRead, stderrWrite, err := os.Pipe()
	if err != nil {
		stdoutRead.Close()
		stdoutWrite.Close()
		return nil, err
	}

	cmd := exec.Command(plan.Executable, plan.Args...)
	cmd.Dir = plan.WorkingDirectory
	if plan.Env != nil {
		cmd.Env = make([]string, 0, len(plan.Env))
		for key, value := range plan.Env {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Stdout = stdoutWrite
	cmd.Stderr = stderrWrite
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		stdoutRead.Close()
		stdoutWrite.Close()
		stderrRead.Close()
		stderrWrite.Close()
		return nil, err
	}
	_ = stdoutWrite.Close()
	_ = stderrWrite.Close()

	pid := uint32(cmd.Process.Pid)
	started, startedErr := localipc.ProcessStarted(pid)
	startedErrText := ""
	if startedErr != nil {
		startedErrText = startedErr.Error()
	}

	w := &directWorker{
		cmd:          cmd,
		pid:          pid,
		pgid:         cmd.Process.Pid,
		started:      started,
		startedError: startedErrText,
		exited:       make(chan struct{}),
		events:       make(chan supervisor.OutputEvent, 128),
		readersDone:  make(chan struct{}),
	}

	w.readers.Add(2)
	go w.readStream(supervisor.StreamStdout, stdoutRead, raw)
	go w.readStream(supervisor.StreamStderr, stderrRead, raw)
	go func() {
		w.readers.Wait()
		close(w.events)
		close(w.readersDone)
	}()
	go w.wait()

	return w, nil
}

type directWorker struct {
	mu           sync.Mutex
	closeMu      sync.Mutex
	cmd          *exec.Cmd
	pid          uint32
	pgid         int
	started      uint64
	startedError string
	exited       chan struct{}
	events       chan supervisor.OutputEvent
	readers      sync.WaitGroup
	readersDone  chan struct{}
	stdout       string
	stderr       string
	exit         supervisor.ExitResult
	closed       bool
}

func (w *directWorker) readStream(stream supervisor.OutputStream, r *os.File, raw supervisor.RawOutputHandler) {
	defer w.readers.Done()
	defer r.Close()

	reader := bufio.NewReaderSize(r, directMaxLineBytes)
	var line []byte
	oversized := false

	flush := func() {
		if !oversized && len(line) > 0 {
			text := strings.TrimSuffix(string(line), "\r")
			if raw != nil {
				raw(stream, text)
			}
			redacted := redact.Secrets(text)
			w.mu.Lock()
			tail := &w.stdout
			if stream == supervisor.StreamStderr {
				tail = &w.stderr
			}
			*tail += redacted + "\n"
			if len(*tail) > directMaxTailBytes {
				*tail = (*tail)[len(*tail)-directMaxTailBytes:]
			}
			w.mu.Unlock()
			select {
			case w.events <- supervisor.OutputEvent{Stream: stream, Text: redacted}:
			default:
			}
		}
		line = line[:0]
		oversized = false
	}

	for {
		chunk, err := reader.ReadSlice('\n')
		for _, b := range chunk {
			if b == '\n' {
				flush()
			} else if len(line) < directMaxLineBytes && !oversized {
				line = append(line, b)
			} else {
				line = line[:0]
				oversized = true
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			if len(line) > 0 {
				flush()
			}
			if !errors.Is(err, io.EOF) {
				return
			}
			return
		}
	}
}

func (w *directWorker) wait() {
	err := w.cmd.Wait()
	exit := supervisor.ExitResult{Started: true}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exit.Code = exitErr.ExitCode()
			if exit.Code != 0 {
				exit.Err = err.Error()
			}
		} else {
			exit.Code = -1
			exit.Err = err.Error()
		}
	}
	w.mu.Lock()
	w.exit = exit
	w.mu.Unlock()
	close(w.exited)
}

func (w *directWorker) Events() <-chan supervisor.OutputEvent { return w.events }
func (w *directWorker) Exited() <-chan struct{}               { return w.exited }

func (w *directWorker) ExitResult() supervisor.ExitResult {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.exit
}

func (w *directWorker) RequestStop(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return signalProcessGroup(w.pgid, unix.SIGTERM)
}

func (w *directWorker) ForceStop(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return signalProcessGroup(w.pgid, unix.SIGKILL)
}

func (w *directWorker) WaitEmpty(ctx context.Context) error {
	select {
	case <-w.exited:
	case <-ctx.Done():
		return ctx.Err()
	}

	for !processGroupEmpty(w.pgid) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}

	select {
	case <-w.readersDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *directWorker) Diagnostics() supervisor.Diagnostics {
	w.mu.Lock()
	d := supervisor.Diagnostics{
		PID:                 w.pid,
		ProcessStarted:      w.started,
		ProcessStartedError: w.startedError,
		StdoutTail:          w.stdout,
		StderrTail:          w.stderr,
		Exit:                w.exit,
	}
	w.mu.Unlock()
	if !processGroupEmpty(w.pgid) {
		d.ActiveProcesses = 1
	}
	return d
}

func (w *directWorker) Close() error {
	w.closeMu.Lock()
	defer w.closeMu.Unlock()
	if w.closed {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	select {
	case <-w.exited:
		if !processGroupEmpty(w.pgid) {
			_ = w.ForceStop(ctx)
		}
	default:
		_ = w.ForceStop(ctx)
	}

	err := w.WaitEmpty(ctx)
	if err == nil {
		w.closed = true
	}
	return err
}

func signalProcessGroup(pgid int, sig unix.Signal) error {
	if pgid <= 0 {
		return nil
	}
	if err := unix.Kill(-pgid, sig); err != nil && !errors.Is(err, unix.ESRCH) {
		return err
	}
	return nil
}

func processGroupEmpty(pgid int) bool {
	if pgid <= 0 {
		return true
	}
	err := unix.Kill(-pgid, 0)
	return errors.Is(err, unix.ESRCH)
}
