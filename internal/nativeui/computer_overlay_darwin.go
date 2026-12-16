//go:build darwin && cgo && !server

package nativeui

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
static void workOrderFront(void *ptr, int overlay) {
 NSWindow *window = (__bridge NSWindow *)ptr;
 if (overlay) window.sharingType = NSWindowSharingNone;
 [window orderFrontRegardless];
}
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

func RestoreWorkspace(w *application.WebviewWindow) {
	C.workOrderFront(w.NativeWindow(), 0)
}

func ShowComputerOverlay(w *application.WebviewWindow, x, y int, pointer bool) {
	w.SetPosition(x, y)
	C.workOrderFront(w.NativeWindow(), 1)
}

func ShowComputerPointer(w *application.WebviewWindow, x, y float64, target uint64, hotspotX, hotspotY float64) {
	ShowComputerOverlay(w, int(x-hotspotX), int(y-hotspotY), true)
}
