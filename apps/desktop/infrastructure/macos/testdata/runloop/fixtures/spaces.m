#import <Cocoa/Cocoa.h>

// Each disposable application owns one full-screen Space. Use dim colors
// to distinguish the two sources without displaying any personal content.
int main(int argc, const char **argv) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
        NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(120, 240, 560, 340)
            styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskResizable | NSWindowStyleMaskClosable
            backing:NSBackingStoreBuffered defer:NO];
        window.collectionBehavior = NSWindowCollectionBehaviorFullScreenPrimary;
        BOOL blue = argc == 2 && !strcmp(argv[1], "blue");
        window.backgroundColor = [NSColor colorWithSRGBRed:0.07 green:blue ? .13 : .42 blue:blue ? .42 : .13 alpha:1];
        window.title = blue ? @"Space blue" : @"Space green";
        [NSNotificationCenter.defaultCenter addObserverForName:NSWindowDidEnterFullScreenNotification
            object:window queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *note) {
                puts("ready");
                fflush(stdout);
            }];
        [window makeKeyAndOrderFront:nil];
        [NSApp activateIgnoringOtherApps:YES];
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, NSEC_PER_SEC), dispatch_get_main_queue(), ^{
            if (NSApp.active && window.isKeyWindow) [window toggleFullScreen:nil];
        });
        [NSApp run];
    }
}
