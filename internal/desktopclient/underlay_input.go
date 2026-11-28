package desktopclient

import (
	"context"

	"github.com/local/dsh-work/internal/embeddedbrowser"
)

// ConfigureUnderlayInput accepts only current-document DSH strip geometry.
// The native HWND and all guest bounds come from the trusted host.
func (s *EmbeddedBrowserService) ConfigureUnderlayInput(ctx context.Context, document string, strips []embeddedbrowser.SlotBounds) error {
	window, err := trustedWindow(ctx)
	if err != nil {
		return err
	}
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return err
	}
	defer gate.Unlock()
	return configureUnderlayInput(window, gate.parent, strips)
}

// SettleUnderlayInput acknowledges one native press only after the old views
// have lost both their HWND hit route and their presentation authorization.
func (s *EmbeddedBrowserService) SettleUnderlayInput(ctx context.Context, document string) (bool, error) {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return false, err
	}
	defer gate.Unlock()
	press, current := takeUnderlayPress(gate.parent)
	if !current {
		return false, nil
	}
	if err := call(ctx, s.Client, "EmbeddedBrowserService", "Hide", nil, nil); err != nil {
		return false, err
	}
	return releaseUnderlayPress(gate.parent, press), nil
}

// DiscardUnderlayInput retires only superseded native presses.
func (s *EmbeddedBrowserService) DiscardUnderlayInput(ctx context.Context, document string) error {
	gate, err := s.lockDocument(ctx, document)
	if err != nil {
		return err
	}
	defer gate.Unlock()
	discardUnderlayPress(gate.parent)
	return nil
}
