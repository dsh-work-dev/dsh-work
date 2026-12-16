//go:build darwin && cgo && !server

#import <Cocoa/Cocoa.h>
#import <AVFoundation/AVFoundation.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>

extern void workPreviewAction(uintptr_t handle, int observe);

// All window and stream state is main-queue confined. Capture uses Work's own
// recording grant, never the unrelated grant made to the DSH helper.
@interface WorkPreviewCanvas : NSView
@end

API_AVAILABLE(macos(14.0))
@interface WorkPreview : NSPanel <SCStreamOutput, SCStreamDelegate>
@property(nonatomic, weak) NSWindow *workspace;
@property(nonatomic) uintptr_t handle;
@property(nonatomic, strong) SCStream *stream;
@property(nonatomic, strong) NSTimer *timer;
@property(nonatomic, strong) NSImageView *marker;
@property(nonatomic, strong) NSView *picture;
@property(nonatomic, strong) AVSampleBufferDisplayLayer *video;
@property(nonatomic, strong) NSTextField *heading, *failure;
@property(nonatomic, strong) NSButton *observe, *dismiss, *enable;
@property(nonatomic, copy) NSString *allowText, *settingsText;
@property(nonatomic) CGWindowID target;
@property(nonatomic) pid_t targetPID;
@property(nonatomic) NSUInteger generation;
@property(nonatomic) BOOL active, loading, failed, asked, positioned;
@property(nonatomic) NSSize source, iconSize;
@property(nonatomic) NSPoint point, hotspot, origin, dragStart;
@property(nonatomic) CGFloat edge, zoom;
@property(nonatomic) NSRect startFrame;
@property(nonatomic) NSRectEdge horizontal, vertical;
@property(nonatomic) BOOL resizing;
@property(nonatomic) BOOL pressed;
- (void)placeMarker;
- (void)refresh;
- (void)resetStream;
- (void)conceal;
@end

@implementation WorkPreviewCanvas
- (BOOL)acceptsFirstMouse:(NSEvent *)event {
    return YES;
}
- (NSView *)hitTest:(NSPoint)point {
    NSView *hit = [super hitTest:point];
    if (!hit)
        return nil;
    // The video and pointer are purely decorative. Deliver drags over either
    // to the canvas, including the corners used for aspect-ratio resizing.
    if (@available(macOS 14.0, *)) {
        WorkPreview *p = (WorkPreview *)self.window;
        CGFloat edge = 10 * p.zoom;
        NSPoint at = [self convertPoint:point fromView:self.superview];
        if ((at.x < edge || at.x > self.bounds.size.width - edge) &&
            (at.y < edge || at.y > self.bounds.size.height - edge))
            return self;
    }
    return [hit isKindOfClass:NSButton.class] ? hit : self;
}
- (void)mouseDown:(NSEvent *)event {
    if (@available(macOS 14.0, *)) {
        WorkPreview *p = (WorkPreview *)self.window;
        p.startFrame = p.frame;
        p.dragStart = NSEvent.mouseLocation;
        NSPoint at = event.locationInWindow;
        CGFloat corner = 10 * p.zoom;
        p.resizing = (at.x < corner || at.x > self.bounds.size.width - corner) &&
                     (at.y < corner || at.y > self.bounds.size.height - corner);
        p.horizontal = at.x < corner ? NSMinXEdge : NSMaxXEdge;
        p.vertical = at.y < corner ? NSMinYEdge : NSMaxYEdge;
    }
}
- (void)mouseDragged:(NSEvent *)event {
    if (@available(macOS 14.0, *)) {
        WorkPreview *p = (WorkPreview *)self.window;
        NSPoint now = NSEvent.mouseLocation;
        CGFloat dx = now.x - p.dragStart.x, dy = now.y - p.dragStart.y;
        NSRect frame = p.startFrame;
        if (p.resizing) {
            CGFloat w = frame.size.width + (p.horizontal == NSMinXEdge ? -dx : dx);
            CGFloat h = frame.size.height - 36 * p.zoom + (p.vertical == NSMinYEdge ? -dy : dy);
            CGFloat ratio = p.source.width / MAX(1, p.source.height);
            CGFloat height = (w * ratio + h) / (1 + ratio * ratio);
            p.edge = MIN(720, MAX(240, MAX(ratio, 1) * height / p.zoom));
            [p refresh];
            dx = (p.horizontal == NSMinXEdge ? frame.size.width - p.frame.size.width : 0);
            dy = (p.vertical == NSMinYEdge ? frame.size.height - p.frame.size.height : 0);
        }
        NSRect owner = [p.workspace convertRectToScreen:p.workspace.contentView.frame];
        p.origin =
            NSMakePoint((frame.origin.x + dx - owner.origin.x) / p.zoom,
                        (NSMaxY(owner) - NSMaxY(frame) - dy + frame.size.height - p.frame.size.height) / p.zoom);
        p.positioned = YES;
        [p refresh];
    }
}
@end

@implementation WorkPreview
- (BOOL)canBecomeKeyWindow {
    return NO;
}
- (BOOL)canBecomeMainWindow {
    return NO;
}
- (void)dispatchAction:(id)sender {
    if (self.handle && self.target)
        workPreviewAction(self.handle, sender == self.observe);
}
- (void)grant:(id)sender {
    if (!self.target)
        return;
    if (!CGPreflightScreenCaptureAccess()) {
        if (self.asked) {
            [[NSWorkspace sharedWorkspace]
                openURL:[NSURL
                            URLWithString:
                                @"x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"]];
        } else {
            self.asked = YES;
            CGRequestScreenCaptureAccess();
        }
    }
    [self refresh];
}
- (void)resetStream {
    self.generation++;
    self.loading = NO;
    self.failed = NO;
    SCStream *s = self.stream;
    self.stream = nil;
    if (s) {
        [s removeStreamOutput:self type:SCStreamOutputTypeScreen error:NULL];
        [s stopCaptureWithCompletionHandler:^(NSError *error){
        }];
    }
    [self.video.sampleBufferRenderer flushWithRemovalOfDisplayedImage:YES completionHandler:nil];
    self.marker.hidden = YES;
    self.picture.hidden = YES;
}
- (void)conceal {
    [self.timer invalidate];
    self.timer = nil;
    self.target = 0;
    self.active = NO;
    [self resetStream];
    [self.parentWindow removeChildWindow:self];
    [self orderOut:nil];
}
- (void)unavailable {
    [self resetStream];
    self.failed = YES;
    self.failure.hidden = NO;
}
- (void)startWindow:(SCWindow *)window {
    NSUInteger version = self.generation;
    __weak WorkPreview *weak = self;
    SCContentFilter *filter =
        [[SCContentFilter alloc] initWithDesktopIndependentWindow:window];
    SCStreamConfiguration *config = [SCStreamConfiguration new];
    CGFloat ratio =
        window.frame.size.width / MAX(1, window.frame.size.height);
    config.width = MAX(2, (NSInteger)(1440 * MIN(1, ratio)));
    config.height = MAX(2, (NSInteger)(1440 / MAX(1, ratio)));
    config.scalesToFit = YES;
    config.preservesAspectRatio = NO;
    config.ignoreShadowsSingleWindow = YES;
    config.showsCursor = NO;
    config.capturesAudio = NO;
    config.pixelFormat = kCVPixelFormatType_32BGRA;
    config.minimumFrameInterval = CMTimeMake(1, 15);
    config.queueDepth = 3;
    SCStream *stream = [[SCStream alloc] initWithFilter:filter
                                          configuration:config
                                               delegate:self];
    if (![stream addStreamOutput:self
                            type:SCStreamOutputTypeScreen
              sampleHandlerQueue:dispatch_get_main_queue()
                           error:NULL]) {
        [self unavailable];
        return;
    }
    self.stream = stream;
    [stream startCaptureWithCompletionHandler:^(NSError *error) {
        if (error)
            dispatch_async(dispatch_get_main_queue(), ^{
                WorkPreview *owner = weak;
                if (owner.generation == version)
                    [owner unavailable];
            });
    }];
}

- (void)begin {
    self.loading = YES;
    NSUInteger version = ++self.generation;
    __weak WorkPreview *weak = self;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC), dispatch_get_main_queue(), ^{
        WorkPreview *p = weak;
        if (p.generation == version && p.picture.hidden)
            [p unavailable];
    });
    void (^ready)(SCShareableContent *, NSError *) = ^(SCShareableContent *set, NSError *error) {
        dispatch_async(dispatch_get_main_queue(), ^{
            WorkPreview *p = weak;
            if (!p || p.generation != version)
                return;
            p.loading = NO;
            for (SCWindow *w in set.windows) {
                if (w.windowID == p.target && w.owningApplication.processID == p.targetPID) {
                    [p startWindow:w];
                    return;
                }
            }
            [p unavailable];
        });
    };
    [SCShareableContent getShareableContentExcludingDesktopWindows:YES
                                      onScreenWindowsOnly:YES completionHandler:ready];
}
- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (self.stream == stream)
            [self unavailable];
    });
}
- (void)stream:(SCStream *)stream didOutputSampleBuffer:(CMSampleBufferRef)sample ofType:(SCStreamOutputType)type {
    if (self.stream != stream || type != SCStreamOutputTypeScreen || !CMSampleBufferIsValid(sample) ||
        !CMSampleBufferGetImageBuffer(sample))
        return;
    NSArray *attachments = (__bridge NSArray *)CMSampleBufferGetSampleAttachmentsArray(sample, false);
    NSDictionary *frame = attachments.firstObject;
    if (!frame || [frame[SCStreamFrameInfoStatus] integerValue] != SCFrameStatusComplete)
        return;
    AVSampleBufferVideoRenderer *renderer = self.video.sampleBufferRenderer;
    if (renderer.status == AVQueuedSampleBufferRenderingStatusFailed)
        [renderer flush];
    if (!renderer.readyForMoreMediaData)
        return;
    NSMutableArray *display = (__bridge NSMutableArray *)CMSampleBufferGetSampleAttachmentsArray(sample, true);
    NSMutableDictionary *params = display.firstObject;
    params[(__bridge NSString *)kCMSampleAttachmentKey_DisplayImmediately] = @YES;
    [renderer enqueueSampleBuffer:sample];
    self.picture.hidden = NO;
}
- (BOOL)resolveSource {
    NSArray *rows = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, self.target));
    NSDictionary *info = rows.firstObject;
    CGRect bounds;
    pid_t pid = [info[(__bridge NSString *)kCGWindowOwnerPID] intValue];
    NSDictionary *rect = info[(__bridge NSString *)kCGWindowBounds];
    if (!pid || pid == NSProcessInfo.processInfo.processIdentifier || (self.targetPID && pid != self.targetPID) ||
        ![info[(__bridge NSString *)kCGWindowIsOnscreen] boolValue] || !rect ||
        !CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)rect, &bounds) || CGRectIsEmpty(bounds))
        return NO;
    self.targetPID = pid;
    self.source = bounds.size;
    return YES;
}
- (void)refresh {
    if (!self.target)
        return;
    NSWindow *owner = self.workspace;
    if (!owner.visible || owner.miniaturized || owner.attachedSheet || NSApp.hidden) {
        if (self.active) {
            self.active = NO;
            [self resetStream];
            [owner removeChildWindow:self];
            [self orderOut:nil];
        }
        return;
    }
    if (![self resolveSource]) {
        [self conceal];
        if (self.handle)
            workPreviewAction(self.handle, -1);
        return;
    }
    BOOL allowed = CGPreflightScreenCaptureAccess();
    if (!allowed) {
        if (self.stream || self.loading || self.failed)
            [self resetStream];
        self.source = NSMakeSize(16, 9);
    } else if (!self.failed && !self.stream && !self.loading)
        [self begin];
    self.failure.hidden = !self.failed;
    self.enable.hidden = allowed;
    self.enable.title = self.asked ? self.settingsText : self.allowText;
    CGFloat z = self.zoom, bar = 36 * z;
    NSRect client = [owner convertRectToScreen:owner.contentView.frame];
    CGFloat bottom = MIN(108 * z, client.size.height / 4);
    NSRect room = NSMakeRect(NSMinX(client) + 12 * z, NSMinY(client) + bottom + 12 * z,
                             MAX(1, client.size.width - 24 * z), MAX(1, client.size.height - bottom - 64 * z));
    CGFloat ratio = self.source.width / MAX(1, self.source.height);
    CGFloat w = MIN(self.edge * z * MIN(1, ratio), MIN(.6 * room.size.width, .6 * room.size.height * ratio));
    CGFloat h = w / ratio;
    NSSize size = NSMakeSize(MAX(220 * z, w), MAX(46 * z, h) + bar);
    CGFloat x = self.positioned ? NSMinX(client) + self.origin.x * z : NSMaxX(room) - size.width;
    CGFloat y = self.positioned ? NSMaxY(client) - self.origin.y * z - size.height : NSMaxY(room) - size.height;
    NSRect frame = NSMakeRect(MAX(NSMinX(room), MIN(x, NSMaxX(room) - size.width)),
                              MAX(NSMinY(room), MIN(y, NSMaxY(room) - size.height)), size.width, size.height);
    if (!NSEqualRects(self.frame, frame))
        [self setFrame:frame display:YES];
    self.heading.frame = NSMakeRect(10 * z, size.height - 28 * z, size.width - 116 * z, 20 * z);
    self.observe.frame = NSMakeRect(size.width - 104 * z, size.height - bar, 68 * z, bar);
    self.dismiss.frame = NSMakeRect(size.width - 36 * z, size.height - bar, 34 * z, bar);
    self.failure.frame = NSMakeRect(4, (size.height - bar - 30) / 2, size.width - 8, 30);
    self.enable.frame = NSMakeRect(6, (size.height - bar - 36) / 2, size.width - 12, 36);
    self.picture.frame = NSMakeRect((size.width - w) / 2, (size.height - bar - h) / 2, w, h);
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    self.video.frame = self.picture.bounds;
    [CATransaction commit];
    [self placeMarker];
    if (!self.active) {
        self.active = YES;
        [owner addChildWindow:self ordered:NSWindowAbove];
        [self orderFront:nil];
    }
}
- (void)placeMarker {
    CGFloat w = NSWidth(self.picture.bounds), h = NSHeight(self.picture.bounds);
    CGFloat z = self.zoom * (self.pressed ? .86 : 1);
    self.marker.hidden = self.point.x < 0 || self.point.y < 0 || self.point.x >= self.source.width ||
                         self.point.y >= self.source.height;
    if (!self.marker.hidden) {
        self.marker.frame =
            NSMakeRect(self.point.x * w / self.source.width - self.hotspot.x * z,
                       h - self.point.y * h / self.source.height - (self.iconSize.height - self.hotspot.y) * z,
                       self.iconSize.width * z, self.iconSize.height * z);
    }
}
@end

void *workPreviewNew(void *window, uintptr_t handle, void *bytes, int length, double width, double height,
                     double hx, double hy) {
    if (@available(macOS 14.0, *)) {
        if (!window)
            return NULL;
        WorkPreview *p = [[WorkPreview alloc]
            initWithContentRect:NSMakeRect(0, 0, 360, 252)
                      styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                        backing:NSBackingStoreBuffered
                          defer:NO];
        p.workspace = (__bridge NSWindow *)window;
        p.handle = handle;
        p.edge = 360;
        p.releasedWhenClosed = NO;
        p.sharingType = NSWindowSharingNone;
        p.hidesOnDeactivate = NO;
        p.hasShadow = YES;
        p.backgroundColor = NSColor.windowBackgroundColor;
        WorkPreviewCanvas *canvas = [[WorkPreviewCanvas alloc] initWithFrame:p.contentView.bounds];
        p.contentView = canvas;
        p.heading = [NSTextField labelWithString:@""];
        p.heading.lineBreakMode = NSLineBreakByTruncatingTail;
        p.observe = [NSButton buttonWithTitle:@"" target:p action:@selector(dispatchAction:)];
        p.dismiss = [NSButton buttonWithTitle:@"✕" target:p action:@selector(dispatchAction:)];
        p.enable = [NSButton buttonWithTitle:@"" target:p action:@selector(grant:)];
        p.observe.bordered = NO;
        p.dismiss.bordered = NO;
        p.failure = [NSTextField labelWithString:@""];
        p.failure.alignment = NSTextAlignmentCenter;
        p.picture = [NSView new];
        p.picture.wantsLayer = YES;
        p.picture.layer.masksToBounds = YES;
        p.picture.hidden = YES;
        p.video = [AVSampleBufferDisplayLayer layer];
        p.video.videoGravity = AVLayerVideoGravityResize;
        [p.picture.layer addSublayer:p.video];
        p.iconSize = NSMakeSize(width, height);
        p.hotspot = NSMakePoint(hx, hy);
        p.marker = [NSImageView imageViewWithImage:[[NSImage alloc] initWithData:[NSData dataWithBytes:bytes
                                                                                                length:length]]];
        p.marker.imageScaling = NSImageScaleAxesIndependently;
        [p.picture addSubview:p.marker];
        for (NSView *view in @[ p.picture, p.heading, p.observe, p.dismiss, p.failure, p.enable ])
            [canvas addSubview:view];
        return (__bridge_retained void *)p;
    }
    return NULL;
}
void workPreviewUpdate(void *native, uint32_t target, uint32_t pid, double x, double y, double zoom,
                       const char *app, const char *watch, const char *failure, const char *allow,
                       const char *settings) {
    if (@available(macOS 14.0, *)) {
        WorkPreview *p = (__bridge WorkPreview *)native;
        if (p.target != target) {
            [p conceal];
            p.targetPID = (pid_t)pid;
            p.target = target;
        }
        p.zoom = zoom;
        p.pressed = NO;
        p.point = NSMakePoint(x, y);
        p.heading.stringValue = @(app);
        p.observe.title = @(watch);
        p.failure.stringValue = @(failure);
        p.allowText = @(allow);
        p.settingsText = @(settings);
        if (!p.timer) {
            __weak WorkPreview *weak = p;
            p.timer = [NSTimer scheduledTimerWithTimeInterval:.2
                                                      repeats:YES
                                                        block:^(NSTimer *timer) {
                                                            [weak refresh];
                                                        }];
        }
        [p refresh];
    }
}
void workPreviewPointer(void *native, double x, double y, int pressed) {
    if (@available(macOS 14.0, *)) {
        WorkPreview *p = (__bridge WorkPreview *)native;
        p.point = NSMakePoint(x, y);
        p.pressed = pressed != 0;
        [p placeMarker];
    }
}
void workPreviewHide(void *native) {
    if (@available(macOS 14.0, *))
        [(__bridge WorkPreview *)native conceal];
}
void workPreviewClose(void *native) {
    if (@available(macOS 14.0, *)) {
        WorkPreview *p = (__bridge_transfer WorkPreview *)native;
        p.handle = 0;
        [p conceal];
        [p close];
    }
}
