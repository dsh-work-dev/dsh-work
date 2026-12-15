//go:build darwin && cgo && !server

package desktopapp

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework CoreGraphics
#import <Cocoa/Cocoa.h>

static int workTargetFrame(uint32_t wid, CGRect *r) {
 CFArrayRef rows=CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow,wid);
 if(!rows)return 0;
 int pid=0;
 if(CFArrayGetCount(rows)==1){
  NSDictionary *item=(__bridge NSDictionary*)CFArrayGetValueAtIndex(rows,0);
  if([item[(__bridge NSString*)kCGWindowIsOnscreen] boolValue] &&
     CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)item[(__bridge NSString*)kCGWindowBounds],r))
      pid=[item[(__bridge NSString*)kCGWindowOwnerPID] intValue];
 }
 CFRelease(rows);
 return pid;
}
static int workRevealApp(int pid){
 return [[NSRunningApplication runningApplicationWithProcessIdentifier:pid] activateWithOptions:0];
}
static int workTargetVisible(uint32_t wid, double x, double y){
 CFArrayRef above=CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenAboveWindow|kCGWindowListExcludeDesktopElements,wid);
 if(!above)return 0;
 int clear=1;
 for(NSDictionary *info in (__bridge NSArray*)above){
  CGRect r;
  if(CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)info[(__bridge NSString*)kCGWindowBounds],&r) &&
   CGRectContainsPoint(r,CGPointMake(x,y))) {clear=0;break;}
 }
 CFRelease(above);
 return clear;
}
*/
import "C"

func visualFrame(id uint64) (frame, bool) {
	if id>>32 != 0 {
		return frame{}, false
	}
	var r C.CGRect
	pid := C.workTargetFrame(C.uint32_t(id), &r)
	return frame{uint32(pid), int(r.origin.x), int(r.origin.y), int(r.size.width), int(r.size.height)}, pid > 0
}
func revealComputerTarget(id uint64) bool {
	f, ok := visualFrame(id)
	return ok && C.workRevealApp(C.int(f.pid)) != 0
}
func uncovered(id uint64, x, y int) bool {
	return C.workTargetVisible(C.uint32_t(id), C.double(x), C.double(y)) != 0
}
