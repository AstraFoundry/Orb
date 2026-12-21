#import <Cocoa/Cocoa.h>

// An unlabeled landmark, independent of every caption used by OCR.
@interface TowerFixture : NSView
@end
@implementation TowerFixture
- (void)drawRect:(NSRect)rect {
    [NSColor.systemBlueColor setStroke];
    NSBezierPath *p = [NSBezierPath bezierPath];
    p.lineWidth = 4;
    [p moveToPoint:NSMakePoint(6,6)];
    [p lineToPoint:NSMakePoint(38,88)];
    [p lineToPoint:NSMakePoint(50,131)];
    [p lineToPoint:NSMakePoint(62,88)];
    [p lineToPoint:NSMakePoint(94,6)];
    [p moveToPoint:NSMakePoint(50,131)];
    [p lineToPoint:NSMakePoint(50,148)];
    for(int y=22; y<90; y+=22) {
        int dx=42-(y-6)*.36;
        [p moveToPoint:NSMakePoint(50-dx,y)];
        [p lineToPoint:NSMakePoint(50+dx,y)];
        if (y<88) {
            [p lineToPoint:NSMakePoint(50-dx+8,y+22)];
            [p moveToPoint:NSMakePoint(50-dx,y)];
            [p lineToPoint:NSMakePoint(50+dx-8,y+22)];
        }
    }
    [p stroke];
    [NSColor.systemBlueColor setFill];
    NSRectFill(NSMakeRect(26,87,48,9));
    NSRectFill(NSMakeRect(10,29,80,10));
}
@end

// The window behind the minimized application records a real button press.
@interface FocusFixture : NSObject
@end
@implementation FocusFixture
- (void)clicked:(NSButton *)button {
    button.title = @"Changes opened";
    puts("clicked");
    fflush(stdout);
}
@end

int main(int argc, const char **argv) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];

        NSWindow *w = [[NSWindow alloc] initWithContentRect:NSMakeRect(160,220,480,240)
            styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskMiniaturizable backing:NSBackingStoreBuffered defer:NO];
        BOOL minimize = argc > 1 && !strcmp(argv[1], "minimize");
        w.title = minimize ? @"Minimized" : @"Review fixture";
        [w center];
        BOOL delayed = argc == 3 && !strcmp(argv[1], "delayed");
        if (argc > 1 && !minimize && !delayed) {
            // Keep the center third empty, so window-local ink cannot pass.
            NSRect display = NSScreen.screens.firstObject.frame;
            BOOL left = !strcmp(argv[1], "left");
            [w setFrame:NSMakeRect(NSWidth(display) * (left ? .06 : .70),
                NSHeight(display) * .40, NSWidth(display) * .24, 180) display:NO];
            w.title = left ? @"Left fixture" : @"Right fixture";
        }
        __attribute__((objc_precise_lifetime)) FocusFixture *handler = [FocusFixture new];
        NSButton *button = [NSButton buttonWithTitle:@"Show changes" target:handler action:@selector(clicked:)];
        button.frame = NSMakeRect(130,95,220,50);
        // A web-style hierarchy with many structural nodes before the
        // toolbar. Only one button is actionable.
        NSView *toolbar = [[NSView alloc] initWithFrame:w.contentView.bounds];
        toolbar.accessibilityElement = YES;
        toolbar.accessibilityRole = NSAccessibilityGroupRole;
        for (int i = 0; i < 10; i++) {
            NSView *group = [[NSView alloc] initWithFrame:NSMakeRect(i*12,0,12,20)];
            group.accessibilityElement = YES;
            group.accessibilityRole = NSAccessibilityGroupRole;
            for (int j = 0; j < 48; j++) {
                NSView *child = [[NSView alloc] initWithFrame:group.bounds];
                child.accessibilityElement = YES;
                child.accessibilityRole = NSAccessibilityGroupRole;
                [group addSubview:child];
            }
            [w.contentView addSubview:group];
        }
        if (argc > 1 && !strcmp(argv[1], "labels")) {
            [toolbar addSubview:[[TowerFixture alloc] initWithFrame:NSMakeRect(NSWidth(toolbar.bounds)-140, 2, 100, 152)]];
            BOOL exact = argc > 2 && !strcmp(argv[2], "exact");
            w.title = exact ? @"Exact fixture" : @"Label fixture";
            NSArray *samples = @[@"Lightroom", @"香港 15O", exact ? @"香港 15欧" : @"香港 16欧"];
            for (int i=0;i<3;i++) {
                NSTextField *label = [NSTextField labelWithString:samples[i]];
                label.font = [NSFont systemFontOfSize:30 weight:NSFontWeightMedium];
                label.frame = NSMakeRect(22, 100-i*48, 240, 46);
                [toolbar addSubview:label];
            }
        } else {
            [toolbar addSubview:button];
        }
        [w.contentView addSubview:toolbar];
        if (delayed) {
            // Keep the app foreground without a focused window until the
            // observer has made a real AX read. No sleep-based race.
            NSString *signal = [NSString stringWithUTF8String:argv[2]];
            [NSTimer scheduledTimerWithTimeInterval:.02 repeats:YES block:^(NSTimer *timer) {
                if (![NSFileManager.defaultManager fileExistsAtPath:signal]) return;
                [timer invalidate];
                if (NSApp.active) [w makeKeyAndOrderFront:nil];
            }];
        } else {
            [w makeKeyAndOrderFront:nil];
        }
        if (!delayed) [NSApp activateIgnoringOtherApps:YES];
        if (delayed) {
            dispatch_async(dispatch_get_main_queue(), ^{
                printf("%d\n", NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier);
                puts(NSBundle.mainBundle.bundlePath.fileSystemRepresentation);
                fflush(stdout);
            });
        } else if (minimize) {
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 400*NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
                [w miniaturize:nil];
                puts("ready"); fflush(stdout);
            });
        } else {
            puts("ready"); fflush(stdout);
        }
        [NSApp run];
    }
}
