package automation

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/settings"
)

func TestOwnedOriginAndLifetimeBinding(t *testing.T) {
	for address, want := range map[string]string{"https://WWW.Example.com:443/path": "https://www.example.com", "https://example.com:8443/": "https://example.com:8443", "http://[::1]:80/": "http://[::1]"} {
		got, err := BrowserOrigin(address)
		if err != nil || got != want {
			t.Fatal(address, got, err)
		}
	}
	s, _, r := gatewayForTest(t)
	s.mu.Lock()
	c := s.gate.sessions[r.Session]
	c.owned = &ownedBrowserAdmission{id: "owned:test", scope: OwnedBrowserScope{Generation: r.Generation, Session: r.Session, Lifetime: r.Lifetime}}
	s.mu.Unlock()
	r.Turn = "new-turn"
	r.Lifetime = "new-life"
	if _, err := s.BrowserTurn(r); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ownedLocked(r) == nil || s.browserBindingMatchesLocked(r, "owned:test") || s.browserBindingMatchesLocked(r, s.profiles.prefs.Selected) {
		t.Fatal("new lifetime fell back to external or reused old owned scope")
	}
}

func TestOwnedPolicyChangeInvalidatesOnlyOwnedExecutors(t *testing.T) {
	s, resource, r := gatewayForTest(t)
	makeEntry := func() *entry {
		ctx, cancel := context.WithCancel(s.root)
		e := &entry{ctx: ctx, cancel: cancel, ready: make(chan struct{}), closed: make(chan struct{}), resource: resource}
		close(e.ready)
		return e
	}
	owned, external := makeEntry(), makeEntry()
	externalRequest := r
	externalRequest.Session = "external-session"
	s.mu.Lock()
	c := s.gate.sessions[r.Session]
	c.owned = &ownedBrowserAdmission{id: "owned:test"}
	c.browser = true
	c.active = true
	c.sites["http://localhost:1234"] = true
	s.entries[key(r)] = owned
	s.entries[key(externalRequest)] = external
	revision := s.gate.policyRevision
	s.mu.Unlock()
	if _, err := s.SetBrowserPolicy(context.Background(), revision, settings.DefaultBrowserPolicy()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-owned.ctx.Done():
	default:
		t.Fatal("owned executor not canceled")
	}
	select {
	case <-owned.closed:
	default:
		t.Fatal("owned cleanup not completed")
	}
	select {
	case <-external.ctx.Done():
		t.Fatal("existing external executor canceled by new owned rule")
	default:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries[key(r)] != nil || s.entries[key(externalRequest)] != external || c.owned == nil || c.browser || len(c.sites) != 0 {
		t.Fatal("policy change did not preserve provider pin and revoke only owned grants")
	}
}

func TestOwnedUploadRequiresFileResourceBeforeInspection(t *testing.T) {
	s, resource, r := gatewayForTest(t)
	s.mu.Lock()
	s.gate.sessions[r.Session].owned = &ownedBrowserAdmission{id: "owned:test"}
	s.mu.Unlock()
	for _, tool := range []string{"browser_file_upload", "browser_drop"} {
		r.Tool = tool
		r.Arguments = map[string]any{"paths": []any{`C:\not-a-user-selected-file.txt`}}
		if _, err := s.AuthorizeBrowser(context.Background(), r); err == nil || err.Error() != "BROWSER_FILE_RESOURCE_REQUIRED" {
			t.Fatalf("%s: %v", tool, err)
		}
	}
	if resource.calls.Load() != 0 {
		t.Fatalf("file-resource denial reached backend: %v", resource.calls)
	}
}

func TestOwnedDataDropKeepsAuthorizationPath(t *testing.T) {
	for _, paths := range []any{nil, []any{}, []string{}} {
		s, _, r := gatewayForTest(t)
		target := targetForSelection()
		s.mu.Lock()
		c := s.gate.sessions[r.Session]
		c.owned = &ownedBrowserAdmission{id: "owned:data-drop", scope: OwnedBrowserScope{Generation: r.Generation, Session: r.Session, Lifetime: r.Lifetime}, target: target, initial: target.identity}
		c.browser = true
		c.binding = "owned:data-drop"
		c.sites["http://localhost:8123"] = true
		s.browserSchemas = append(s.browserSchemas, json.RawMessage(`{"name":"browser_drop"}`))
		s.mu.Unlock()
		s.ConfigureBrowserBackend(func(context.Context, Request) (Resource, error) { return &selectionInspection{target.identity}, nil }, s.browserSchemas)
		r.Tool = "browser_drop"
		r.Arguments = map[string]any{"target": "#drop", "data": map[string]any{"text/plain": "owned inline data"}}
		if paths != nil {
			r.Arguments["paths"] = paths
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		decision, err := s.AuthorizeBrowser(ctx, r)
		cancel()
		if err != nil || decision.Permit == "" {
			t.Fatalf("inline drop with paths=%#v: %+v %v", paths, decision, err)
		}
	}
}

// These tests isolate admission ordering, not real CEF/MCP acceptance.
type selectionTarget struct {
	identity OwnedBrowserIdentity
	routes   int
}

type selectionInspection struct{ identity OwnedBrowserIdentity }

func (r *selectionInspection) OwnedBrowserBinding() OwnedBrowserIdentity { return r.identity }
func (r *selectionInspection) Close() error                              { return nil }
func (r *selectionInspection) Execute(context.Context, string, map[string]any) (any, error) {
	return BrowserEvidence{URL: r.identity.URL}, nil
}

func TestOwnedSiteConsentPrecedesFactoryAndInspection(t *testing.T) {
	for _, mode := range []string{"allow", "deny", "origin-changed"} {
		t.Run(mode, func(t *testing.T) {
			s, _, r := gatewayForTest(t)
			target := targetForSelection()
			if _, err := s.SelectOwnedBrowser(context.Background(), selectionForTest(r, target)); err != nil {
				t.Fatal(err)
			}
			var factories atomic.Int32
			s.ConfigureBrowserBackend(func(context.Context, Request) (Resource, error) {
				factories.Add(1)
				s.mu.Lock()
				approved := s.gate.sessions[r.Session].sites["http://localhost:8123"]
				s.mu.Unlock()
				if !approved {
					return nil, errors.New("inspection before exact-origin consent")
				}
				return &selectionInspection{target.identity}, nil
			}, s.browserSchemas)
			r.Tool = "browser_snapshot"
			r.Arguments = map[string]any{}
			done := make(chan error, 1)
			go func() { _, err := s.AuthorizeBrowser(context.Background(), r); done <- err }()
			browser := awaitState(t, s, func(v Snapshot) bool { return len(v.BrowserAccess.Requests) > 0 }).BrowserAccess.Requests[0]
			if browser.Kind != "browser" || factories.Load() != 0 {
				t.Fatal("factory before conversation consent", browser)
			}
			if _, err := s.AnswerBrowserConsent(context.Background(), browser.ID, "allow"); err != nil {
				t.Fatal(err)
			}
			site := awaitState(t, s, func(v Snapshot) bool {
				return len(v.BrowserAccess.Requests) > 0 && v.BrowserAccess.Requests[0].Kind == "site"
			}).BrowserAccess.Requests[0]
			if site.Site != "http://localhost:8123" || site.AllowAlways || factories.Load() != 0 {
				t.Fatal("site not exact or factory already started", site)
			}
			choice := "allow"
			if mode == "deny" {
				choice = "deny"
			}
			if mode == "origin-changed" {
				target.identity.URL = "http://localhost:8124/other"
				target.identity.Document = "next"
			}
			if _, err := s.AnswerBrowserConsent(context.Background(), site.ID, choice); err != nil {
				t.Fatal(err)
			}
			err := <-done
			if mode == "allow" {
				if err != nil || factories.Load() != 1 {
					t.Fatal("approved inspection failed", err, factories.Load())
				}
			} else if err == nil || factories.Load() != 0 {
				t.Fatal("unapproved page inspected", err, factories.Load())
			}
		})
	}
}

func (t *selectionTarget) OwnedIdentity(context.Context) (OwnedBrowserIdentity, error) {
	return t.identity, nil
}
func (t *selectionTarget) OpenOwnedRoute(context.Context, string) (BrowserRoute, error) {
	t.routes++
	return nil, errors.New("no resource should open during selection")
}
func (t *selectionTarget) BeginOwnedCall(context.Context, OwnedBrowserCall) (func() error, error) {
	return nil, ErrRevoked
}
func (t *selectionTarget) RevokeOwned(context.Context) error { return nil }
func selectionForTest(r Request, target *selectionTarget) OwnedSelectionIntent {
	return OwnedSelectionIntent{Generation: r.Generation, Session: r.Session, Source: "window/document/view", Resolve: func(context.Context) (OwnedBrowserTarget, error) { return target, nil }}
}
func targetForSelection() *selectionTarget {
	return &selectionTarget{identity: OwnedBrowserIdentity{BrokerGeneration: "broker", Target: "tab", Frame: "main", Document: "document", URL: "http://localhost:8123/page", ViewLease: "view", PresentationEpoch: "1", ViewVisible: true, FrameScopeReady: true, ScopeEpoch: "1"}}
}

func TestPendingSelectionUsesCurrentLayoutWithoutGrant(t *testing.T) {
	for _, change := range []string{"layout", "hidden", "document", "view", "scope", "frame-scope", "broker"} {
		t.Run(change, func(t *testing.T) {
			s, _, r := gatewayForTest(t)
			r.Session = "pending-layout"
			target := targetForSelection()
			if _, err := s.SelectOwnedBrowser(context.Background(), selectionForTest(r, target)); err != nil {
				t.Fatal(err)
			}
			target.identity.PresentationEpoch = "2"
			switch change {
			case "hidden":
				target.identity.ViewVisible = false
			case "document":
				target.identity.Document = "other"
			case "view":
				target.identity.ViewLease = "other"
			case "scope":
				target.identity.ScopeEpoch = "2"
			case "frame-scope":
				target.identity.FrameScopeReady = false
			case "broker":
				target.identity.BrokerGeneration = "other"
			}
			if _, err := s.BrowserTurn(r); err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			c := s.gate.sessions[r.Session]
			admitted := c.owned != nil
			fresh := admitted && c.owned.initial == target.identity
			granted := c.browser || c.active || len(c.sites) != 0 || len(s.gate.permits) != 0
			s.mu.Unlock()
			if admitted != (change == "layout") || admitted && !fresh || granted || target.routes != 0 {
				t.Fatal("pending continuity or permission boundary", admitted, fresh, granted, target.routes)
			}
			if !admitted {
				if _, err := s.AuthorizeBrowser(context.Background(), r); err == nil {
					t.Fatal("invalid selection authorized")
				}
			}
		})
	}
}
func TestSelectionJoinsOnlyTrustedTurnAndNeverGrants(t *testing.T) {
	s, _, r := gatewayForTest(t)
	target := targetForSelection()
	r.Session = "not-yet-a-turn"
	state, err := s.SelectOwnedBrowser(context.Background(), selectionForTest(r, target))
	if err != nil || state.State != "waiting-for-turn" {
		t.Fatal(state, err)
	}
	if _, owned, err := s.OwnedBrowserTarget(r); !owned || err == nil {
		t.Fatal("pending choice silently fell back external")
	}
	if _, err = s.AuthorizeBrowser(context.Background(), r); err == nil {
		t.Fatal("UI session string created authoritative turn")
	}
	if _, err = s.BrowserTurn(r); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	c := s.gate.sessions[r.Session]
	admitted := c.owned != nil && c.owned.scope == (OwnedBrowserScope{r.Generation, r.Session, r.Lifetime})
	granted := c.browser || c.active || len(c.sites) > 0 || len(s.gate.permits) > 0
	s.mu.Unlock()
	if !admitted || granted || target.routes != 0 {
		t.Fatal("selection failed to join or signed permission", admitted, granted, target.routes)
	}
	s.StopSession(r.Generation, r.Session, r.Lifetime)
	r.Turn = "next"
	reply, err := s.BrowserTurn(r)
	if err != nil {
		t.Fatal(err)
	}
	r.Lifetime = reply["lifetime"]
	if _, err = s.AuthorizeBrowser(context.Background(), r); err == nil {
		t.Fatal("stopped selection captured new lifetime")
	}
	if _, owned, err := s.OwnedBrowserTarget(r); !owned || err == nil {
		t.Fatal("retired selection fell back external")
	}
}
func TestSelectionRejectsHiddenChangedGenerationAndFixedScope(t *testing.T) {
	for _, kind := range []string{"hidden", "changed", "generation", "fixed-source", "active", "disabled", "components"} {
		t.Run(kind, func(t *testing.T) {
			s, _, r := gatewayForTest(t)
			target := targetForSelection()
			intent := selectionForTest(r, target)
			if kind == "hidden" {
				target.identity.ViewVisible = false
				if _, err := s.SelectOwnedBrowser(context.Background(), intent); err == nil {
					t.Fatal("hidden admitted")
				}
				return
			}
			if kind == "active" {
				s.mu.Lock()
				s.gate.sessions[r.Session].browser = true
				s.mu.Unlock()
				if _, err := s.SelectOwnedBrowser(context.Background(), intent); err == nil {
					t.Fatal("fixed external scope redirected")
				}
				return
			}
			if kind == "disabled" {
				s.mu.Lock()
				s.state.DefaultBrowserEnabled = false
				s.mu.Unlock()
				if _, err := s.SelectOwnedBrowser(context.Background(), intent); err == nil || err.Error() != "BROWSER_CONTROL_DISABLED" {
					t.Fatal("disabled browser missing actionable result", err)
				}
				return
			}
			if kind == "components" {
				s.mu.Lock()
				s.slots[Browser].state.Dependency = "unprepared"
				s.mu.Unlock()
				if _, err := s.SelectOwnedBrowser(context.Background(), intent); err == nil || err.Error() != "BROWSER_COMPONENTS_REQUIRED" {
					t.Fatal("missing components result", err)
				}
				return
			}
			if kind == "fixed-source" {
				if _, err := s.SelectOwnedBrowser(context.Background(), intent); err != nil {
					t.Fatal(err)
				}
				intent.Source = "other-window/document/view"
				if _, err := s.SelectOwnedBrowser(context.Background(), intent); err == nil {
					t.Fatal("other UI redirected admitted scope")
				}
				return
			}
			r.Session = "pending"
			intent.Session = r.Session
			if _, err := s.SelectOwnedBrowser(context.Background(), intent); err != nil {
				t.Fatal(err)
			}
			if kind == "changed" {
				target.identity.Document = "new-document"
			}
			if kind == "generation" {
				s.Worker("new-generation", true, true)
			}
			if kind == "generation" {
				if _, err := s.BrowserTurn(r); err == nil {
					t.Fatal("old generation admitted")
				}
				return
			}
			if _, err := s.BrowserTurn(r); err != nil {
				t.Fatal(err)
			}
			if _, err := s.AuthorizeBrowser(context.Background(), r); err == nil {
				t.Fatal("invalid selection authorized")
			}
			if _, owned, err := s.OwnedBrowserTarget(r); !owned || err == nil {
				t.Fatal("invalid selection fell back external")
			}
		})
	}
}
func TestOwnedSelectionDoesNotRequireExternalBindingOrChangeDefault(t *testing.T) {
	s, _, r := gatewayForTest(t)
	target := targetForSelection()
	s.mu.Lock()
	old := s.profiles.prefs.Selected
	s.profiles.prefs.Selected = ""
	s.mu.Unlock()
	if _, err := s.SelectOwnedBrowser(context.Background(), selectionForTest(r, target)); err != nil {
		t.Fatal("owned choice required Chrome binding", err)
	}
	if len(s.Snapshot().BrowserTools) == 0 {
		t.Fatal("locked tool schemas absent without external binding")
	}
	s.mu.Lock()
	if s.profiles.prefs.Selected != "" {
		t.Fatal("owned rewrote external preference")
	}
	s.profiles.prefs.Selected = old
	s.mu.Unlock()
	external := r
	external.Session = "unchosen"
	if _, owned, err := s.OwnedBrowserTarget(external); owned || err != nil {
		t.Fatal("unchosen session lost external default")
	}
}

func TestStopThenChooseAnotherPageWaitsForNewTrustedLifetime(t *testing.T) {
	s, _, r := gatewayForTest(t)
	a, b := targetForSelection(), targetForSelection()
	b.identity.Target = "tab-B"
	b.identity.ViewLease = "view-B"
	if _, err := s.SelectOwnedBrowser(context.Background(), selectionForTest(r, a)); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	oldAdmission := s.gate.sessions[r.Session].owned
	s.mu.Unlock()
	if err := s.StopBrowserUse(r.Session, r.Lifetime); err != nil {
		t.Fatal(err)
	}
	choice := selectionForTest(r, b)
	choice.Source = "window/document/view-B"
	state, err := s.SelectOwnedBrowser(context.Background(), choice)
	if err != nil || state.State != "waiting-for-turn" {
		t.Fatal("stopped conversation cannot select", state, err)
	}
	s.mu.Lock()
	c := s.gate.sessions[r.Session]
	unchanged := c.stopped && c.life == r.Lifetime && c.owned == oldAdmission
	granted := c.active || c.browser || len(c.sites) > 0 || len(s.gate.permits) > 0
	s.mu.Unlock()
	if !unchanged || granted || b.routes != 0 {
		t.Fatal("new choice revived old lifetime or granted access")
	}
	if _, err = s.AuthorizeBrowser(context.Background(), r); err == nil {
		t.Fatal("old turn revived stopped choice")
	}
	if _, err = s.BrowserTurn(r); err != nil {
		t.Fatal(err)
	} // Duplicate old turn still cannot revive it.
	s.mu.Lock()
	stillStopped := s.gate.sessions[r.Session].stopped && s.gate.sessions[r.Session].owned == oldAdmission
	s.mu.Unlock()
	if !stillStopped {
		t.Fatal("old BrowserTurn revived")
	}
	r.Turn = "new-real-user-turn"
	reply, err := s.BrowserTurn(r)
	if err != nil {
		t.Fatal(err)
	}
	if reply["lifetime"] == r.Lifetime {
		t.Fatal("new scope reused stopped lifetime")
	}
	r.Lifetime = reply["lifetime"]
	s.mu.Lock()
	c = s.gate.sessions[r.Session]
	joined := c.owned.target == b && c.owned.scope.Lifetime == r.Lifetime && !c.stopped
	granted = c.active || c.browser || len(c.sites) > 0 || len(s.gate.permits) > 0
	s.mu.Unlock()
	if !joined || granted || b.routes != 0 {
		t.Fatal("new turn did not join B without granting", joined, granted, b.routes)
	}
}

type inspectionRaceTarget struct {
	*selectionTarget
	beforeRead func(context.Context) error
}

func (t *inspectionRaceTarget) OwnedIdentity(ctx context.Context) (OwnedBrowserIdentity, error) {
	if t.beforeRead != nil {
		if err := t.beforeRead(ctx); err != nil {
			return OwnedBrowserIdentity{}, err
		}
	}
	return t.selectionTarget.OwnedIdentity(ctx)
}

type inspectionRaceResource struct {
	identity OwnedBrowserIdentity
	calls    atomic.Int32
	started  chan struct{}
}

func (r *inspectionRaceResource) OwnedBrowserBinding() OwnedBrowserIdentity { return r.identity }
func (r *inspectionRaceResource) Close() error                              { return nil }
func (r *inspectionRaceResource) Execute(ctx context.Context, _ string, _ map[string]any) (any, error) {
	r.calls.Add(1)
	if r.started != nil {
		close(r.started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return BrowserEvidence{URL: r.identity.URL}, nil
}
func waitInspectionCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("controlled inspection boundary not reached")
		}
		time.Sleep(time.Millisecond)
	}
}
func TestOwnedInspectionRevocationAtPermissionAndDispatchBoundaries(t *testing.T) {
	for _, change := range []string{"policy", "stop"} {
		for _, phase := range []string{"browser-response", "site-response", "post-site", "queued", "active"} {
			t.Run(change+"/"+phase, func(t *testing.T) {
				s, _, request := gatewayForTest(t)
				target := &inspectionRaceTarget{selectionTarget: targetForSelection()}
				intent := selectionForTest(request, target.selectionTarget)
				intent.Resolve = func(context.Context) (OwnedBrowserTarget, error) { return target, nil }
				if _, err := s.SelectOwnedBrowser(context.Background(), intent); err != nil {
					t.Fatal(err)
				}
				s.mu.Lock()
				c := s.gate.sessions[request.Session]
				if phase != "browser-response" {
					c.browser = true
					c.binding = s.browserBindingLocked(request)
				}
				s.mu.Unlock()
				resource := &inspectionRaceResource{identity: target.identity}
				var factories atomic.Int32
				if phase == "active" {
					resource.started = make(chan struct{})
				}
				s.ConfigureBrowserBackend(func(ctx context.Context, _ Request) (Resource, error) {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					factories.Add(1)
					return resource, nil
				}, s.browserSchemas)
				request.Tool = "browser_snapshot"
				request.Arguments = map[string]any{}
				var queued *entry
				if phase == "queued" {
					run, cancel := context.WithCancel(s.root)
					queued = &entry{ctx: run, cancel: cancel, ready: make(chan struct{}), closed: make(chan struct{}), resource: resource}
					queued.call.Lock()
					s.mu.Lock()
					s.entries[key(request)] = queued
					s.mu.Unlock()
				}
				reached, release := make(chan struct{}), make(chan struct{})
				if phase == "post-site" {
					target.beforeRead = func(ctx context.Context) error {
						s.mu.Lock()
						approved := c.inspection != nil && c.inspection.approved
						s.mu.Unlock()
						if approved {
							close(reached)
							select {
							case <-release:
							case <-ctx.Done():
								return ctx.Err()
							}
						}
						return nil
					}
				}
				done := make(chan error, 1)
				go func() { _, err := s.AuthorizeBrowser(context.Background(), request); done <- err }()
				consent := awaitState(t, s, func(v Snapshot) bool { return len(v.BrowserAccess.Requests) > 0 }).BrowserAccess.Requests[0]
				expectedKind := "site"
				if phase == "browser-response" {
					expectedKind = "browser"
				}
				if consent.Kind != expectedKind {
					t.Fatal("wrong permission boundary", consent)
				}
				if phase != "browser-response" && phase != "site-response" {
					if _, err := s.AnswerBrowserConsent(context.Background(), consent.ID, "allow"); err != nil {
						t.Fatal(err)
					}
					switch phase {
					case "post-site":
						select {
						case <-reached:
						case <-time.After(3 * time.Second):
							t.Fatal("post-approval identity read missing")
						}
					case "queued":
						waitInspectionCondition(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return queued.waiters == 1 })
						close(queued.ready)
						waitInspectionCondition(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return queued.waiters == 0 })
					case "active":
						select {
						case <-resource.started:
						case <-time.After(3 * time.Second):
							t.Fatal("inspection not started")
						}
					}
				}
				if change == "policy" {
					s.mu.Lock()
					revision := s.gate.policyRevision
					s.mu.Unlock()
					if _, err := s.SetBrowserPolicy(context.Background(), revision, settings.DefaultBrowserPolicy()); err != nil {
						t.Fatal(err)
					}
				} else if err := s.StopBrowserUse(request.Session, request.Lifetime); err != nil {
					t.Fatal(err)
				}
				if phase == "browser-response" || phase == "site-response" {
					if _, err := s.AnswerBrowserConsent(context.Background(), consent.ID, "allow"); err == nil {
						t.Fatal("stale permission accepted")
					}
				}
				if phase == "post-site" {
					close(release)
				}
				if phase == "queued" {
					queued.call.Unlock()
				}
				select {
				case err := <-done:
					if err == nil {
						t.Fatal("revoked inspection authorized")
					}
				case <-time.After(3 * time.Second):
					t.Fatal("revoked work not canceled")
				}
				s.mu.Lock()
				revived := c.browser || c.active || len(c.sites) > 0 || len(s.gate.permits) > 0
				s.mu.Unlock()
				if revived {
					t.Fatal("revoked permission revived")
				}
				want := int32(0)
				if phase == "active" {
					want = 1
				}
				if factories.Load() != want || resource.calls.Load() != want {
					t.Fatal("factory/inspection crossed revoked boundary", factories.Load(), resource.calls.Load(), want)
				}
			})
		}
	}
}
