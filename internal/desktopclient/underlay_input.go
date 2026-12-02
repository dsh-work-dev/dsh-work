package desktopclient

import (
	"context"
	"errors"
	"time"

	"github.com/local/dsh-work/internal/embeddedbrowser"
)

// UnderlaySwitchRegion is presentation intent in workbench CSS coordinates.
// Control is a tab/plus hit rectangle; Pane bounds limit which guests are held.
type UnderlaySwitchRegion struct {
	Key     string
	Control embeddedbrowser.SlotBounds
	Pane    embeddedbrowser.SlotBounds
}

// ConfigureUnderlayInput accepts only current-document DSH switch geometry.
// The HWND and guest positions come from the trusted host.
func (s *EmbeddedBrowserService) ConfigureUnderlayInput(ctx context.Context, document string, regions []UnderlaySwitchRegion) error {
	window, err := trustedWindow(ctx)
	if err != nil {
		return err
	}
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return err
	}
	defer gate.Unlock()
	return configureUnderlayInput(window, gate.parent, regions)
}

type UnderlayPressClaim struct {
	Press uint64
	Pane  string
}

// ClaimUnderlayInput links a DSH mouse-down to a native receipt on the same
// window. A claim cannot release a fence or create a native press.
func (s *EmbeddedBrowserService) ClaimUnderlayInput(ctx context.Context, document string, x, y float64, clientID string) (UnderlayPressClaim, error) {
	window, err := trustedWindow(ctx)
	if err != nil {
		return UnderlayPressClaim{}, err
	}
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return UnderlayPressClaim{}, err
	}
	defer gate.Unlock()
	if len(clientID) < 16 || len(clientID) > 128 {
		return UnderlayPressClaim{}, errors.New("CEF_INPUT_FENCE_CLAIM_INVALID")
	}
	return claimUnderlayPress(window, gate.parent, x, y, clientID), nil
}

type UnderlayRetirement struct {
	Pane  string
	Slots []string
}

// SettleUnderlayInput releases only the claimed current press and only after
// the old views in the affected pane(s) have lost their native hit route.
func (s *EmbeddedBrowserService) SettleUnderlayInput(ctx context.Context, document string, press uint64) (*UnderlayRetirement, error) {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return nil, err
	}
	defer gate.Unlock()
	retirement := underlayRetirement(gate.parent, press)
	if retirement == nil {
		return nil, nil
	}
	limited, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := call(limited, s.Client, "EmbeddedBrowserService", "HideUnderlaySlots", []any{gate.parent, gate.admission.Lease, retirement.Slots}, nil); err != nil {
		return nil, err
	}
	if released, err := releaseUnderlayPress(gate.parent, press); err != nil || !released {
		return nil, err
	}
	return retirement, nil
}

var errUnderlayRelease = errors.New("CEF_INPUT_FENCE_RELEASE_FAILED")
