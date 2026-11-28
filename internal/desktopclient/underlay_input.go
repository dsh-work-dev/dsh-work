package desktopclient

import (
	"context"
	"errors"

	"github.com/local/dsh-work/internal/embeddedbrowser"
)

// UnderlaySwitchRegion is presentation intent in workbench CSS coordinates.
// Control is a tab/plus hit rectangle; Pane bounds limit which guests are held.
type UnderlaySwitchRegion struct {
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

// ClaimUnderlayInput links a DSH mouse-down to a native receipt on the same
// window. A claim cannot release a fence or create a native press.
func (s *EmbeddedBrowserService) ClaimUnderlayInput(ctx context.Context, document string, x, y float64) (uint64, error) {
	window, err := trustedWindow(ctx)
	if err != nil {
		return 0, err
	}
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return 0, err
	}
	defer gate.Unlock()
	return claimUnderlayPress(window, gate.parent, x, y), nil
}

// SettleUnderlayInput releases only the claimed current press and only after
// the old views in the affected pane(s) have lost their native hit route.
func (s *EmbeddedBrowserService) SettleUnderlayInput(ctx context.Context, document string, press uint64) ([]string, error) {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return nil, err
	}
	defer gate.Unlock()
	slots, current := underlayRetirement(gate.parent, press)
	if !current {
		return nil, nil
	}
	if err := call(ctx, s.Client, "EmbeddedBrowserService", "HideUnderlaySlots", []any{gate.parent, gate.admission.Lease, slots}, nil); err != nil {
		return nil, err
	}
	if released, err := releaseUnderlayPress(gate.parent, press); err != nil || !released {
		return nil, err
	}
	return slots, nil
}

var errUnderlayRelease = errors.New("CEF_INPUT_FENCE_RELEASE_FAILED")
