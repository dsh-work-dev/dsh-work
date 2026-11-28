//go:build !windows

package desktopclient

import (
	"github.com/local/dsh-work/internal/embeddedbrowser"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func configureUnderlayInput(application.Window, uint64, []embeddedbrowser.SlotBounds) error {
	return nil
}
func prepareUnderlaySlot(uint64, string, embeddedbrowser.SlotBounds, float64) error { return nil }
func acknowledgeUnderlaySlot(uint64, string, embeddedbrowser.ViewState) error       { return nil }
func underlayPressActive(uint64) bool                                               { return false }
func takeUnderlayPress(uint64) (uint64, bool)                                       { return 0, false }
func releaseUnderlayPress(uint64, uint64) bool                                      { return false }
func resetUnderlayInput(uint64)                                                     {}
func setUnderlayCovered(uint64, bool)                                               {}
func discardUnderlayPress(uint64)                                                   {}
