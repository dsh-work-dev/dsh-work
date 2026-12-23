//go:build darwin && cgo && !server

package macpermissions

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -fblocks
#cgo LDFLAGS: -framework Cocoa -framework ApplicationServices -framework CoreGraphics
#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#import <stdlib.h>
#import <string.h>

// The guide mirrors the DSH helper's own panel: a borderless panel that
// follows the System Settings window, hides while its application card is
// dragged, and closes once the permission it waits for is granted.
static NSPanel *dshGuidePanel = nil;
static NSTimer *dshGuideTimer = nil;
static NSTextField *dshGuideInstruction = nil;
static NSTextField *dshGuideFailure = nil;
static NSRunningApplication *dshGuideReturn = nil;
static NSURL *dshGuideApplication = nil;
static NSString *dshGuideFinderLabel = nil;
static NSString *dshGuideUnavailable = nil;
static NSString *dshGuideSettingsMessage = nil;
static CGWindowID dshGuideSettingsWindow = 0;
static BOOL dshGuideDragging = NO;
static BOOL dshGuideSettingsFailed = NO;
static BOOL dshGuideCheckSelf = YES;
static int dshGuideKind = 0;

static BOOL dshGuideGranted(void) {
    if (!dshGuideCheckSelf) return NO;
    return dshGuideKind == 0 ? (AXIsProcessTrusted() ? YES : NO) : (CGPreflightScreenCaptureAccess() ? YES : NO);
}

static void dshGuideDismiss(BOOL activatePrevious) {
    [dshGuideTimer invalidate];
    dshGuideTimer = nil;
    NSRunningApplication *previous = dshGuideReturn;
    dshGuideReturn = nil;
    NSPanel *panel = dshGuidePanel;
    dshGuidePanel = nil;
    dshGuideInstruction = nil;
    dshGuideFailure = nil;
    dshGuideApplication = nil;
    dshGuideFinderLabel = nil;
    dshGuideUnavailable = nil;
    dshGuideSettingsMessage = nil;
    dshGuideSettingsWindow = 0;
    dshGuideDragging = NO;
    dshGuideSettingsFailed = NO;
    dshGuideCheckSelf = YES;
    [panel close];
    if (activatePrevious && previous && !previous.isTerminated) [previous activateWithOptions:0];
}

static void dshGuideShowFailure(NSString *message) {
    if (!dshGuideFailure || !message) return;
    dshGuideFailure.stringValue = message;
    dshGuideFailure.hidden = NO;
}

@interface DSHGuidePanel : NSPanel
@property (nonatomic, copy) void (^onDismiss)(void);
@property (nonatomic, copy) void (^onBack)(void);
@end

@implementation DSHGuidePanel
- (BOOL)canBecomeKey { return YES; }
- (void)cancelOperation:(id)sender { if (self.onDismiss) self.onDismiss(); }
- (void)goBack:(id)sender { if (self.onBack) self.onBack(); }
@end

@interface DSHGuideApplicationView : NSView <NSDraggingSource>
@property (nonatomic, copy) void (^dragBegan)(void);
@property (nonatomic, copy) void (^dragEnded)(NSDragOperation operation);
@property (nonatomic, copy) void (^reportFailure)(void);
- (instancetype)initWithURL:(NSURL *)url finderLabel:(NSString *)label;
- (void)showInFinder;
@end

@implementation DSHGuideApplicationView {
    NSURL *_url;
    NSImage *_icon;
}

- (instancetype)initWithURL:(NSURL *)url finderLabel:(NSString *)label {
    self = [super initWithFrame:NSZeroRect];
    if (!self) return nil;
    _url = url;
    _icon = [[NSWorkspace sharedWorkspace] iconForFile:url.path];
    self.translatesAutoresizingMaskIntoConstraints = NO;
    self.wantsLayer = YES;
    self.layer.backgroundColor = [NSColor controlBackgroundColor].CGColor;
    self.layer.cornerRadius = 8;
    self.layer.borderWidth = 0.5;
    self.layer.borderColor = [NSColor separatorColor].CGColor;

    NSImageView *image = [[NSImageView alloc] initWithFrame:NSZeroRect];
    image.image = _icon;
    NSTextField *name = [NSTextField labelWithString:url.lastPathComponent];
    name.font = [NSFont systemFontOfSize:15];
    image.translatesAutoresizingMaskIntoConstraints = NO;
    name.translatesAutoresizingMaskIntoConstraints = NO;
    [self addSubview:image];
    [self addSubview:name];
    [NSLayoutConstraint activateConstraints:@[
        [image.leadingAnchor constraintEqualToAnchor:self.leadingAnchor constant:10],
        [image.centerYAnchor constraintEqualToAnchor:self.centerYAnchor],
        [image.widthAnchor constraintEqualToConstant:30],
        [image.heightAnchor constraintEqualToConstant:30],
        [name.leadingAnchor constraintEqualToAnchor:image.trailingAnchor constant:10],
        [name.trailingAnchor constraintLessThanOrEqualToAnchor:self.trailingAnchor constant:-10],
        [name.centerYAnchor constraintEqualToAnchor:self.centerYAnchor],
    ]];
    self.accessibilityElement = YES;
    self.accessibilityRole = NSAccessibilityButtonRole;
    self.accessibilityLabel = url.lastPathComponent;
    self.accessibilityHelp = label;

    NSMenu *menu = [[NSMenu alloc] init];
    NSMenuItem *reveal = [[NSMenuItem alloc] initWithTitle:label ?: @"" action:@selector(showInFinder) keyEquivalent:@""];
    reveal.target = self;
    [menu addItem:reveal];
    self.menu = menu;
    return self;
}

- (BOOL)acceptsFirstResponder { return YES; }
- (BOOL)needsPanelToBecomeKey { return YES; }
- (NSView *)hitTest:(NSPoint)point { return [super hitTest:point] == nil ? nil : self; }
- (void)resetCursorRects { [self addCursorRect:self.bounds cursor:[NSCursor openHandCursor]]; }
- (void)mouseDown:(NSEvent *)event { [self.window makeFirstResponder:self]; }

- (void)mouseDragged:(NSEvent *)event {
    NSDraggingItem *item = [[NSDraggingItem alloc] initWithPasteboardWriter:_url];
    [item setDraggingFrame:NSMakeRect(10, 7, 30, 30) contents:_icon];
    [self beginDraggingSessionWithItems:@[item] event:event source:self];
}

- (BOOL)accessibilityPerformPress { [self showInFinder]; return YES; }

- (void)keyDown:(NSEvent *)event {
    if (event.keyCode == 36 || event.keyCode == 49) [self showInFinder];
    else [super keyDown:event];
}

- (void)showInFinder { [[NSWorkspace sharedWorkspace] activateFileViewerSelectingURLs:@[_url]]; }

- (NSDragOperation)draggingSession:(NSDraggingSession *)session sourceOperationMaskForDraggingContext:(NSDraggingContext)context {
    return NSDragOperationCopy;
}
- (BOOL)ignoreModifierKeysForDraggingSession:(NSDraggingSession *)session { return YES; }
- (void)draggingSession:(NSDraggingSession *)session willBeginAtPoint:(NSPoint)screenPoint { if (self.dragBegan) self.dragBegan(); }
- (void)draggingSession:(NSDraggingSession *)session endedAtPoint:(NSPoint)screenPoint operation:(NSDragOperation)operation {
    if (self.dragEnded) self.dragEnded(operation);
}

@end

static NSImage *dshGuideMask(void) {
    CGFloat radius = 18;
    NSSize size = NSMakeSize(radius * 2 + 1, radius * 2 + 1);
    NSImage *image = [NSImage imageWithSize:size flipped:NO drawingHandler:^BOOL(NSRect rect) {
        [[NSColor blackColor] setFill];
        [[NSBezierPath bezierPathWithRoundedRect:rect xRadius:radius yRadius:radius] fill];
        return YES;
    }];
    image.capInsets = NSEdgeInsetsMake(radius, radius, radius, radius);
    image.resizingMode = NSImageResizingModeStretch;
    return image;
}

// Settings windows and front-to-back layer-0 window order in AppKit coordinates.
static NSDictionary *dshGuideSettingsSnapshot(CGFloat primaryHeight) {
    NSRunningApplication *settings = [NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.apple.systempreferences"].firstObject;
    if (!settings) return @{@"targets": @[], @"order": @[]};
    NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID));
    NSMutableArray<NSDictionary *> *targets = [NSMutableArray array];
    NSMutableArray<NSNumber *> *order = [NSMutableArray array];
    for (NSDictionary *window in windows) {
        if ([window[(__bridge NSString *)kCGWindowLayer] intValue] != 0) continue;
        NSNumber *number = window[(__bridge NSString *)kCGWindowNumber];
        if (!number) continue;
        [order addObject:number];
        if ([window[(__bridge NSString *)kCGWindowOwnerPID] intValue] != settings.processIdentifier) continue;
        NSDictionary *bounds = window[(__bridge NSString *)kCGWindowBounds];
        if (!bounds) continue;
        CGRect rect = CGRectZero;
        if (!CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)bounds, &rect)) continue;
        if (rect.size.width <= 200 || rect.size.height <= 200) continue;
        NSRect frame = NSMakeRect(rect.origin.x, primaryHeight - CGRectGetMaxY(rect), rect.size.width, rect.size.height);
        [targets addObject:@{@"id": number, @"frame": [NSValue valueWithRect:frame]}];
    }
    return @{@"targets": targets, @"order": order};
}

static BOOL dshGuideNeedsOrdering(CGWindowID guide, CGWindowID target, NSArray<NSNumber *> *frontToBack) {
    NSUInteger targetIndex = [frontToBack indexOfObject:@(target)];
    if (targetIndex == NSNotFound) return NO;
    NSUInteger guideIndex = [frontToBack indexOfObject:@(guide)];
    if (guideIndex == NSNotFound) return YES;
    return guideIndex + 1 != targetIndex;
}

static void dshGuideUpdatePosition(void) {
    if (!dshGuidePanel || dshGuideDragging) return;
    NSScreen *primary = NSScreen.screens.firstObject;
    if (!primary) return;
    NSDictionary *snapshot = dshGuideSettingsSnapshot(primary.frame.size.height);
    NSArray<NSDictionary *> *windows = snapshot[@"targets"];
    NSArray<NSNumber *> *order = snapshot[@"order"];
    NSDictionary *target = nil;
    if (dshGuideSettingsWindow != 0) {
        for (NSDictionary *window in windows) {
            if ([window[@"id"] unsignedIntValue] == dshGuideSettingsWindow) { target = window; break; }
        }
        if (!target) { dshGuideDismiss(NO); return; }
    } else {
        for (NSDictionary *window in windows) {
            if (!target) { target = window; continue; }
            NSRect candidate = [window[@"frame"] rectValue];
            NSRect current = [target[@"frame"] rectValue];
            if (candidate.size.width * candidate.size.height > current.size.width * current.size.height) target = window;
        }
        if (target) dshGuideSettingsWindow = [target[@"id"] unsignedIntValue];
        else if (!dshGuideSettingsFailed) return;
    }

    NSRect settings = target ? [target[@"frame"] rectValue] : NSZeroRect;
    NSScreen *screen = primary;
    if (target) {
        CGFloat best = -1;
        for (NSScreen *candidate in NSScreen.screens) {
            NSRect intersection = NSIntersectionRect(candidate.frame, settings);
            CGFloat area = NSIsEmptyRect(intersection) ? 0 : intersection.size.width * intersection.size.height;
            if (area > best) { best = area; screen = candidate; }
        }
    }
    NSRect visible = screen.visibleFrame;
    CGFloat width = MIN(620, MAX(360, (target ? settings.size.width : visible.size.width) - 48));
    width = MIN(width, MAX(1, visible.size.width - 24));
    dshGuideInstruction.preferredMaxLayoutWidth = width - 122;
    dshGuideFailure.preferredMaxLayoutWidth = width - 32;
    CGFloat headingHeight = MAX(32, dshGuideInstruction.fittingSize.height);
    CGFloat failureHeight = dshGuideFailure.isHidden ? 0 : 10 + dshGuideFailure.fittingSize.height;
    CGFloat height = MAX(128, ceil(headingHeight + 10 + 44 + 28 + failureHeight));
    CGFloat x = (target ? NSMidX(settings) : NSMidX(visible)) - width / 2;
    x = MIN(MAX(x, NSMinX(visible) + 12), MAX(NSMinX(visible) + 12, NSMaxX(visible) - width - 12));
    CGFloat y = (target ? NSMinY(settings) : NSMinY(visible)) + 8;
    y = MIN(MAX(y, NSMinY(visible) + 12), MAX(NSMinY(visible) + 12, NSMaxY(visible) - height - 12));
    NSRect frame = NSMakeRect(x, y, width, height);
    if (!NSEqualRects(dshGuidePanel.frame, frame)) {
        [dshGuidePanel setFrame:frame display:YES];
        [dshGuidePanel invalidateShadow];
    }
    if (target) {
        CGWindowID identifier = [target[@"id"] unsignedIntValue];
        CGWindowID guideID = (CGWindowID)dshGuidePanel.windowNumber;
        if (!dshGuidePanel.isVisible || dshGuideNeedsOrdering(guideID, identifier, order)) {
            [dshGuidePanel orderWindow:NSWindowAbove relativeTo:(NSInteger)identifier];
        }
    } else if (!dshGuidePanel.isVisible) {
        [dshGuidePanel orderFrontRegardless];
    }
}

// Returns 0 when the guide runs, 1 when the application cannot be authorized,
// and 2 when System Settings could not open.
int dsh_permission_guide(const char *appPath, const char *instruction, const char *backLabel,
                         const char *finderLabel, const char *unavailableMessage,
                         const char *settingsMessage, int kind, double interval, int checkSelf) {
    @autoreleasepool {
        NSString *path = [NSString stringWithUTF8String:appPath];
        if (!path || ![path.pathExtension isEqualToString:@"app"]) return 1;
        NSURL *url = [NSURL fileURLWithPath:path];
        NSBundle *bundle = [NSBundle bundleWithURL:url];
        NSString *executable = bundle.executablePath;
        if (!bundle.bundleIdentifier || !executable ||
            ![[NSFileManager defaultManager] isExecutableFileAtPath:executable]) return 1;

        NSRunningApplication *previous = NSWorkspace.sharedWorkspace.frontmostApplication;
        dshGuideDismiss(NO);
        dshGuideKind = kind;
        dshGuideCheckSelf = checkSelf != 0 ? YES : NO;
        dshGuideApplication = url;
        dshGuideFinderLabel = [NSString stringWithUTF8String:finderLabel];
        dshGuideUnavailable = [NSString stringWithUTF8String:unavailableMessage];
        dshGuideSettingsMessage = [NSString stringWithUTF8String:settingsMessage];
        dshGuideReturn = [previous.bundleIdentifier isEqualToString:@"com.apple.systempreferences"] ? nil : previous;

        NSString *name = url.lastPathComponent;
        NSString *text = [[NSString stringWithUTF8String:instruction] stringByReplacingOccurrencesOfString:@"{application}" withString:name];
        if (!dshGuideGranted()) {
            DSHGuidePanel *panel = [[DSHGuidePanel alloc] initWithContentRect:NSMakeRect(0, 0, 620, 128)
                styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                backing:NSBackingStoreBuffered defer:NO];
            panel.releasedWhenClosed = NO;
            panel.opaque = NO;
            panel.backgroundColor = [NSColor clearColor];
            panel.hasShadow = YES;
            panel.level = NSNormalWindowLevel;
            panel.floatingPanel = NO;
            panel.hidesOnDeactivate = NO;
            panel.becomesKeyOnlyIfNeeded = YES;
            panel.collectionBehavior = NSWindowCollectionBehaviorMoveToActiveSpace | NSWindowCollectionBehaviorFullScreenAuxiliary;
            panel.title = name;
            panel.accessibilityLabel = text;
            __weak DSHGuidePanel *weakPanel = panel;
            panel.onDismiss = ^{ dshGuideDismiss(NO); };
            panel.onBack = ^{ dshGuideDismiss(YES); };

            NSVisualEffectView *surface = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
            surface.material = NSVisualEffectMaterialPopover;
            surface.blendingMode = NSVisualEffectBlendingModeBehindWindow;
            surface.state = NSVisualEffectStateActive;
            surface.wantsLayer = YES;
            surface.layer.cornerRadius = 18;
            surface.layer.borderWidth = 0.5;
            surface.layer.borderColor = [NSColor separatorColor].CGColor;
            surface.layer.masksToBounds = YES;
            surface.maskImage = dshGuideMask();
            panel.contentView = surface;

            NSImage *arrowImage = [[NSImage imageWithSystemSymbolName:@"arrow.up" accessibilityDescription:nil]
                imageWithSymbolConfiguration:[NSImageSymbolConfiguration configurationWithPointSize:27 weight:NSFontWeightSemibold]];
            NSImageView *arrow = [[NSImageView alloc] initWithFrame:NSZeroRect];
            arrow.image = arrowImage;
            arrow.contentTintColor = [NSColor systemBlueColor];
            arrow.translatesAutoresizingMaskIntoConstraints = NO;

            NSTextField *heading = [NSTextField wrappingLabelWithString:text];
            heading.font = [NSFont systemFontOfSize:14];
            heading.textColor = [NSColor secondaryLabelColor];
            [heading setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];

            NSView *inset = [[NSView alloc] initWithFrame:NSZeroRect];
            inset.translatesAutoresizingMaskIntoConstraints = NO;
            NSStackView *headingRow = [NSStackView stackViewWithViews:@[inset, arrow, heading]];
            headingRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
            headingRow.alignment = NSLayoutAttributeCenterY;
            headingRow.spacing = 10;

            NSImage *backImage = [[NSImage imageWithSystemSymbolName:@"chevron.left" accessibilityDescription:[NSString stringWithUTF8String:backLabel]]
                imageWithSymbolConfiguration:[NSImageSymbolConfiguration configurationWithPointSize:13 weight:NSFontWeightSemibold]];
            NSButton *back = [NSButton buttonWithImage:backImage ?: [[NSImage alloc] init] target:panel action:@selector(goBack:)];
            back.bezelStyle = NSBezelStyleCircular;
            back.toolTip = [NSString stringWithUTF8String:backLabel];
            back.accessibilityLabel = [NSString stringWithUTF8String:backLabel];
            back.translatesAutoresizingMaskIntoConstraints = NO;

            DSHGuideApplicationView *item = [[DSHGuideApplicationView alloc] initWithURL:url finderLabel:dshGuideFinderLabel];
            item.dragBegan = ^{
                dshGuideDragging = YES;
                [weakPanel orderOut:nil];
            };
            item.dragEnded = ^(NSDragOperation operation) {
                dshGuideDragging = NO;
                if (operation == NSDragOperationNone) dshGuideUpdatePosition();
                else dshGuideDismiss(NO);
            };
            item.reportFailure = ^{ dshGuideShowFailure(dshGuideUnavailable); };
            panel.initialFirstResponder = item;

            NSStackView *row = [NSStackView stackViewWithViews:@[back, item]];
            row.orientation = NSUserInterfaceLayoutOrientationHorizontal;
            row.alignment = NSLayoutAttributeCenterY;
            row.spacing = 12;

            NSTextField *failure = [NSTextField wrappingLabelWithString:@""];
            failure.font = [NSFont systemFontOfSize:12];
            failure.textColor = [NSColor systemRedColor];
            failure.hidden = YES;

            NSStackView *content = [NSStackView stackViewWithViews:@[headingRow, row, failure]];
            content.orientation = NSUserInterfaceLayoutOrientationVertical;
            content.alignment = NSLayoutAttributeLeading;
            content.spacing = 10;
            content.translatesAutoresizingMaskIntoConstraints = NO;
            [surface addSubview:content];
            [NSLayoutConstraint activateConstraints:@[
                [content.leadingAnchor constraintEqualToAnchor:surface.leadingAnchor constant:16],
                [content.trailingAnchor constraintEqualToAnchor:surface.trailingAnchor constant:-16],
                [content.topAnchor constraintEqualToAnchor:surface.topAnchor constant:14],
                [content.bottomAnchor constraintLessThanOrEqualToAnchor:surface.bottomAnchor constant:-14],
                [headingRow.widthAnchor constraintEqualToAnchor:content.widthAnchor],
                [row.widthAnchor constraintEqualToAnchor:content.widthAnchor],
                [failure.widthAnchor constraintEqualToAnchor:content.widthAnchor],
                [inset.widthAnchor constraintEqualToConstant:42],
                [arrow.widthAnchor constraintEqualToConstant:28],
                [arrow.heightAnchor constraintEqualToConstant:32],
                [back.widthAnchor constraintEqualToConstant:30],
                [back.heightAnchor constraintEqualToConstant:30],
                [item.heightAnchor constraintEqualToConstant:44],
            ]];

            dshGuidePanel = panel;
            dshGuideInstruction = heading;
            dshGuideFailure = failure;
            dshGuideUpdatePosition();
            if (dshGuidePanel == panel) {
                NSTimer *timer = [NSTimer timerWithTimeInterval:interval repeats:YES block:^(NSTimer *tick) {
                    if (!dshGuidePanel || dshGuideDragging) return;
                    if (dshGuideGranted()) { dshGuideDismiss(NO); return; }
                    dshGuideUpdatePosition();
                }];
                dshGuideTimer = timer;
                [NSRunLoop.mainRunLoop addTimer:timer forMode:NSRunLoopCommonModes];
            }
        }

        NSString *pane = kind == 0 ? @"Privacy_Accessibility" : @"Privacy_ScreenCapture";
        NSURL *settingsURL = [NSURL URLWithString:[@"x-apple.systempreferences:com.apple.preference.security?" stringByAppendingString:pane]];
        if (![NSWorkspace.sharedWorkspace openURL:settingsURL]) {
            dshGuideSettingsFailed = YES;
            dshGuideShowFailure(dshGuideSettingsMessage);
            if (dshGuidePanel) dshGuideUpdatePosition();
            return 2;
        }
        return 0;
    }
}

void dsh_permission_guide_dismiss(void) {
    @autoreleasepool { dshGuideDismiss(NO); }
}

int dsh_permission_accessibility(void) { return AXIsProcessTrusted() ? 1 : 0; }
int dsh_permission_screen_recording(void) { return CGPreflightScreenCaptureAccess() ? 1 : 0; }

static char *dshGuideCopy(NSString *value) { return strdup(value ? value.UTF8String : ""); }

char *dsh_permission_bundle_name(void) {
    NSString *name = NSBundle.mainBundle.bundleURL.lastPathComponent;
    return dshGuideCopy(name.length > 0 ? name : NSBundle.mainBundle.infoDictionary[@"CFBundleName"]);
}
char *dsh_permission_bundle_path(void) { return dshGuideCopy(NSBundle.mainBundle.bundleURL.path); }
char *dsh_permission_bundle_identifier(void) { return dshGuideCopy(NSBundle.mainBundle.bundleIdentifier); }
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// darwinPlatform authorizes DSH Work itself: probes read this process and the
// guide drags the running application bundle into System Settings.
type darwinPlatform struct{}

func newPlatform() platform { return darwinPlatform{} }

func (darwinPlatform) supported() bool { return true }

func (darwinPlatform) probes() (bool, bool) {
	return C.dsh_permission_accessibility() != 0, C.dsh_permission_screen_recording() != 0
}

func (darwinPlatform) application() Application {
	return Application{
		Name:     bundleString(C.dsh_permission_bundle_name()),
		Path:     bundleString(C.dsh_permission_bundle_path()),
		BundleID: bundleString(C.dsh_permission_bundle_identifier()),
	}
}

func (p darwinPlatform) guide(appPath string, kind Kind, copy Copy, checkSelf bool) error {
	if appPath == "" {
		appPath = p.application().Path
	}
	if appPath == "" {
		return unavailableError{UnavailableApplication}
	}
	kindValue := C.int(0)
	if kind == ScreenRecording {
		kindValue = 1
	}
	checkSelfValue := C.int(0)
	if checkSelf {
		checkSelfValue = 1
	}
	interval := float64(copy.PollIntervalMS) / 1000
	if copy.PollIntervalMS < 100 {
		interval = 1
	}
	arguments := []*C.char{
		C.CString(appPath), C.CString(copy.Instruction), C.CString(copy.BackLabel),
		C.CString(copy.FinderLabel), C.CString(copy.UnavailableMessage), C.CString(copy.SettingsMessage),
	}
	for _, argument := range arguments {
		defer C.free(unsafe.Pointer(argument))
	}
	code := application.InvokeSyncWithResult(func() C.int {
		return C.dsh_permission_guide(arguments[0], arguments[1], arguments[2], arguments[3],
			arguments[4], arguments[5], kindValue, C.double(interval), checkSelfValue)
	})
	switch code {
	case 0:
		return nil
	case 1:
		return unavailableError{UnavailableApplication}
	default:
		return unavailableError{UnavailableSettings}
	}
}

func (darwinPlatform) dismiss() {
	application.InvokeSyncWithResult(func() C.int {
		C.dsh_permission_guide_dismiss()
		return 0
	})
}

func bundleString(value *C.char) string {
	if value == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(value))
	return C.GoString(value)
}
