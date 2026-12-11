//go:build !darwin || !cgo || server

package macpermissions

// unsupportedPlatform reports that this build cannot guide macOS permissions.
type unsupportedPlatform struct{}

func newPlatform() platform { return unsupportedPlatform{} }

func (unsupportedPlatform) supported() bool          { return false }
func (unsupportedPlatform) probes() (bool, bool)     { return false, false }
func (unsupportedPlatform) application() Application { return Application{} }
func (unsupportedPlatform) guide(string, Kind, Copy, bool) error {
	return unavailableError{UnavailablePlatform}
}
func (unsupportedPlatform) dismiss() {}
