//go:build darwin && cgo && !server

package computerpreview

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -fblocks
#cgo LDFLAGS: -framework Cocoa -framework CoreGraphics -framework QuartzCore -framework ScreenCaptureKit -framework CoreMedia -framework AVFoundation -framework CoreVideo
#include <stdlib.h>
#include <stdint.h>
void* workPreviewNew(void*, uintptr_t, void*, int, double, double, double, double);
void workPreviewUpdate(void*, uint32_t, uint32_t, double, double, double, const char*, const char*, const char*, const char*, const char*);
void workPreviewHide(void*);
void workPreviewPointer(void*, double, double, int);
void workPreviewClose(void*);
*/
import "C"

import (
	"math"
	"runtime/cgo"
	"unsafe"

	"github.com/local/dsh-work/internal/animator"
)

type platform struct {
	window unsafe.Pointer
	handle cgo.Handle
}

//export workPreviewAction
func workPreviewAction(handle C.uintptr_t, observe C.int) {
	p := cgo.Handle(handle).Value().(*Panel)
	if p.closed || p.action == nil {
		return
	}
	if observe < 0 {
		p.Hide()
		p.action("lost")
	} else if observe != 0 {
		p.action("observe")
	} else {
		p.action("dismiss")
	}
}

func (p *Panel) update() {
	n, s := &p.native, p.state
	if s.WindowID > math.MaxUint32 {
		p.Hide()
		return
	}
	if n.window == nil {
		n.handle = cgo.NewHandle(p)
		img := animator.PointerPNG()
		png := C.CBytes(img)
		defer C.free(png)
		n.window = C.workPreviewNew(p.owner.NativeWindow(), C.uintptr_t(n.handle), png, C.int(len(img)),
			C.double(p.icon.Width), C.double(p.icon.Height), C.double(p.icon.Hotspot.X), C.double(p.icon.Hotspot.Y))
		if n.window == nil {
			n.handle.Delete()
			return
		}
	}
	c := copyFor(s.Locale)
	var labels [5]*C.char
	for i, text := range []string{s.App, c.observe, c.unavailable, c.allow, c.settings} {
		labels[i] = C.CString(text)
		defer C.free(unsafe.Pointer(labels[i]))
	}
	if !s.HasPoint {
		s.X, s.Y = -1, -1
	}
	C.workPreviewUpdate(n.window, C.uint32_t(s.WindowID), C.uint32_t(s.PID), C.double(s.X), C.double(s.Y), C.double(s.Zoom),
		labels[0], labels[1], labels[2], labels[3], labels[4])
	if s.pressed {
		p.moveMarker()
	}
}

func (p *Panel) moveMarker() {
	if p.native.window != nil {
		var pressed C.int
		if p.state.pressed {
			pressed = 1
		}
		C.workPreviewPointer(p.native.window, C.double(p.state.X), C.double(p.state.Y), pressed)
	}
}

func (p *Panel) hide() {
	if p.native.window != nil {
		C.workPreviewHide(p.native.window)
	}
}

func (p *Panel) close() {
	n := &p.native
	if n.window != nil {
		C.workPreviewClose(n.window)
		n.window = nil
		n.handle.Delete()
	}
}
