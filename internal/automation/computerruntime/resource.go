package computerruntime

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/automation/browsernative"
	"github.com/local/dsh-work/internal/supervisor"
	"github.com/local/dsh-work/internal/workeripc"
)

//go:embed adapter.mjs auv.mjs cua-schemas.json
var sources embed.FS

type Runtime struct {
	Node, Dependencies, Driver string
	Environment                map[string]string
}
type Config struct {
	Supervisor supervisor.Adapter
	Root       string
	Resolve    func(context.Context, string) (Runtime, error)
}
type envelope struct {
	Kind   string                    `json:"kind"`
	ID     uint64                    `json:"id"`
	Result json.RawMessage           `json:"result"`
	Error  string                    `json:"error"`
	Fatal  bool                      `json:"fatal,omitempty"`
	Point  *automation.ComputerPoint `json:"point,omitempty"`
}
type resource struct {
	ctx         context.Context
	cancel      context.CancelFunc
	ipc         *workeripc.Transport
	conn        net.Conn
	worker      supervisor.Worker
	dir         string
	initMu      sync.Mutex
	writeMu, mu sync.Mutex
	sequence    uint64
	pending     map[uint64]chan envelope
	ready       chan envelope
	done        chan struct{}
	once        sync.Once
	closeOnce   sync.Once
	err         error
	closeErr    error
}

func NewFactory(c Config) automation.ComputerFactory {
	return func(parent context.Context, engine string) (_ automation.Resource, err error) {
		if c.Supervisor == nil || c.Resolve == nil {
			return nil, automation.ErrUnavailable
		}
		runtime, err := c.Resolve(parent, engine)
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(runtime.Node) || !filepath.IsAbs(runtime.Dependencies) || engine != "cua-driver" && engine != "auv" || !filepath.IsAbs(runtime.Driver) {
			return nil, automation.ErrUnavailable
		}
		ctx, cancel := context.WithCancel(parent)
		r := &resource{ctx: ctx, cancel: cancel, pending: map[uint64]chan envelope{}, ready: make(chan envelope, 1), done: make(chan struct{})}
		r.initMu.Lock()
		defer func() {
			r.initMu.Unlock()
			if err != nil {
				r.Close()
			}
		}()
		if err = os.MkdirAll(c.Root, 0700); err != nil {
			return nil, err
		}
		r.dir, err = os.MkdirTemp(c.Root, "desktop-")
		if err != nil {
			return nil, err
		}
		source, _ := sources.ReadFile("adapter.mjs")
		if err = os.WriteFile(filepath.Join(r.dir, "adapter.mjs"), source, 0600); err != nil {
			return nil, err
		}
		auv, _ := sources.ReadFile("auv.mjs")
		if err = os.WriteFile(filepath.Join(r.dir, "auv.mjs"), auv, 0600); err != nil {
			return nil, err
		}
		r.ipc, err = workeripc.New()
		if err != nil {
			return nil, err
		}
		if err = r.ipc.PrepareNativeClient(r.dir); err != nil {
			return nil, err
		}
		env := map[string]string{}
		for _, kv := range os.Environ() {
			k, v, ok := strings.Cut(kv, "=")
			u := strings.ToUpper(k)
			if ok && !strings.Contains(u, "TOKEN") && !strings.Contains(u, "SECRET") && !strings.Contains(u, "PASSWORD") && !strings.Contains(u, "API_KEY") && u != "NODE_OPTIONS" {
				env[k] = v
			}
		}
		for k, v := range runtime.Environment {
			env[k] = v
		}
		for k, v := range r.ipc.ChildEnvironment() {
			env[k] = v
		}
		r.worker, err = c.Supervisor.Start(ctx, supervisor.LaunchPlan{GenerationID: filepath.Base(r.dir), Executable: runtime.Node, Args: []string{filepath.Join(r.dir, "adapter.mjs")}, Env: env, WorkingDirectory: r.dir, ExpectedOrigin: workeripc.Origin}, nil)
		if err != nil {
			return nil, err
		}
		go func() {
			for range r.worker.Events() {
			}
		}()
		bounded, stop := context.WithTimeout(ctx, 20*time.Second)
		defer stop()
		r.conn, err = connectComputerProcess(bounded, r.ipc, r.worker)
		if err != nil {
			return nil, err
		}
		go r.receive()
		schema, _ := sources.ReadFile("cua-schemas.json")
		if err = r.write(map[string]any{"kind": "init", "engine": engine, "dependencies": runtime.Dependencies, "driver": runtime.Driver, "schemas": json.RawMessage(schema)}); err != nil {
			return nil, err
		}
		select {
		case m := <-r.ready:
			if m.Error != "" {
				return nil, errors.New(m.Error)
			}
		case <-bounded.Done():
			return nil, bounded.Err()
		case <-r.done:
			return nil, r.failure()
		}
		go func() {
			select {
			case <-ctx.Done():
				r.Close()
			case <-r.worker.Exited():
				r.fail(errors.New("COMPUTER_ENGINE_EXITED"))
			case <-r.done:
			}
		}()
		return r, nil
	}
}

func connectComputerProcess(ctx context.Context, ipc *workeripc.Transport, worker supervisor.Worker) (net.Conn, error) {
	if runtime.GOOS != "darwin" {
		return ipc.Connect(ctx)
	}
	pinned, ok := worker.(interface{ PrivateConnectionProcess() (uint32, uint64) })
	if !ok {
		return nil, errors.New("MAC_COMPUTER_OWNER_REQUIRED")
	}
	pid, started := pinned.PrivateConnectionProcess()
	return ipc.ConnectProcessInstance(ctx, pid, started)
}
func (r *resource) write(v any) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if r.conn == nil {
		return automation.ErrUnavailable
	}
	r.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	defer r.conn.SetWriteDeadline(time.Time{})
	return browsernative.WriteWireMessage(r.conn, v)
}
func (r *resource) receive() {
	for {
		var m envelope
		if e := browsernative.ReadWireMessage(r.conn, &m); e != nil {
			r.fail(e)
			return
		}
		switch m.Kind {
		case "ready":
			select {
			case r.ready <- m:
			default:
				r.fail(errors.New("COMPUTER_DUPLICATE_READY"))
				return
			}
		case "result", "point":
			if m.Fatal {
				r.fail(errors.New(m.Error))
			}
			r.mu.Lock()
			ch := r.pending[m.ID]
			r.mu.Unlock()
			if ch != nil {
				select {
				case ch <- m:
				default:
				}
			}
		default:
			r.fail(errors.New("COMPUTER_ADAPTER_INVALID_MESSAGE"))
			return
		}
	}
}
func (r *resource) Execute(ctx context.Context, tool string, args map[string]any) (any, error) {
	return r.ExecuteWithPoint(ctx, tool, args, nil)
}

func (r *resource) ExecuteWithPoint(ctx context.Context, tool string, args map[string]any, point func(context.Context, automation.ComputerPoint) error) (any, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	select {
	case <-r.done:
		return nil, r.failure()
	default:
	}
	r.mu.Lock()
	r.sequence++
	id := r.sequence
	ch := make(chan envelope, 1)
	r.pending[id] = ch
	r.mu.Unlock()
	defer func() { r.mu.Lock(); delete(r.pending, id); r.mu.Unlock() }()
	if e := r.write(map[string]any{"kind": "call", "id": id, "tool": tool, "arguments": args, "observePoint": point != nil}); e != nil {
		r.fail(e)
		return nil, e
	}
	timer := time.NewTimer(35 * time.Second)
	defer timer.Stop()
	for {
		select {
		case m := <-ch:
			if ctx.Err() != nil {
				if m.Kind == "point" {
					r.fail(ctx.Err())
				}
				return nil, ctx.Err()
			}
			if m.Kind == "point" {
				if point == nil || m.Point == nil {
					r.fail(errors.New("COMPUTER_ADAPTER_INVALID_POINT"))
					return nil, r.failure()
				}
				if err := point(ctx, *m.Point); err != nil {
					r.fail(err)
					return nil, err
				}
				point = nil
				if ctx.Err() != nil || r.ctx.Err() != nil {
					r.fail(automation.ErrRevoked)
					return nil, automation.ErrRevoked
				}
				if err := r.write(map[string]any{"kind": "resume", "id": id}); err != nil {
					r.fail(err)
					return nil, err
				}
				continue
			}
			if m.Error != "" {
				return nil, errors.New(m.Error)
			}
			var v any
			e := json.Unmarshal(m.Result, &v)
			return v, e
		case <-ctx.Done():
			r.fail(ctx.Err())
			return nil, ctx.Err()
		case <-r.done:
			return nil, r.failure()
		case <-timer.C:
			r.fail(errors.New("COMPUTER_ACTION_TIMEOUT"))
			return nil, r.failure()
		}
	}
}
func (r *resource) failure() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	return errors.New("COMPUTER_ENGINE_CLOSED")
}
func (r *resource) fail(e error) {
	r.mu.Lock()
	if r.err == nil {
		r.err = e
	}
	r.mu.Unlock()
	r.cancel()
	r.once.Do(func() { close(r.done) })
	go r.Close()
}
func (r *resource) Close() error {
	r.cancel()
	r.once.Do(func() { close(r.done) })
	r.initMu.Lock()
	defer r.initMu.Unlock()
	r.closeOnce.Do(func() {
		if r.conn != nil {
			_ = r.conn.Close()
		}
		if r.ipc != nil {
			_ = r.ipc.Close()
		}
		if r.worker != nil {
			if runtime.GOOS == "darwin" {
				r.closeErr = joinMacComputerWorker(r.worker)
			} else {
				ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				r.closeErr = errors.Join(r.worker.ForceStop(ctx), r.worker.WaitEmpty(ctx), r.worker.Close())
			}
		}
		if r.closeErr == nil && r.dir != "" {
			r.closeErr = os.RemoveAll(r.dir)
		}
	})
	return r.closeErr
}

func joinMacComputerWorker(worker supervisor.Worker) error {
	wait, stop := context.WithTimeout(context.Background(), 2*time.Second)
	err := worker.WaitEmpty(wait)
	stop()
	if err != nil {
		force, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		signalErr := worker.ForceStop(force)
		if err := worker.WaitEmpty(force); err != nil {
			return errors.Join(signalErr, err)
		}
	}
	return worker.Close()
}

func (r *resource) AutomationTerminal() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}
