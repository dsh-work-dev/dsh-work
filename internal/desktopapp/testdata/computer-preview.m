// Exercise the production AppKit bridge on the main thread. Only the
// independent test window is eligible for capture. Never request access.
#import "../../computerpreview/preview_darwin.m"

static int action;
void workPreviewAction(uintptr_t handle, int observe) {
    action = observe;
}

static void check(BOOL ok, const char *message) {
    if (!ok) {
        fprintf(stderr, "%s\n", message);
        exit(1);
    }
}

static BOOL waitFor(BOOL (^ready)(void)) {
    NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:6];
    while (!ready() && deadline.timeIntervalSinceNow > 0) {
        [NSRunLoop.currentRunLoop runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.02]];
    }
    return ready();
}

static BOOL displaying(WorkPreview *panel) {
    if (panel.picture.hidden)
        return NO;
    AVSampleBufferVideoRenderer *renderer = panel.video.sampleBufferRenderer;
    if (@available(macOS 14.4, *)) {
        CVPixelBufferRef pixels = [renderer copyDisplayedPixelBuffer];
        if (!pixels)
            return NO;
        size_t width = CVPixelBufferGetWidth(pixels), height = CVPixelBufferGetHeight(pixels);
        check(width * 5 == height * 8 && width > 0, "incorrect source aspect ratio");
        check(CVPixelBufferGetPixelFormatType(pixels) == kCVPixelFormatType_32BGRA &&
              CVPixelBufferLockBaseAddress(pixels, kCVPixelBufferLock_ReadOnly) == kCVReturnSuccess,
              "unreadable preview");
        // The button and its label must be distinguishable from the background.
        const uint8_t *base = CVPixelBufferGetBaseAddress(pixels);
        size_t stride = CVPixelBufferGetBytesPerRow(pixels);
        int low = 255, high = 0;
        for (size_t y = height / 3; y < 2 * height / 3; y += 2) {
            for (size_t x = width / 3; x < 2 * width / 3; x += 2) {
                int green = base[y * stride + 4 * x + 1];
                low = MIN(low, green);
                high = MAX(high, green);
            }
        }
        CVPixelBufferUnlockBaseAddress(pixels, kCVPixelBufferLock_ReadOnly);
        CVPixelBufferRelease(pixels);
        return high - low > 32;
    }
    return renderer.status == AVQueuedSampleBufferRenderingStatusRendering;
}

int main(int argc, const char **argv) {
    @autoreleasepool {
        if (argc != 4 && argc != 5) return 2;
        [NSApplication.sharedApplication setActivationPolicy:NSApplicationActivationPolicyProhibited];
        [NSApp finishLaunching];
        NSPanel *owner = [[NSPanel alloc] initWithContentRect:NSMakeRect(-18000, -18000, 1200, 900)
            styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
            backing:NSBackingStoreBuffered defer:NO];
        owner.hidesOnDeactivate = NO;
        owner.ignoresMouseEvents = YES;
        [owner orderFront:nil];
        check(owner.visible && NSMaxX(owner.frame) < 0, "owner must be offscreen");
        NSData *icon = [NSData dataWithContentsOfFile:@(argv[3])];
        check(icon.length > 0, "missing pointer artwork");
        void *handle = workPreviewNew((__bridge void *)owner, 1, (void *)icon.bytes, (int)icon.length, 45, 43.2, 7.2, 7.2);
        WorkPreview *panel = (__bridge WorkPreview *)handle;
        check(panel != nil, "preview creation failed");
        uint32_t pid = atoi(argv[1]), window = atoi(argv[2]);
        BOOL allowed = CGPreflightScreenCaptureAccess();
        if (argc == 5) {
            check(allowed, "live agent preview requires existing recording access");
            char command[16];
            double x, y;
            while (scanf("%15s %lf %lf", command, &x, &y) == 3) {
                NSString *op = @(command);
                if ([op isEqual:@"preview"]) {
                    [owner orderFront:nil];
                    workPreviewUpdate(handle, window, pid, x, y, 1, "Fixture", "Watch", "Unavailable", "Enable", "Settings");
                    check(waitFor(^BOOL{ return panel.visible && displaying(panel); }), "live preview missing");
                    check(!panel.marker.hidden && panel.parentWindow == owner, "pointer or owner missing");
                } else {
                    workPreviewHide(handle);
                    BOOL hide = [op isEqual:@"hide"];
                    if (hide) [owner orderOut:nil]; else [owner orderFront:nil];
                    check(owner.visible != hide && !panel.visible && !panel.parentWindow, "workspace handoff failed");
                }
                puts(command);
                fflush(stdout);
            }
            workPreviewClose(handle);
            return 0;
        }
        for (NSNumber *scale in @[@1, @1.5]) {
            double zoom = scale.doubleValue;
            workPreviewUpdate(handle, window, pid, 160, 100, zoom, "Fixture", "Watch", "Unavailable", "Enable", "Settings");
            check(panel.visible && panel.parentWindow == owner && NSContainsRect(owner.frame, panel.frame) &&
                  !panel.canBecomeKeyWindow && !panel.keyWindow, "preview not attached or misplaced");
            if (allowed) {
                check(waitFor(^BOOL{ return displaying(panel); }), "no visible fixture content from ScreenCaptureKit");
                NSRect box = panel.picture.bounds, marker = panel.marker.frame;
                check(!panel.marker.hidden && panel.marker.image &&
                      fabs(NSMinX(marker) + 7.2 * zoom - NSMidX(box)) < 1 &&
                      fabs(NSMaxY(marker) - 7.2 * zoom - NSMidY(box)) < 1, "wrong pointer hotspot");
                workPreviewPointer(handle, 128, 100, 1);
                NSRect pressed = panel.marker.frame;
                CGFloat ratio = NSWidth(pressed) / NSWidth(marker);
                check(!panel.marker.hidden && ratio > 0 && ratio < 1 &&
                      fabs(NSMinX(pressed) + 7.2 * zoom * ratio - NSWidth(box) * .4) < 1 &&
                      fabs(NSMaxY(pressed) - 7.2 * zoom * ratio - NSMidY(box)) < 1,
                      "pressed pointer lost its hotspot");
                workPreviewPointer(handle, 160, 100, 0);
                check(!panel.marker.hidden && NSEqualRects(panel.marker.frame, marker),
                      "released pointer did not return to the center");
            } else {
                check(panel.picture.hidden && !panel.enable.hidden && [panel.enable.title isEqual:@"Enable"],
                      "no recording access: expected opt-in and no image");
            }
            [owner orderOut:nil];
            check(waitFor(^BOOL{ return !panel.visible && !panel.parentWindow && panel.picture.hidden; }),
                  "hidden owner retained preview");
            [owner orderFront:nil];
            check(waitFor(^BOOL{
                return panel.visible && panel.parentWindow == owner && (!allowed || displaying(panel));
            }), "preview did not return with owner");
        }
        [panel.observe performClick:nil];
        check(action == 1, "watch action missing");
        [panel.dismiss performClick:nil];
        check(action == 0, "dismiss action missing");
        workPreviewHide(handle);
        check(!panel.visible && !panel.parentWindow && panel.picture.hidden, "hide retained preview");
        workPreviewUpdate(handle, window, getpid(), 0, 0, 1, "Other", "Watch", "Unavailable", "Enable", "Settings");
        check(action == -1 && !panel.visible, "mismatched owner did not revoke preview");
        workPreviewClose(handle);
        puts(allowed ? "Live frames and pointer verified" : "Recording unavailable; verified permission fallback");
    }
    return 0;
}
