package embeddedbrowser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

type PresenterPeer struct {
	PID     uint32
	Started uint64
}
type SlotBounds struct{ X, Y, Width, Height float64 }
type PixelBounds struct{ X, Y, Width, Height int }

const presenterChromeHeight = 40

func validatePresenterZoom(zoom, maxZoom float64) error {
	if math.IsNaN(zoom) || math.IsInf(zoom, 0) || zoom < 0.25 || zoom > maxZoom {
		return errors.New("CEF_ZOOM_REJECTED")
	}
	return nil
}

func (b SlotBounds) validate() error {
	for _, coordinate := range []float64{b.X, b.Y, b.Width, b.Height} {
		if math.IsNaN(coordinate) || math.IsInf(coordinate, 0) || math.Abs(coordinate) > 1e6 {
			return errors.New("CEF_SLOT_BOUNDS_REJECTED")
		}
	}
	return nil
}

// clipPresenterBounds intersects the scaled slot with the native content area.
// Round toward the interior so the hosted view cannot cover a clipped edge.
func clipPresenterBounds(b SlotBounds, width, height int, scale, topInset float64) PixelBounds {
	left := int(math.Ceil(math.Min(float64(width), math.Max(0, b.X*scale))))
	top := int(math.Ceil(math.Min(float64(height), math.Max(topInset, b.Y*scale))))
	right := int(math.Floor(math.Min(float64(width), (b.X+b.Width)*scale)))
	bottom := int(math.Floor(math.Min(float64(height), (b.Y+b.Height)*scale)))
	return PixelBounds{X: left, Y: top, Width: max(0, right-left), Height: max(0, bottom-top)}
}

// Preview is an ephemeral, display-only image of an admitted visible view.
// It is never an automation artifact or a file grant.
type Preview struct {
	Slot     string `json:"slot"`
	Data     string `json:"data"`
	Lease    string `json:"lease"`
	Document string `json:"document"`
	Frame    string `json:"frame"`
	URL      string `json:"url"`
}

// WebDialog is authenticated engine metadata. Website message text is absent.
type WebDialog struct {
	Epoch         string `json:"epoch"`
	Document      string `json:"document"`
	View          string `json:"view"`
	Presentation  string `json:"presentation"`
	Origin        string `json:"origin"`
	Kind          string `json:"kind"`
	Message       string `json:"message"`
	DefaultPrompt string `json:"defaultPrompt"`
	Truncated     bool   `json:"truncated"`
}

// WebPopup is immutable engine request metadata, never caller-supplied authority.
type WebPopup struct {
	Context       string `json:"context"`
	FrameDocument string `json:"frameDocument"`
	ID            string `json:"id"`
	Browser       string `json:"browser"`
	Popup         string `json:"popup"`
	Frame         string `json:"frame"`
	Document      string `json:"document"`
	View          string `json:"view"`
	Presentation  string `json:"presentation"`
	Origin        string `json:"origin"`
	SourceURL     string `json:"sourceURL"`
	URL           string `json:"url"`
	UserGesture   bool   `json:"userGesture"`
}

type ViewState struct {
	ArtifactName     string         `json:"artifactName,omitempty"`
	Popup            *WebPopup      `json:"popup,omitempty"`
	PopupVisible     bool           `json:"popupVisible,omitempty"`
	Downloads        []DownloadView `json:"downloads,omitempty"`
	Dialog           *WebDialog     `json:"dialog,omitempty"`
	DialogVisible    bool           `json:"dialogVisible,omitempty"`
	Instance         string         `json:"instance,omitempty"`
	BrokerGeneration string         `json:"brokerGeneration,omitempty"`
	Title            string         `json:"title"`
	CanGoBack        bool           `json:"canGoBack"`
	CanGoForward     bool           `json:"canGoForward"`
	Lease            string         `json:"lease"`
	State            string         `json:"state"`
	URL              string         `json:"url"`
	Visible          bool           `json:"visible"`
	RetainedPixels   bool           `json:"retainedPixels,omitempty"`
	Target           string         `json:"target"`
	Document         string         `json:"document"`
	// Read-only CEF identity evidence; never accepts authority from a caller.
	Frame   string      `json:"frame,omitempty"`
	Epoch   string      `json:"epoch"`
	Bounds  PixelBounds `json:"bounds"`
	Failure string      `json:"failure,omitempty"`
}
type presenterOwner interface {
	Done() <-chan struct{}
	Close() error
}
type presentation struct {
	serial          sync.Mutex
	peer            PresenterPeer
	surface         string
	parent          uintptr
	owner           presenterOwner
	target          *OwnedTarget
	view            ViewState
	epoch           uint64
	displayRevision uint64
	cleaned         bool
	uncertainNative bool
}

func (p *presentation) matchesLayout(bounds PixelBounds, visible bool, displayRevision uint64) bool {
	return !p.uncertainNative && !p.view.RetainedPixels && p.view.Bounds == bounds && p.view.Visible == visible && p.displayRevision == displayRevision &&
		p.view.State != "empty" && p.view.State != "presentationFailed"
}

// PresenterRegistry owns admitted UI instances, native windows and view leases.
// A slot only proposes geometry; process evidence and HWND ownership admit it.
type PresenterRegistry struct {
	mu            sync.Mutex
	broker        *Broker
	views         map[string]*presentation
	windows       map[string]*presenterWindow
	WindowRetired func(PresenterPeer, string)
	closed        bool
	liveUnderlay  bool
}

func NewPresenterRegistry(b *Broker) *PresenterRegistry {
	return &PresenterRegistry{broker: b, views: map[string]*presentation{}}
}
func presentationKey(surface, slot string) string { return surface + "/" + slot }
func (r *PresenterRegistry) get(surface, slot string) *presentation {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.views[presentationKey(surface, slot)]
}
func (r *PresenterRegistry) watch(p *presentation, owner presenterOwner) {
	go func() {
		<-owner.Done()
		p.serial.Lock()
		defer p.serial.Unlock()
		if p.owner != owner {
			return
		}
		_ = r.loseLocked(p)
	}()
}
func (r *PresenterRegistry) Update(ctx context.Context, peer PresenterPeer, surface string, parent uintptr, windowLease, slot, address string, bounds SlotBounds, zoom float64, visible bool, displayRevision uint64) (ViewState, error) {
	w, err := r.lockWindow(peer, surface, parent, windowLease)
	if err != nil {
		return ViewState{}, err
	}
	defer w.serial.Unlock()
	return r.updateLocked(ctx, peer, surface, parent, slot, address, bounds, zoom, visible, displayRevision)
}
func (r *PresenterRegistry) updateLocked(ctx context.Context, peer PresenterPeer, surface string, parent uintptr, slot, address string, bounds SlotBounds, zoom float64, visible bool, displayRevision uint64) (ViewState, error) {
	if len(slot) == 0 || len(slot) > 1024 {
		return ViewState{}, errors.New("CEF_SLOT_REJECTED")
	}
	pixels, err := presenterBounds(peer, parent, bounds, zoom)
	if err != nil {
		return ViewState{}, err
	}
	key := presentationKey(surface, slot)
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return ViewState{}, ErrClosed
	}
	p := r.views[key]
	if r.broker.ControlPaused() {
		r.mu.Unlock()
		if p == nil {
			return ViewState{State: "controlPaused", Failure: ErrControlPaused.Error()}, ErrControlPaused
		}
		p.serial.Lock()
		defer p.serial.Unlock()
		if p.peer != peer || p.parent != parent {
			return ViewState{}, errors.New("CEF_WINDOW_LEASE_REJECTED")
		}
		view, err := r.pausePresentationLocked(ctx, p, pixels, visible)
		if err == nil && address != "" {
			err = ErrControlPaused
		}
		return view, err
	}
	if p == nil && address == "" {
		r.mu.Unlock()
		return ViewState{State: "empty"}, nil
	}
	if p == nil {
		p = &presentation{surface: surface, peer: peer, parent: parent, view: ViewState{Lease: rand.Text(), State: "empty", URL: address}}
		r.views[key] = p
	}
	r.mu.Unlock()
	p.serial.Lock()
	defer p.serial.Unlock()
	if p.peer != peer || p.parent != parent {
		if p.view.State != "NeedsReload" || !p.cleaned || presenterAlive(p.peer) {
			return ViewState{}, errors.New("CEF_WINDOW_LEASE_REJECTED")
		}
		// A dead UI may recover only the descriptor, never the old native lease.
		verified, err := admitPresenter(peer, parent)
		if err != nil {
			return ViewState{}, err
		}
		if err = verified.Close(); err != nil {
			return ViewState{}, err
		}
		p.owner = nil
		p.peer = peer
		p.parent = parent
		p.view.Lease = rand.Text()
		p.view.Visible = false
	}
	if p.view.State == "NeedsReload" {
		return p.view, nil
	}
	if p.owner == nil {
		owner, e := admitPresenter(peer, parent)
		if e != nil {
			return ViewState{}, e
		}
		p.owner = owner
		r.watch(p, owner)
	}
	if address != "" && p.view.ArtifactName != "" {
		return p.view, errors.New("CEF_ARTIFACT_RESELECT_REQUIRED")
	}
	if p.target == nil {
		if address == "" {
			return ViewState{}, errors.New("CEF_TARGET_REQUIRED")
		}
		target, e := r.broker.openManagedWebTarget(ctx, address)
		if e != nil {
			return p.view, e
		}
		p.target = target
	} else if address != "" && (address != p.view.URL || p.view.State == "navigationFailed") {
		if e := p.target.Navigate(ctx, address); e != nil {
			return p.view, e
		}
	}
	if address == "" && p.matchesLayout(pixels, visible, displayRevision) {
		if err := r.refreshLocked(ctx, p); err != nil {
			return p.view, err
		}
		return p.view, nil
	}
	p.epoch++
	if pixels.Width <= 0 || pixels.Height <= 0 {
		visible = false
	}
	parameters, err := presenterParameters(peer, parent)
	if err != nil {
		return p.view, err
	}
	if parameters == nil {
		parameters = map[string]any{}
	}
	parameters["parent"] = fmt.Sprint(parent)
	parameters["pid"] = int(peer.PID)
	parameters["started"] = fmt.Sprint(peer.Started)
	parameters["view"] = p.view.Lease
	view, err := r.presentLocked(ctx, p, pixels, visible, parameters)
	if err == nil {
		p.displayRevision = displayRevision
	}
	return view, err
}

func (r *PresenterRegistry) presentLocked(ctx context.Context, p *presentation, pixels PixelBounds, visible bool, parameters map[string]any) (ViewState, error) {
	if r.liveUnderlay && visible {
		if p.uncertainNative {
			// The previous Present may have completed after its caller timed out.
			if err := p.hide(ctx); err != nil {
				return p.view, err
			}
		}
		if err := r.retireOverlapping(ctx, p, pixels); err != nil {
			return p.view, err
		}
	}
	epoch := fmt.Sprint(p.epoch)
	parameters["epoch"] = epoch
	parameters["bounds"] = pixels
	parameters["visible"] = visible
	_, err := p.target.broker.controlCall(ctx, "target.present", p.target.owner, parameters)
	if err != nil {
		p.uncertainNative = r.liveUnderlay
		p.view.State = "presentationFailed"
		p.view.Visible = false
		p.view.Failure = err.Error()
		p.clearViewEvidence()
		return p.view, err
	}
	p.uncertainNative = false
	p.view.RetainedPixels = false
	p.view.Visible = visible
	p.view.Epoch = epoch
	p.view.Bounds = pixels
	if err := r.refreshLocked(ctx, p); err != nil {
		p.view.State = "loading"
		p.view.Failure = err.Error()
		p.clearViewEvidence()
	}
	return p.view, nil
}

// Window updates are serialized by the authenticated window admission. Native
// hit-testing cannot disambiguate overlapping HWNDs: retire the old route
// before publishing the replacement. Disjoint visible panes are unchanged.
func (r *PresenterRegistry) retireOverlapping(ctx context.Context, current *presentation, bounds PixelBounds) error {
	r.mu.Lock()
	var others []*presentation
	for _, p := range r.views {
		if p != current && p.surface == current.surface {
			others = append(others, p)
		}
	}
	r.mu.Unlock()
	for _, p := range others {
		p.serial.Lock()
		var err error
		b := p.view.Bounds
		overlap := bounds.X < b.X+b.Width && b.X < bounds.X+bounds.Width && bounds.Y < b.Y+b.Height && b.Y < bounds.Y+bounds.Height
		mayOccupy := p.uncertainNative || ((p.view.Visible || p.view.RetainedPixels) && overlap)
		if mayOccupy && p.peer == current.peer && p.parent == current.parent && p.target != nil {
			err = p.hide(ctx)
		}
		p.serial.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *presentation) clearViewEvidence() {
	p.view.Frame = ""
	p.view.Popup = nil
	p.view.PopupVisible = false
	p.view.Dialog = nil
	p.view.DialogVisible = false
}

// A paused document may stay alive, but never at obsolete visible geometry.
// Existing hide/unmount is still an acknowledged native operation; a failed
// hide keeps the owner and the last known visible state for an explicit retry.
func (r *PresenterRegistry) pausePresentationLocked(ctx context.Context, p *presentation, bounds PixelBounds, visible bool) (ViewState, error) {
	p.view.State = "controlPaused"
	p.view.Failure = ErrControlPaused.Error()
	if p.target != nil && (!visible || p.view.Bounds != bounds) {
		if err := p.hide(ctx); err != nil {
			p.view.Failure = err.Error()
			return p.view, err
		}
	}
	return p.view, nil
}
func (r *PresenterRegistry) State(ctx context.Context, peer PresenterPeer, surface, slot string) (ViewState, error) {
	p := r.get(surface, slot)
	if p == nil {
		return ViewState{}, ErrClosed
	}
	p.serial.Lock()
	defer p.serial.Unlock()
	if p.peer != peer {
		return ViewState{}, errors.New("CEF_WINDOW_LEASE_REJECTED")
	}
	if r.broker.ControlPaused() {
		p.view.State = "controlPaused"
		p.view.Failure = ErrControlPaused.Error()
		return p.view, nil
	}
	if p.view.State == "NeedsReload" || p.view.State == "presentationFailed" {
		return p.view, nil
	}
	if p.target == nil {
		return p.view, nil
	}
	if err := r.refreshLocked(ctx, p); err != nil {
		_ = r.loseLocked(p)
	}
	return p.view, nil
}
func (r *PresenterRegistry) Hide(ctx context.Context, peer PresenterPeer, surface string) error {
	_, err := r.hideViews(ctx, peer, surface, false, false)
	return err
}

func (r *PresenterRegistry) hideUnderlaySlots(ctx context.Context, peer PresenterPeer, surface string, parent uintptr, slots []string) error {
	var failure error
	for _, slot := range slots {
		if err := ctx.Err(); err != nil {
			return errors.Join(failure, err)
		}
		p := r.get(surface, slot)
		if p == nil {
			continue
		}
		p.serial.Lock()
		if p.peer != peer || p.parent != parent {
			failure = errors.Join(failure, errors.New("CEF_WINDOW_LEASE_REJECTED"))
		} else if p.target != nil {
			failure = errors.Join(failure, p.hide(ctx))
		}
		p.serial.Unlock()
	}
	return failure
}

func (r *PresenterRegistry) Cover(ctx context.Context, peer PresenterPeer, surface string) ([]Preview, error) {
	return r.hideViews(ctx, peer, surface, true, false)
}

func (r *PresenterRegistry) OccludeNative(ctx context.Context, peer PresenterPeer, surface string) error {
	_, err := r.hideViews(ctx, peer, surface, false, true)
	return err
}

func (r *PresenterRegistry) hideViews(ctx context.Context, peer PresenterPeer, surface string, capture, retainPixels bool) ([]Preview, error) {
	r.mu.Lock()
	views := make(map[string]*presentation)
	for key, p := range r.views {
		if p.surface == surface {
			views[key] = p
		}
	}
	r.mu.Unlock()
	previews := make([]Preview, 0, len(views))
	var result error
	for key, p := range views {
		p.serial.Lock()
		if p.peer != peer || p.target == nil || p.view.State == "NeedsReload" {
			p.serial.Unlock()
			continue
		}
		var preview Preview
		if capture && p.view.Visible && p.view.State == "ready" && p.view.Frame != "" {
			preview = capturePresentation(ctx, p, key[len(surface)+1:])
		}
		if err := p.suspend(ctx, retainPixels && !p.uncertainNative && (p.view.Visible || p.view.RetainedPixels)); err != nil {
			result = errors.Join(result, err)
		} else if preview.Data != "" {
			previews = append(previews, preview)
		}
		p.serial.Unlock()
	}
	return previews, result
}

func capturePresentation(ctx context.Context, p *presentation, slot string) Preview {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	view := p.view
	raw, err := p.target.broker.controlCall(ctx, "target.preview", p.target.owner, map[string]string{"view": view.Lease, "presentation": view.Epoch, "document": view.Document, "frame": view.Frame})
	var shot struct {
		Data string `json:"data"`
	}
	if err != nil || json.Unmarshal(raw, &shot) != nil || len(shot.Data) > 6*1024*1024 {
		return Preview{}
	}
	return Preview{Slot: slot, Data: shot.Data, Lease: view.Lease, Document: view.Document, Frame: view.Frame, URL: view.URL}
}

func (p *presentation) hide(ctx context.Context) error { return p.suspend(ctx, false) }

func (p *presentation) suspend(ctx context.Context, retainPixels bool) error {
	p.epoch++
	epoch := fmt.Sprint(p.epoch)
	args := map[string]any{"epoch": epoch}
	if retainPixels {
		args["keepPixels"] = true
	}
	if _, err := p.target.broker.controlCall(ctx, "target.hide", p.target.owner, args); err != nil {
		return err
	}
	p.uncertainNative = false
	p.view.RetainedPixels = retainPixels
	p.view.Visible = false
	p.view.Epoch = epoch
	return nil
}

// loss invalidates the descriptor before awaiting native frame-close evidence.
// Failure retains both target and process owners so Detach/Close can retry.
func (r *PresenterRegistry) loseLocked(p *presentation) error {
	p.view.State = "NeedsReload"
	p.view.RetainedPixels = false
	p.view.Frame = ""
	p.view.Visible = false
	p.epoch++
	if p.cleaned {
		return nil
	}
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	if p.target != nil {
		if err := p.target.CloseNative(ctx); err != nil {
			p.view.Failure = err.Error()
			return err
		}
	}
	if p.owner != nil {
		if err := p.owner.Close(); err != nil {
			p.view.Failure = err.Error()
			return err
		}
	}
	p.owner = nil
	p.cleaned = true
	p.target = nil
	p.view.Failure = ""
	return nil
}
func (r *PresenterRegistry) Detach(ctx context.Context, peer PresenterPeer, surface, slot string) error {
	p := r.get(surface, slot)
	if p == nil {
		return nil
	}
	p.serial.Lock()
	defer p.serial.Unlock()
	if p.peer != peer {
		return errors.New("CEF_WINDOW_LEASE_REJECTED")
	}
	return r.loseLocked(p)
}
func (r *PresenterRegistry) Recover(ctx context.Context, peer PresenterPeer, surface string, parent uintptr, windowLease, slot, address string) (ViewState, error) {
	w, err := r.lockWindow(peer, surface, parent, windowLease)
	if err != nil {
		return ViewState{}, err
	}
	defer w.serial.Unlock()
	p := r.get(surface, slot)
	if p == nil {
		return ViewState{}, ErrClosed
	}
	p.serial.Lock()
	if p.peer != peer || p.parent != parent || p.view.State != "NeedsReload" {
		p.serial.Unlock()
		return ViewState{}, errors.New("CEF_RELOAD_NOT_AVAILABLE")
	}
	if !p.cleaned {
		if err := r.loseLocked(p); err != nil {
			view := p.view
			p.serial.Unlock()
			return view, err
		}
	}
	if p.view.ArtifactName != "" {
		p.serial.Unlock()
		return p.view, errors.New("CEF_ARTIFACT_RESELECT_REQUIRED")
	}
	p.owner = nil
	p.view.Lease = rand.Text()
	p.view.State = "empty"
	p.cleaned = false
	if address == "" {
		address = p.view.URL
	}
	p.view.URL = ""
	p.serial.Unlock()
	return r.updateLocked(ctx, peer, surface, parent, slot, address, SlotBounds{}, 1, false, 0)
}

// drain invalidates admission before waiting for native execution-context
// destruction. It deliberately leaves stream completion/process observers alive.
func (r *PresenterRegistry) drain() error {
	r.mu.Lock()
	r.closed = true
	views := make([]*presentation, 0, len(r.views))
	for _, p := range r.views {
		views = append(views, p)
	}
	windows := make(map[string]*presenterWindow, len(r.windows))
	for s, w := range r.windows {
		windows[s] = w
	}
	r.mu.Unlock()
	for surface, w := range windows {
		r.invalidateWindow(w, surface)
	}
	var result error
	for _, p := range views {
		p.serial.Lock()
		result = errors.Join(result, r.loseLocked(p))
		p.serial.Unlock()
	}
	return result
}
func (r *PresenterRegistry) finish() error {
	r.mu.Lock()
	windows := make([]*presenterWindow, 0, len(r.windows))
	for _, w := range r.windows {
		windows = append(windows, w)
	}
	r.mu.Unlock()
	var result error
	for _, w := range windows {
		result = errors.Join(result, r.finishWindow(w))
	}
	return result
}
func (r *PresenterRegistry) Close() error {
	if err := r.drain(); err != nil {
		return err
	}
	return r.finish()
}

func (r *PresenterRegistry) closeWindowViews(ctx context.Context, peer PresenterPeer, surface string) error {
	r.mu.Lock()
	views := make([]*presentation, 0)
	for _, p := range r.views {
		if p.surface == surface {
			views = append(views, p)
		}
	}
	r.mu.Unlock()
	var err error
	for _, p := range views {
		p.serial.Lock()
		if p.peer == peer {
			err = errors.Join(err, r.loseLocked(p))
		}
		p.serial.Unlock()
	}
	return err
}

type navigationState struct {
	Popup                            *WebPopup `json:"popup"`
	PopupVisible                     bool
	PresentationFailure              string
	NavigationFailed                 bool
	DialogVisible                    bool
	Dialog                           *WebDialog `json:"dialog"`
	URL, Title                       string
	Loading, CanGoBack, CanGoForward bool
}

func (r *PresenterRegistry) refreshLocked(ctx context.Context, p *presentation) error {
	p.view.Downloads = nil
	for _, d := range p.target.broker.DownloadState() {
		if d.owner == p.target.owner || d.owner == "" {
			p.view.Downloads = append(p.view.Downloads, d)
		}
	}
	raw, err := p.target.broker.controlCall(ctx, "target.navigation", p.target.owner, nil)
	if err != nil {
		return err
	}
	var state navigationState
	if json.Unmarshal(raw, &state) != nil {
		return errors.New("CEF_NAVIGATION_STATE_REJECTED")
	}
	if state.PresentationFailure != "" {
		p.uncertainNative = r.liveUnderlay
		p.view.RetainedPixels = false
		p.view.State = "presentationFailed"
		p.view.Visible = false
		p.view.Failure = state.PresentationFailure
		p.clearViewEvidence()
		return nil
	}
	p.view.Failure = ""
	p.view.Popup = state.Popup
	p.view.PopupVisible = state.PopupVisible
	p.view.Dialog = state.Dialog
	p.view.DialogVisible = state.DialogVisible
	p.view.URL = state.URL
	p.view.Title = state.Title
	p.view.CanGoBack = state.CanGoBack
	p.view.CanGoForward = state.CanGoForward
	if state.NavigationFailed {
		p.view.State = "navigationFailed"
		p.view.Failure = "CEF_NAVIGATION_FAILED"
		p.clearViewEvidence()
		return nil
	}
	p.view.State = "ready"
	if state.Loading {
		p.view.State = "loading"
		p.view.Frame = ""
	}
	if !state.Loading {
		if identity, e := p.target.OwnedIdentity(ctx); e == nil {
			p.view.Target = identity.Target
			p.view.Document = identity.Document
			p.view.Frame = identity.Frame
		} else {
			p.view.State = "loading"
			p.view.Frame = ""
		}
	}
	if p.target.artifact != nil && p.view.State == "ready" && !p.target.broker.FrameGraph().ProcessJoinComplete {
		p.view.State = "loading"
		p.view.Frame = ""
	}
	return nil
}
func (r *PresenterRegistry) Action(ctx context.Context, peer PresenterPeer, surface, slot, action string) error {
	p := r.get(surface, slot)
	if p == nil {
		return ErrClosed
	}
	p.serial.Lock()
	defer p.serial.Unlock()
	if p.peer != peer || p.target == nil || p.view.State == "NeedsReload" {
		return ErrClosed
	}
	_, err := p.target.broker.controlCall(ctx, "target.action", p.target.owner, map[string]any{"action": action})
	return err
}

func (r *PresenterRegistry) AnswerDialog(ctx context.Context, peer PresenterPeer, surface, slot string, dialog WebDialog, accept bool, text ...string) error {
	p := r.get(surface, slot)
	if p == nil {
		return ErrClosed
	}
	p.serial.Lock()
	defer p.serial.Unlock()
	if p.peer != peer || p.target == nil || p.view.Lease != dialog.View {
		return errors.New("CEF_DIALOG_AUTHORIZATION_CHANGED")
	}
	input := ""
	if len(text) > 0 {
		input = text[0]
	}
	_, err := p.target.broker.controlCall(ctx, "target.dialog.answer", p.target.owner, map[string]any{"dialog": dialog, "accept": accept, "text": input})
	return err
}

func (r *PresenterRegistry) PresentDialog(ctx context.Context, peer PresenterPeer, surface, slot string, dialog WebDialog, ready bool) error {
	p := r.get(surface, slot)
	if p == nil {
		return ErrClosed
	}
	p.serial.Lock()
	defer p.serial.Unlock()
	if p.peer != peer || p.target == nil || p.view.Lease != dialog.View || !p.view.Visible {
		return errors.New("CEF_DIALOG_AUTHORIZATION_CHANGED")
	}
	method := "target.dialog.suspend"
	if ready {
		method = "target.dialog.ready"
	}
	_, err := p.target.broker.controlCall(ctx, method, p.target.owner, map[string]any{"dialog": dialog})
	return err
}

// Cancellation is admitted by the existing Host surface and exact target owner.
func (r *PresenterRegistry) CancelDownload(ctx context.Context, peer PresenterPeer, surface, slot, id string) error {
	p := r.get(surface, slot)
	if p == nil {
		return ErrClosed
	}
	p.serial.Lock()
	if p.peer != peer || p.target == nil {
		p.serial.Unlock()
		return ErrClosed
	}
	b, owner := p.target.broker, p.target.owner
	p.serial.Unlock()
	for _, d := range b.DownloadState() {
		if d.ID == id && d.owner == owner {
			return b.CancelDownload(ctx, id, false)
		}
	}
	return ErrClosed
}

// Popup only dispatches an approved URL. It grants no automation ownership.
func (r *PresenterRegistry) Popup(ctx context.Context, peer PresenterPeer, surface, slot string, popup WebPopup, action string) (string, error) {
	p := r.get(surface, slot)
	if p == nil {
		return "", ErrClosed
	}
	p.serial.Lock()
	defer p.serial.Unlock()
	if p.peer != peer || p.target == nil || p.view.Lease != popup.View || !p.view.Visible ||
		(action != "suspend" && action != "ready" && action != "allow" && action != "deny") {
		return "", errors.New("CEF_POPUP_AUTHORIZATION_CHANGED")
	}
	raw, err := p.target.broker.controlCall(ctx, "target.popup", p.target.owner, map[string]any{"popup": popup, "action": action})
	if err != nil {
		return "", err
	}
	var result struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(raw, &result) != nil || result.URL != "" && (action != "allow" || result.URL != popup.URL) {
		return "", errors.New("CEF_POPUP_RESULT_REJECTED")
	}
	return result.URL, nil
}
