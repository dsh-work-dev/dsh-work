package desktopclient

import (
	"context"
	"errors"
	"github.com/local/dsh-work/internal/automation"
	"github.com/local/dsh-work/internal/daemon"
	"github.com/local/dsh-work/internal/embeddedbrowser"
	"github.com/local/dsh-work/internal/embeddedbrowser/distribution"
	"github.com/wailsapp/wails/v3/pkg/application"
	"runtime"
	"sync"
	"time"
)

// Native presenter fields are read from the trusted Wails context, never from
// JavaScript arguments. The daemon independently checks the pipe peer/HWND.
type artifactRequest struct{ cancel context.CancelFunc }

type embeddedGate struct {
	artifacts map[string]*artifactRequest
	sync.Mutex
	blocked  bool
	document string
	// The document retirement barrier establishes this native window lease.
	// Every Update still re-reads the trusted Wails window and the daemon's
	// presenter registry validates the lease, peer, parent and surface.
	admission embeddedbrowser.WindowAdmission
	parent    uint64
}
type EmbeddedBrowserService struct {
	Client      *daemon.Client
	Enabled     bool
	InstanceKey string
	QuitUI      func()
	// PresenterExecutable comes from the host's verified browser publication.
	PresenterExecutable string
	gatesMu             sync.Mutex
	gates               map[string]*embeddedGate
}

func (s *EmbeddedBrowserService) Capability(ctx context.Context) (bool, error) {
	if !s.Enabled {
		return false, nil
	}
	var enabled bool
	err := call(ctx, s.Client, "EmbeddedBrowserService", "Capability", nil, &enabled)
	if err == nil && enabled {
		return presenterCapability(ctx, s)
	}
	return enabled, err
}
func (s *EmbeddedBrowserService) Availability(ctx context.Context) (distribution.Availability, error) {
	var result distribution.Availability
	if err := call(ctx, s.Client, "EmbeddedBrowserService", "Availability", nil, &result); err != nil {
		return result, err
	}
	if result.State == distribution.Ready && !s.Enabled {
		result.State = distribution.UnsupportedRuntime
		result.Code = "CEF_DSH_RUNTIME_UNSUPPORTED"
	}
	return result, nil
}
func (s *EmbeddedBrowserService) GetComponentInstallState(ctx context.Context) (distribution.InstallProgress, error) {
	var state distribution.InstallProgress
	err := call(ctx, s.Client, "EmbeddedBrowserService", "GetComponentInstallState", nil, &state)
	return state, err
}
func (s *EmbeddedBrowserService) InstallComponent(ctx context.Context) (distribution.InstallProgress, error) {
	var state distribution.InstallProgress
	err := call(ctx, s.Client, "EmbeddedBrowserService", "InstallComponent", nil, &state)
	return state, err
}
func (s *EmbeddedBrowserService) Update(ctx context.Context, document, slot, address string, bounds embeddedbrowser.SlotBounds, visible bool) (embeddedbrowser.ViewState, error) {
	if !s.Enabled {
		return embeddedbrowser.ViewState{}, errors.New("CEF_PRESENTER_UNAVAILABLE")
	}
	window, err := trustedWindow(ctx)
	if err != nil {
		return embeddedbrowser.ViewState{}, err
	}
	gate := s.gate(window.Name())
	gate.Lock()
	defer gate.Unlock()
	if document == "" || gate.document != document {
		return embeddedbrowser.ViewState{}, errors.New("CEF_PRESENTER_DOCUMENT_RETIRED")
	}
	var state embeddedbrowser.ViewState
	parent, zoom, err := presenterNativeWindow(window)
	if err != nil {
		return state, err
	}
	if gate.parent != parent || gate.admission.Lease == "" {
		return state, errors.New("CEF_PRESENTER_WINDOW_CHANGED")
	}
	// A live covered view retains its last clip. An unmount still physically hides it.
	held := gate.blocked || underlayPressBlocks(parent, slot)
	if runtime.GOOS == "windows" && held && visible && address == "" {
		err := call(ctx, s.Client, "EmbeddedBrowserService", "CoveredLayout", []any{parent, gate.admission.Lease, slot}, &state)
		return state, err
	}
	visible = visible && !held
	if visible {
		if err := prepareUnderlaySlot(parent, slot, bounds, zoom); err != nil {
			return state, err
		}
	}
	err = call(ctx, s.Client, "EmbeddedBrowserService", "Update", []any{parent, gate.admission.Lease, slot, address, bounds, zoom, visible, presenterDisplayRevision(parent)}, &state)
	// Native Present can succeed while the document is still loading. Protect
	// that guest now: later State polling alone does not issue another Update.
	if err == nil {
		if fenceErr := acknowledgeUnderlaySlot(parent, slot, state); fenceErr != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			hideErr := call(cleanup, s.Client, "EmbeddedBrowserService", "Hide", nil, nil)
			cancel()
			if hideErr == nil {
				state.Visible = false
				state.RetainedPixels = false
			}
			return state, errors.Join(fenceErr, hideErr)
		}
	}
	if err == nil && state.Visible {
		if protectionErr := protectPresenterWindow(window); protectionErr != nil {
			// Preserve this window's gate and trusted context through the Hide barrier.
			// Never hide another UI or turn a failed protection into a successful ACK.
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			hideErr := call(cleanup, s.Client, "EmbeddedBrowserService", "Hide", nil, nil)
			cancel()
			if hideErr == nil {
				state.Visible = false
			}
			return state, errors.Join(protectionErr, hideErr)
		}
	}
	return state, err
}
func (s *EmbeddedBrowserService) State(ctx context.Context, document, slot string) (embeddedbrowser.ViewState, error) {
	gate, gateErr := s.lockDocument(ctx, document)
	if gateErr != nil {
		return embeddedbrowser.ViewState{}, gateErr
	}
	defer gate.Unlock()
	var state embeddedbrowser.ViewState
	if !s.Enabled {
		return state, errors.New("CEF_PRESENTER_UNAVAILABLE")
	}
	err := call(ctx, s.Client, "EmbeddedBrowserService", "State", []any{slot}, &state)
	return state, err
}
func (s *EmbeddedBrowserService) Hide(ctx context.Context) error {
	if !s.Enabled {
		return nil
	}
	return call(ctx, s.Client, "EmbeddedBrowserService", "Hide", nil, nil)
}
func (s *EmbeddedBrowserService) Detach(ctx context.Context, document, slot string) error {
	gate, gateErr := s.lockDocument(ctx, document)
	if gateErr != nil {
		return gateErr
	}
	defer gate.Unlock()
	if pending := gate.artifacts[slot]; pending != nil {
		pending.cancel()
	}
	if !s.Enabled {
		return nil
	}
	return call(ctx, s.Client, "EmbeddedBrowserService", "Detach", []any{slot}, nil)
}
func (s *EmbeddedBrowserService) Recover(ctx context.Context, document, slot, address string) (embeddedbrowser.ViewState, error) {
	window, err := trustedWindow(ctx)
	if err != nil {
		return embeddedbrowser.ViewState{}, err
	}
	gate := s.gate(window.Name())
	gate.Lock()
	defer gate.Unlock()
	if document == "" || gate.document != document {
		return embeddedbrowser.ViewState{}, errors.New("CEF_PRESENTER_DOCUMENT_RETIRED")
	}
	admission, err := s.RegisterWindow(ctx)
	if err != nil {
		return embeddedbrowser.ViewState{}, err
	}
	var state embeddedbrowser.ViewState
	if !s.Enabled {
		return state, errors.New("CEF_PRESENTER_UNAVAILABLE")
	}
	parent, _, err := presenterNativeWindow(window)
	if err != nil {
		return state, err
	}
	err = call(ctx, s.Client, "EmbeddedBrowserService", "Recover", []any{parent, admission.Lease, slot, address}, &state)
	if err == nil {
		gate.admission = admission
		gate.parent = parent
	}
	return state, err
}

// ExitUI closes the admitted instance before quitting this real UI process;
// it does not terminate the daemon or another UI process.
func (s *EmbeddedBrowserService) ExitUI(ctx context.Context) error {
	if !s.Enabled || s.QuitUI == nil {
		return errors.New("CEF_PRESENTER_UNAVAILABLE")
	}
	if _, err := trustedWindow(ctx); err != nil {
		return err
	}
	// Only the download decision/wait is interactive. Native disposal retains
	// its original deadline, including when there was no download to await.
	if err := call(context.WithoutCancel(ctx), s.Client, "EmbeddedBrowserService", "PrepareCloseInstance", nil, nil); err != nil {
		return err
	}
	cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer stop()
	// The binding runs off the GUI thread. Keep the message pump alive through
	// the native frame-close barrier before asking Wails to exit.
	if err := call(cleanup, s.Client, "EmbeddedBrowserService", "CloseInstance", nil, nil); err != nil {
		return err
	}
	go s.QuitUI()
	return nil
}
func (s *EmbeddedBrowserService) gate(surface string) *embeddedGate {
	s.gatesMu.Lock()
	defer s.gatesMu.Unlock()
	if s.gates == nil {
		s.gates = map[string]*embeddedGate{}
	}
	if s.gates[surface] == nil {
		s.gates[surface] = &embeddedGate{}
	}
	return s.gates[surface]
}

// SetOcclusion reconciles the shell's current occlusion intent for one document.
// A blocked document cannot make a new slot visible while native hide is pending.
func (s *EmbeddedBrowserService) SetOcclusion(ctx context.Context, document string, blocked bool) ([]embeddedbrowser.Preview, error) {
	if !s.Enabled {
		return nil, nil
	}
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return nil, err
	}
	defer gate.Unlock()
	gate.blocked = blocked
	if !blocked {
		setUnderlayCovered(gate.parent, false)
		return nil, nil
	}
	for _, pending := range gate.artifacts {
		pending.cancel()
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		return nil, call(ctx, s.Client, "EmbeddedBrowserService", "Hide", nil, nil)
	}
	var previews []embeddedbrowser.Preview
	err = call(ctx, s.Client, "EmbeddedBrowserService", "Cover", nil, &previews)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		setUnderlayCovered(gate.parent, true)
		window, err := trustedWindow(ctx)
		if err != nil {
			return nil, err
		}
		application.InvokeSync(func() {
			if window.IsFocused() {
				window.Focus()
			}
		})
	}
	return previews, nil
}
func (s *EmbeddedBrowserService) Action(ctx context.Context, document, slot, action string) error {
	gate, gateErr := s.lockDocument(ctx, document)
	if gateErr != nil {
		return gateErr
	}
	defer gate.Unlock()
	if !s.Enabled {
		return errors.New("CEF_PRESENTER_UNAVAILABLE")
	}
	return call(ctx, s.Client, "EmbeddedBrowserService", "Action", []any{slot, action}, nil)
}

func (s *EmbeddedBrowserService) RegisterWindow(ctx context.Context) (embeddedbrowser.WindowAdmission, error) {
	if !s.Enabled {
		return embeddedbrowser.WindowAdmission{}, errors.New("CEF_PRESENTER_UNAVAILABLE")
	}
	window, err := trustedWindow(ctx)
	if err != nil {
		return embeddedbrowser.WindowAdmission{}, err
	}
	if err = preparePresenterWindow(ctx, s, window); err != nil {
		return embeddedbrowser.WindowAdmission{}, err
	}
	var admission embeddedbrowser.WindowAdmission
	parent, _, err := presenterNativeWindow(window)
	if err != nil {
		return admission, err
	}
	err = call(ctx, s.Client, "EmbeddedBrowserService", "RegisterWindow", []any{parent, s.InstanceKey}, &admission)
	return admission, err
}

// BeginDocument is called by the trusted shell before replacing its iframe.
// The gate retires old calls before the daemon's native frame-close barrier.
func (s *EmbeddedBrowserService) BeginDocument(ctx context.Context, document string) (bool, error) {
	if !s.Enabled {
		return false, nil
	}
	if len(document) < 16 || len(document) > 128 {
		return true, errors.New("CEF_DOCUMENT_REVISION_REQUIRED")
	}
	window, err := trustedWindow(ctx)
	if err != nil {
		return true, err
	}
	gate := s.gate(window.Name())
	gate.Lock()
	defer gate.Unlock()
	for _, pending := range gate.artifacts {
		pending.cancel()
	}
	gate.document = ""
	gate.admission = embeddedbrowser.WindowAdmission{}
	gate.parent = 0
	admission, err := s.RegisterWindow(ctx)
	if err != nil {
		return true, err
	}
	parent, _, err := presenterNativeWindow(window)
	if err != nil {
		return true, err
	}
	err = call(ctx, s.Client, "EmbeddedBrowserService", "RetireDocument", []any{parent, admission.Lease}, nil)
	if err == nil {
		gate.document = document
		gate.admission = admission
		gate.parent = parent
		gate.blocked = false
		resetUnderlayInput(parent)
	}
	return true, err
}

func (s *EmbeddedBrowserService) lockDocument(ctx context.Context, document string) (*embeddedGate, error) {
	if !s.Enabled {
		return nil, errors.New("CEF_PRESENTER_UNAVAILABLE")
	}
	w, err := trustedWindow(ctx)
	if err != nil {
		return nil, err
	}
	g := s.gate(w.Name())
	g.Lock()
	if document == "" || g.document != document {
		g.Unlock()
		return nil, errors.New("CEF_PRESENTER_DOCUMENT_RETIRED")
	}
	return g, nil
}

func (s *EmbeddedBrowserService) SelectControl(ctx context.Context, document, generation, session, slot, viewLease string) (automation.OwnedSelectionState, error) {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return automation.OwnedSelectionState{}, err
	}
	defer gate.Unlock()
	if gate.blocked || underlayPressBlocks(gate.parent, slot) {
		return automation.OwnedSelectionState{}, errors.New("BROWSER_VIEW_HIDDEN")
	}
	window, err := trustedWindow(ctx)
	if err != nil {
		return automation.OwnedSelectionState{}, err
	}
	admission, err := s.RegisterWindow(ctx)
	if err != nil {
		return automation.OwnedSelectionState{}, err
	}
	var result automation.OwnedSelectionState
	parent, _, err := presenterNativeWindow(window)
	if err != nil {
		return result, err
	}
	err = call(ctx, s.Client, "EmbeddedBrowserService", "SelectControl", []any{parent, admission.Lease, document, generation, session, slot, viewLease}, &result)
	return result, err
}

func (s *EmbeddedBrowserService) PresentDialog(ctx context.Context, document, slot string, dialog embeddedbrowser.WebDialog, ready bool) error {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return err
	}
	defer gate.Unlock()
	if gate.blocked {
		return errors.New("CEF_DIALOG_AUTHORIZATION_CHANGED")
	}
	if !s.Enabled {
		return errors.New("CEF_PRESENTER_UNAVAILABLE")
	}
	return call(ctx, s.Client, "EmbeddedBrowserService", "PresentDialog", []any{slot, dialog, ready}, nil)
}
func (s *EmbeddedBrowserService) AnswerDialog(ctx context.Context, document, slot string, dialog embeddedbrowser.WebDialog, accept bool, text string) error {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return err
	}
	defer gate.Unlock()
	if gate.blocked {
		return errors.New("CEF_DIALOG_AUTHORIZATION_CHANGED")
	}
	if !s.Enabled || len(text) > 256*1024 {
		return errors.New("CEF_DIALOG_ARGUMENT_REJECTED")
	}
	return call(ctx, s.Client, "EmbeddedBrowserService", "AnswerDialog", []any{slot, dialog, accept, text}, nil)
}

func (s *EmbeddedBrowserService) CancelDownload(ctx context.Context, document, slot, id string) error {
	gate, e := s.lockDocument(ctx, document)
	if e != nil {
		return e
	}
	defer gate.Unlock()
	if !s.Enabled || len(id) != 26 {
		return errors.New("DOWNLOAD_ARGUMENT_REJECTED")
	}
	return call(ctx, s.Client, "EmbeddedBrowserService", "CancelDownload", []any{slot, id}, nil)
}

func (s *EmbeddedBrowserService) Popup(ctx context.Context, document, slot string, popup embeddedbrowser.WebPopup, action string) (string, error) {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return "", err
	}
	defer gate.Unlock()
	if gate.blocked {
		return "", errors.New("CEF_POPUP_AUTHORIZATION_CHANGED")
	}
	if !s.Enabled || len(popup.ID) > 256 || len(popup.URL) > 8192 || len(popup.SourceURL) > 8192 ||
		(action != "suspend" && action != "ready" && action != "allow" && action != "deny") {
		return "", errors.New("CEF_POPUP_ARGUMENT_REJECTED")
	}
	var url string
	err = call(ctx, s.Client, "EmbeddedBrowserService", "Popup", []any{slot, popup, action}, &url)
	return url, err
}

// OpenArtifact carries user intent only. The daemon coordinates the owned
// native picker and receives no page-selected path or root capability.
func (s *EmbeddedBrowserService) OpenArtifact(ctx context.Context, document, slot string) (embeddedbrowser.ViewState, error) {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return embeddedbrowser.ViewState{}, err
	}
	if gate.blocked || len(slot) == 0 || len(slot) > 1024 {
		gate.Unlock()
		return embeddedbrowser.ViewState{}, errors.New("BROWSER_VIEW_HIDDEN")
	}
	window, err := trustedWindow(ctx)
	if err != nil {
		gate.Unlock()
		return embeddedbrowser.ViewState{}, err
	}
	admission, err := s.RegisterWindow(ctx)
	if err != nil {
		gate.Unlock()
		return embeddedbrowser.ViewState{}, err
	}
	parent, _, err := presenterNativeWindow(window)
	if err != nil {
		gate.Unlock()
		return embeddedbrowser.ViewState{}, err
	}
	if gate.artifacts == nil {
		gate.artifacts = map[string]*artifactRequest{}
	}
	if len(gate.artifacts) != 0 {
		gate.Unlock()
		return embeddedbrowser.ViewState{}, errors.New("CEF_ARTIFACT_SELECTION_PENDING")
	}
	life, cancel := context.WithCancel(ctx)
	pending := &artifactRequest{cancel: cancel}
	gate.artifacts[slot] = pending
	gate.Unlock()
	defer cancel()
	var result embeddedbrowser.ViewState
	err = call(life, s.Client, "EmbeddedBrowserService", "OpenArtifact", []any{parent, admission.Lease, slot}, &result)
	gate.Lock()
	delete(gate.artifacts, slot)
	gate.Unlock()
	return result, err
}
