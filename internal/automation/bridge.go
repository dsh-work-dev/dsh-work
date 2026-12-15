package automation

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Bridge uses the existing authenticated Worker transport. The plugin's queue
// inverts requests over that owned channel; there is no new listening socket.
type Bridge struct {
	mu                sync.Mutex
	generation, token string
	service           *Service
	wake              chan struct{}
	cancel            context.CancelFunc
	done              chan struct{}
	cancelTurn        func(context.Context, string, string) error
}

// CancelTurn targets an official CUA user's open root turn. The Host checks
// the live Agent and the opaque turn identity again before cancelling it.
func (b *Bridge) CancelTurn(ctx context.Context, session, turn string) error {
	b.mu.Lock()
	cancel := b.cancelTurn
	b.mu.Unlock()
	if cancel == nil || session == "" || turn == "" {
		return ErrUnavailable
	}
	return cancel(ctx, session, turn)
}

func NewBridge() *Bridge            { return &Bridge{wake: make(chan struct{}, 1)} }
func (b *Bridge) Attach(s *Service) { b.mu.Lock(); b.service = s; b.mu.Unlock() }
func (b *Bridge) Publish() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}
func (b *Bridge) Begin(generation string) (map[string]string, error) {
	b.Stop()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.generation = generation
	b.token = hex.EncodeToString(raw)
	return map[string]string{"generation": generation, "token": b.token}, nil
}
func (b *Bridge) Stop() {
	b.mu.Lock()
	cancel, done := b.cancel, b.done
	b.cancel = nil
	b.done = nil
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
func (b *Bridge) Start(ctx context.Context, auth string, transport http.RoundTripper) {
	b.Stop()
	u, err := url.Parse(auth)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || transport == nil {
		return
	}
	b.mu.Lock()
	service, generation, token := b.service, b.generation, b.token
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	b.cancel, b.done = cancel, done
	b.mu.Unlock()
	if service == nil {
		cancel()
		close(done)
		return
	}
	go func() {
		defer close(done)
		defer cancel()
		delay := 250 * time.Millisecond
		observedGeneration := false
		for run.Err() == nil {
			if service.Snapshot().Generation == generation {
				observedGeneration = true
				b.connect(run, auth, u, transport, service, generation, token)
			} else if observedGeneration {
				return
			}
			timer := time.NewTimer(delay)
			select {
			case <-run.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if delay < 5*time.Second {
				delay *= 2
				if delay > 5*time.Second {
					delay = 5 * time.Second
				}
			}
		}
	}()
}

// Each attempt has its own cancellation root. The outer Worker generation owns
// retries; a silence timeout cancels this connection, not future recovery.
func (b *Bridge) connect(parent context.Context, auth string, u *url.URL, transport http.RoundTripper, service *Service, generation, token string) {
	run, cancel := context.WithCancel(parent)
	defer cancel()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: transport, Jar: jar, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != u.Scheme || r.URL.Host != u.Host || len(via) > 3 {
			return errors.New("Worker redirect escaped authority")
		}
		return nil
	}}
	defer client.CloseIdleConnections()
	origin := u.Scheme + "://" + u.Host
	request := func(ctx context.Context, method, path string, value any) (*http.Response, error) {
		var body io.Reader
		if value != nil {
			data, _ := json.Marshal(value)
			body = bytes.NewReader(data)
		}
		req, e := http.NewRequestWithContext(ctx, method, origin+path, body)
		if e != nil {
			return nil, e
		}
		req.Header.Set("X-DSH-Work-Token", token)
		req.Header.Set("Content-Type", "application/json")
		return client.Do(req)
	}
	postContext := func(ctx context.Context, path string, value any) error {
		bounded, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		resp, e := request(bounded, "POST", path, value)
		if e != nil {
			return e
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode != 200 {
			return errors.New("automation host exchange rejected")
		}
		return nil
	}
	post := func(path string, value any) error { return postContext(run, path, value) }
	authCtx, authCancel := context.WithTimeout(run, 5*time.Second)
	defer authCancel()
	authReq, _ := http.NewRequestWithContext(authCtx, "GET", auth, nil)
	resp, e := client.Do(authReq)
	if e != nil {
		return
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return
	}
	state := service.Snapshot()
	if state.Generation != generation {
		return
	}
	if post("/__dshwork/automation/state", state) != nil {
		return
	}
	var wg sync.WaitGroup
	defer func() {
		cancel()
		current := service.Snapshot()
		if current.Generation == generation {
			service.Gateway(generation, false)
		}
		wg.Wait()
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-run.Done():
				return
			case <-b.wake:
				if post("/__dshwork/automation/state", service.Snapshot()) != nil {
					cancel()
					return
				}
			}
		}
	}()
	resp, e = request(run, "GET", "/__dshwork/automation/events", nil)
	if e != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return
	}
	b.mu.Lock()
	b.cancelTurn = func(ctx context.Context, session, turn string) error {
		active, stop := context.WithCancel(run)
		unlink := context.AfterFunc(ctx, stop)
		defer unlink()
		defer stop()
		if err := ctx.Err(); err != nil {
			return err
		}
		return postContext(active, "/__dshwork/automation/cancel-turn", map[string]string{
			"generation": generation, "session": session, "turn": turn,
		})
	}
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.cancelTurn = nil; b.mu.Unlock() }()
	service.Gateway(generation, true)
	silence := time.AfterFunc(45*time.Second, cancel)
	defer silence.Stop()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 512<<10)
	pending := map[string]context.CancelFunc{}
	var pendingMu sync.Mutex
	for scanner.Scan() {
		silence.Reset(45 * time.Second)
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var message struct {
			ID      string      `json:"id"`
			Kind    string      `json:"kind"`
			Request Request     `json:"request"`
			Visual  VisualEvent `json:"visual"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &message) != nil {
			return
		}
		r := message.Request
		if r.Generation != generation {
			return
		}
		switch message.Kind {
		case "computer-visual":
			v := message.Visual
			v.Generation = generation
			if v.Session == "" || v.Turn == "" {
				continue
			}
			switch v.Kind {
			case "point", "access", "settled", "ended":
				if v.Engine != "official" {
					continue
				}
			case "status":
				if v.Engine != "official" && v.Engine != "auv" {
					continue
				}
			default:
				continue
			}
			service.showVisual(run, v)
			if message.ID != "" && v.Kind == "point" {
				// A lost visual reply must never tear down the automation channel.
				wg.Add(1)
				go func(id string) {
					defer wg.Done()
					_ = post("/__dshwork/automation/reply", map[string]string{"id": id, "generation": generation})
				}(message.ID)
			}
		case "turn":
			_, _ = service.BrowserTurn(r)
		case "discard":
			if r.Capability == Computer {
				service.DiscardComputerPermit(r)
			} else {
				service.DiscardBrowserPermit(r)
			}
		case "release":
			if r.Capability == Computer {
				_ = service.ReleaseComputer(r.Session, r.Lifetime)
			}
		case "stop":
			if r.Capability == Computer {
				_ = service.StopComputerUse(r.Session, r.Lifetime)
			} else {
				service.StopSession(generation, r.Session, r.Lifetime)
			}
		case "cancel":
			pendingMu.Lock()
			if c := pending[message.ID]; c != nil {
				c()
			}
			pendingMu.Unlock()
		case "call":
			pendingMu.Lock()
			if len(pending) >= 64 || pending[message.ID] != nil {
				pendingMu.Unlock()
				return
			}
			timeout := 15 * time.Second
			if r.Operation == "browser" || r.Operation == "computer" {
				timeout = 80 * time.Second
			}
			if r.Operation == "authorize" || r.Operation == "computer-authorize" {
				timeout = 300 * time.Second
			}
			callCtx, stop := context.WithTimeout(run, timeout)
			pending[message.ID] = stop
			pendingMu.Unlock()
			wg.Add(1)
			go func(id string, r Request) {
				defer wg.Done()
				defer stop()
				value, err := service.Execute(callCtx, r)
				code := ""
				if err != nil {
					code = "AUTOMATION_CALL_FAILED"
					if errors.Is(err, ErrRevoked) {
						code = "AUTOMATION_REVOKED"
					}
					if errors.Is(err, ErrUnavailable) {
						code = "AUTOMATION_BACKEND_UNAVAILABLE"
					}
					if errors.Is(err, context.Canceled) {
						code = "AUTOMATION_CANCELLED"
					}
					if strings.HasPrefix(err.Error(), "BROWSER_") || strings.HasPrefix(err.Error(), "COMPUTER_") {
						code = err.Error()
					}
				}
				if post("/__dshwork/automation/reply", map[string]any{"id": id, "generation": generation, "value": value, "error": code}) != nil {
					cancel()
				}
				pendingMu.Lock()
				delete(pending, id)
				pendingMu.Unlock()
			}(message.ID, r)
		default:
			return
		}
	}
}
