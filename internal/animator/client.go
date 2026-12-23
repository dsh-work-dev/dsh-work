// Package animator talks to the bundled Work build of the DSH CUA animator.
// It draws overlays; input delivery always belongs to the caller.
package animator

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

//go:embed agent-pointer.png
var pointer []byte

// PointerPNG returns the shared 5x whale artwork. Callers must not mutate it.
func PointerPNG() []byte { return pointer }

// ErrPending means a point was queued but has outlived the input budget.
// Input may proceed. The native drawing still owns the pointer.
var ErrPending = errors.New("animator point pending")

// New resolves from the application directory, never from the task workspace.
func New() *Client {
	c := &Client{}
	if exe, err := os.Executable(); err == nil {
		switch runtime.GOOS {
		case "windows":
			c.path = filepath.Join(filepath.Dir(exe), "animator", "dsh-cua-animator.exe")
		case "darwin":
			c.path = filepath.Join(filepath.Dir(exe), "dsh-cua-animator")
		}
	}
	return c
}

type Client struct {
	path   string
	mu     sync.Mutex
	child  *process
	closed bool
}

type process struct {
	writes  chan []byte
	done    chan struct{}
	kill    context.CancelFunc
	err     error // available after done closes
	next    uint64
	mu      sync.Mutex
	pid     int
	pending map[uint64]chan error
	watches map[uint64]*Watch
}

// Cursor is the RC3 animator's motion in native window coordinates. The
// preview joins the same gesture clock, even after it has been hidden.
type Cursor struct {
	Sequence                     uint64
	StartedAt, TravelMs, DragMs  float64
	FromX, FromY, X, Y, ToX, ToY float64
	Clicks                       int
	HoldMs                       float64
	ReducedMotion                bool
}

type Watch struct {
	process *process
	id      uint64
	notify  func(*Watch, *Cursor)
}

func (w *Watch) Active() bool {
	if w == nil {
		return false
	}
	select {
	case <-w.process.done:
		return false
	default:
		return true
	}
}

// Watch only the exact window being previewed (no transient document mapping).
func (c *Client) Watch(owner, window string, notify func(*Watch, *Cursor)) *Watch {
	w := &Watch{notify: notify}
	p, reply, err := c.enqueue(map[string]any{"method": "watch", "owner": owner, "window": window}, w)
	if err != nil || p == nil {
		return nil
	}
	go p.watch(reply)
	return w
}

func (c *Client) Unwatch(w *Watch) {
	if w == nil {
		return
	}
	p, reply, err := c.enqueue(map[string]any{"method": "unwatch", "watch": w.id}, w)
	if err == nil && p != nil {
		go p.watch(reply)
	}
}

// PID identifies the live native helper, or zero before startup or after exit.
func (c *Client) PID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.child
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pid
}

// enqueue orders writes even when the caller does not wait for a reply.
// Starting the native process never holds a display or automation lock.
func (c *Client) enqueue(msg map[string]any, w *Watch) (*process, <-chan error, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, nil, os.ErrClosed
	}
	if c.child != nil {
		select {
		case <-c.child.done:
			c.child = nil
		default:
		}
	}
	if msg["method"] == "unwatch" && (w == nil || c.child != w.process) {
		return nil, nil, nil
	}
	if c.child == nil {
		if msg["method"] == "clear" {
			return nil, nil, nil
		}
		if c.path == "" {
			return nil, nil, errors.ErrUnsupported
		}
		ctx, kill := context.WithCancel(context.Background())
		p := &process{writes: make(chan []byte, 64), done: make(chan struct{}), kill: kill, pending: make(map[uint64]chan error), watches: make(map[uint64]*Watch)}
		c.child = p
		go func() {
			defer close(p.done)
			defer kill()
			p.err = p.run(ctx, c.path)
		}()
	}
	p := c.child
	p.next++
	packet := maps.Clone(msg)
	packet["id"] = p.next
	if w != nil && msg["method"] == "watch" {
		w.process, w.id = p, p.next
		packet["watch"] = w.id
	}
	line, err := json.Marshal(packet)
	if err != nil {
		return nil, nil, err
	}
	reply := make(chan error, 1)
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case p.writes <- append(line, '\n'):
		p.pending[p.next] = reply
		if w != nil {
			if msg["method"] == "watch" {
				p.watches[w.id] = w
			} else {
				delete(p.watches, w.id)
			}
		}
		return p, reply, nil
	default:
		// Don't replay a backlog of stale visual commands over newer work.
		p.kill()
		return nil, nil, errors.New("animator backlog")
	}
}

func (p *process) run(ctx context.Context, path string) error {
	cmd := exec.CommandContext(ctx, path)
	cmd.Dir = filepath.Dir(path)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	p.mu.Lock()
	p.pid = cmd.Process.Pid
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.pid = 0
		p.mu.Unlock()
	}()
	go func() {
		defer in.Close()
		for {
			select {
			case line, ok := <-p.writes:
				if !ok {
					return
				}
				if _, err := in.Write(line); err != nil {
					p.kill()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	// Replies can arrive out of order: clear must work during a long drag.
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		var reply struct {
			ID     uint64 `json:"id"`
			Error  string `json:"error"`
			Event  string
			Watch  uint64
			Cursor *Cursor
		}
		if json.Unmarshal(lines.Bytes(), &reply) != nil {
			break
		}
		if reply.Event == "cursor" {
			p.mu.Lock()
			w := p.watches[reply.Watch]
			p.mu.Unlock()
			if w != nil {
				w.notify(w, reply.Cursor)
			}
			continue
		}
		if reply.ID == 0 {
			break
		}
		p.mu.Lock()
		ch := p.pending[reply.ID]
		delete(p.pending, reply.ID)
		p.mu.Unlock()
		if ch != nil {
			var err error
			if reply.Error != "" {
				err = errors.New(reply.Error)
			}
			ch <- err
		}
	}
	p.kill()
	_ = cmd.Wait()
	return io.ErrUnexpectedEOF
}

func (p *process) wait(ctx context.Context, reply <-chan error, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case err := <-reply:
		return err
	case <-p.done:
		return p.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Observe asynchronous replies too. A wedged helper must not keep an old
// pointer on screen or accumulate pending commands indefinitely.
func (p *process) watch(reply <-chan error) {
	if p.wait(context.Background(), reply, 2*time.Second) == context.DeadlineExceeded {
		p.kill()
	}
}

// Post queues a lifecycle command without delaying input.
func (c *Client) Post(msg map[string]any) {
	if p, reply, err := c.enqueue(msg, nil); err == nil && p != nil {
		go p.watch(reply)
	}
}

// Send waits for the drawing acknowledgement, not for the application to
// accept any input. The first WPF surface and GPU pipeline can take longer
// to start than input may wait. Explicit cancellation still stops the child.
func (c *Client) Send(ctx context.Context, msg map[string]any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, reply, err := c.enqueue(msg, nil)
	if err != nil || p == nil {
		return err
	}
	err = p.wait(ctx, reply, 12*time.Second)
	if err == context.DeadlineExceeded && ctx.Err() == context.DeadlineExceeded && msg["method"] == "point" {
		select {
		case <-p.done:
			return p.err
		case err := <-reply:
			return err
		default:
			go p.watch(reply)
			return ErrPending
		}
	}
	if err == context.Canceled || err == context.DeadlineExceeded {
		p.kill()
	}
	return err
}

// Close asks the native process to tear down all owners via EOF.
func (c *Client) Close() error {
	c.mu.Lock()
	p := c.child
	if !c.closed && p != nil {
		close(p.writes)
	}
	c.closed = true
	c.mu.Unlock()
	if p == nil {
		return nil
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(time.Second):
		p.kill()
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(time.Second):
		return errors.New("animator did not exit")
	}
}
