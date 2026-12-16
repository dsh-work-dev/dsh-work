// An independent, nonactivating AppKit target. Record delivered input and
// real scroll position, without reading the user's windows or system events.
#import <AppKit/AppKit.h>
#include <unistd.h>

@interface WitnessPanel : NSPanel
@end
@implementation WitnessPanel
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

@interface WitnessButton : NSButton
@end
@implementation WitnessButton
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
@end

@interface Rows : NSView
@property(nonatomic, copy) NSString *path;
@property(nonatomic) int clicks, scrolls;
@property(nonatomic) BOOL activated;
@end
@implementation Rows
- (BOOL)isFlipped { return YES; }
- (void)record {
    NSDictionary *state = @{@"pid":@(getpid()), @"window":@(self.window.windowNumber),
        @"clicks":@(self.clicks), @"scrolls":@(self.scrolls), @"activated":@(self.activated),
        @"offset":@(self.visibleRect.origin.y)};
    [[NSJSONSerialization dataWithJSONObject:state options:0 error:nil] writeToFile:self.path atomically:YES];
}
- (void)clicked:(NSButton *)sender {
    self.clicks++;
    sender.title = @"Received";
    [self record];
}
- (void)scrollWheel:(NSEvent *)event {
    self.scrolls++;
    [self scrollPoint:NSMakePoint(0, self.visibleRect.origin.y + (event.scrollingDeltaY < 0 ? 24 : -24))];
    [self record];
}
- (void)active:(NSNotification *)note {
    self.activated = YES;
    [self record];
}
@end

int main(int argc, const char **argv) {
    if (argc != 2) return 2;
    @autoreleasepool {
        NSApplication *app = NSApplication.sharedApplication;
        [app finishLaunching];
        WitnessPanel *panel = [[WitnessPanel alloc] initWithContentRect:NSMakeRect(140, 180, 320, 200)
            styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
            backing:NSBackingStoreBuffered defer:NO];
        panel.title = @"Owned Cua acceptance fixture";
        panel.hidesOnDeactivate = NO;
        panel.hasShadow = NO;
        panel.animationBehavior = NSWindowAnimationBehaviorNone;
        NSScrollView *scroll = [[NSScrollView alloc] initWithFrame:panel.contentView.bounds];
        Rows *rows = [[Rows alloc] initWithFrame:NSMakeRect(0, 0, 320, 900)];
        rows.path = @(argv[1]);
        rows.activated = app.active;
        [NSNotificationCenter.defaultCenter addObserver:rows selector:@selector(active:)
            name:NSApplicationDidBecomeActiveNotification object:app];
        NSButton *button = [WitnessButton buttonWithTitle:@"Accept" target:rows action:@selector(clicked:)];
        button.frame = NSMakeRect(60, 70, 200, 60);
        [rows addSubview:button];
        for (int row = 0; row < 30; row++) {
            NSTextField *label = [NSTextField labelWithString:[NSString stringWithFormat:@"Row %d", row]];
            label.frame = NSMakeRect(10, 140 + 24 * row, 280, 22);
            [rows addSubview:label];
        }
        scroll.documentView = rows;
        panel.contentView = scroll;
        [panel orderBack:nil];
        [rows record];
        [NSTimer scheduledTimerWithTimeInterval:0.1 repeats:YES block:^(NSTimer *timer){
            if ([NSFileManager.defaultManager fileExistsAtPath:[rows.path stringByAppendingString:@".stop"]])
                [app terminate:nil];
        }];
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 120*NSEC_PER_SEC),dispatch_get_main_queue(),^{[app terminate:nil];});
        [app run];
    }
    return 0;
}
