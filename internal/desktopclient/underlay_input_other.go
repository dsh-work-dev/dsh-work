//go:build !windows

package desktopclient

import (
	"github.com/local/dsh-work/internal/embeddedbrowser"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func configureUnderlayInput(application.Window, uint64, []UnderlaySwitchRegion) error { return nil }
func prepareUnderlaySlot(uint64, string, embeddedbrowser.SlotBounds, float64) error   { return nil }
func acknowledgeUnderlaySlot(uint64, string, embeddedbrowser.ViewState) error         { return nil }
func underlayPressBlocks(uint64, string) bool                                         { return false }
func claimUnderlayPress(application.Window, uint64, float64, float64) uint64          { return 0 }
func underlayRetirement(uint64, uint64) ([]string, bool)                              { return nil, false }
func releaseUnderlayPress(uint64, uint64) (bool, error)                               { return false, nil }
func resetUnderlayInput(uint64)                                                       {}
func setUnderlayCovered(uint64, bool)                                                 {}
