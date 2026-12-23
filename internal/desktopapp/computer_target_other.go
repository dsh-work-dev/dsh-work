//go:build !windows && (!darwin || !cgo || server)

package desktopapp

func visualFrame(uint64) (frame, bool) { return frame{}, false }
func revealComputerTarget(uint64) bool { return false }
func uncovered(uint64, int, int) bool  { return false }
