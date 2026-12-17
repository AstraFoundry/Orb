package runloop

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework ScreenCaptureKit
#import <Cocoa/Cocoa.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>

static void startApplication(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
        [NSApp finishLaunching];
    }
}

static int foreground(int pid) {
    @autoreleasepool {
        return NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier == pid;
    }
}

// Full-screen transitions can send this notification without changing
// display hardware. Post only inside the isolated test application.
static void notifyScreenParameters(void) {
    dispatch_sync(dispatch_get_main_queue(), ^{
        [NSNotificationCenter.defaultCenter
            postNotificationName:NSApplicationDidChangeScreenParametersNotification object:NSApp];
    });
}

// Model the MyGo floating panel. It must remain hidden until the app
// requests it and regain its original level when the drawing goes away.
static NSPanel *pill;
static uintptr_t makePill(void) {
    dispatch_sync(dispatch_get_main_queue(), ^{
        pill=[[NSPanel alloc] initWithContentRect:NSMakeRect(0,0,400,58)
            styleMask:NSWindowStyleMaskBorderless|NSWindowStyleMaskNonactivatingPanel
            backing:NSBackingStoreBuffered defer:NO];
        pill.level=NSFloatingWindowLevel;
    });
    return (uintptr_t)(__bridge void *)pill;
}

static int pillMatches(int drawing) {
    __block BOOL ok=NO;
    dispatch_sync(dispatch_get_main_queue(), ^{
        if (!pill || pill.isVisible || pill.isKeyWindow) return;
        if (!drawing) {
            ok=pill.level==NSFloatingWindowLevel;
            return;
        }
        for (NSWindow *w in NSApp.windows) {
            if (w.isVisible && [NSStringFromClass(w.class) isEqual:@"OrbCanvasPanel"])
                ok=pill.level>w.level;
        }
    });
    return ok;
}

static void releasePill(void) {
    dispatch_sync(dispatch_get_main_queue(), ^{pill=nil;});
}

static int canvasNumber(void) {
    __block int number = 0;
    dispatch_sync(dispatch_get_main_queue(), ^{
        for (NSWindow *w in NSApp.windows) {
            if (w.isVisible && [NSStringFromClass(w.class) isEqual:@"OrbCanvasPanel"]) {
                number = w.ignoresMouseEvents && !w.isKeyWindow && !w.isOpaque ? (int)w.windowNumber : -1;
            }
        }
    });
    return number;
}

// Include only the fixture and the test process's canvas. No other
// application image is requested, including if the fixture disappears.
static int composite(int pid, const char *filename, int includeInk) {
    @autoreleasepool {
        if (@available(macOS 14.0, *)) {
            int overlay = canvasNumber();
            if (includeInk && overlay <= 0) return 0;
            NSString *path = [NSString stringWithUTF8String:filename];
            dispatch_semaphore_t done = dispatch_semaphore_create(0);
            __block BOOL saved = NO;
            [SCShareableContent getShareableContentExcludingDesktopWindows:YES onScreenWindowsOnly:YES
                completionHandler:^(SCShareableContent *content, NSError *err) {
                SCDisplay *display = nil;
                SCWindow *base = nil, *ink = nil;
                for (SCDisplay *d in content.displays) if (d.displayID == CGMainDisplayID()) display = d;
                for (SCWindow *w in content.windows) {
                    if (w.owningApplication.processID == pid && w.windowLayer == 0) base = w;
                    if (w.windowID == overlay && w.owningApplication.processID == getpid()) ink = w;
                }
                if (!base || !display || (includeInk && (!ink || !CGRectEqualToRect(ink.frame, display.frame))) ||
                    CGRectIntersectsRect(base.frame, CGRectInset(display.frame, display.frame.size.width/3, 0))) {
                    dispatch_semaphore_signal(done);
                    return;
                }
                SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:display includingWindows:(includeInk ? @[base,ink] : @[base])];
                SCStreamConfiguration *config = [SCStreamConfiguration new];
                config.sourceRect = display.frame;
                config.width = includeInk ? 960 : display.frame.size.width;
                config.height = round(config.width * display.frame.size.height / display.frame.size.width);
                config.showsCursor = NO;
                [SCScreenshotManager captureImageWithFilter:filter configuration:config
                    completionHandler:^(CGImageRef image, NSError *error) {
                    if (image && !error) {
                        NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithCGImage:image];
                        NSData *data = [rep representationUsingType:(includeInk ? NSBitmapImageFileTypePNG : NSBitmapImageFileTypeJPEG) properties:@{}];
                        saved = [data writeToFile:path atomically:YES];
                    }
                    dispatch_semaphore_signal(done);
                }];
            }];
            return !dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 3*NSEC_PER_SEC)) && saved;
        }
        return 0;
    }
}
*/
import "C"
import "unsafe"

func startApp()               { C.startApplication() }
func NotifyScreenParameters() { C.notifyScreenParameters() }
func MakePill() uintptr       { return uintptr(C.makePill()) }
func ReleasePill()            { C.releasePill() }
func PillMatches(drawing bool) bool {
	if drawing {
		return C.pillMatches(1) != 0
	}
	return C.pillMatches(0) != 0
}
func Foreground(pid int) bool { return C.foreground(C.int(pid)) != 0 }
func CanvasGone() bool        { return C.canvasNumber() == 0 }
func CaptureCanvas(pid int, filename string) bool {
	path := C.CString(filename)
	defer C.free(unsafe.Pointer(path))
	return C.composite(C.int(pid), path, 1) != 0
}

func CaptureFixture(pid int, filename string) bool {
	path := C.CString(filename)
	defer C.free(unsafe.Pointer(path))
	return C.composite(C.int(pid), path, 0) != 0
}
