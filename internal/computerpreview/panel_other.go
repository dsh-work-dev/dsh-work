//go:build (!windows && !darwin) || (darwin && (!cgo || server))

package computerpreview

type platform struct{}

func (*Panel) update() {}

func (*Panel) moveMarker() {}

func (*Panel) hide() {}

func (*Panel) close() {}
