package runloop

/*
#import <Cocoa/Cocoa.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <dlfcn.h>

typedef struct {
    pid_t front;
    uint64_t current, left, right;
    int full;
} SpaceState;

// AppKit reports that the active Space changed, but cannot identify the
// neighboring Space. Use a read-only WindowServer query for this test only.
// Unavailable or unrecognized data disables all keyboard input.
static SpaceState spaces(void) {
    @autoreleasepool {
        SpaceState s = {0};
        int (*connection)(void) = dlsym(RTLD_DEFAULT, "CGSMainConnectionID");
        CFArrayRef (*copy)(int) = dlsym(RTLD_DEFAULT, "CGSCopyManagedDisplaySpaces");
        if (!connection || !copy) return s;
        NSArray *monitors = CFBridgingRelease(copy(connection()));
        if (monitors.count != 1) return s;
        NSDictionary *monitor = monitors.firstObject;
        NSNumber *current = monitor[@"Current Space"][@"ManagedSpaceID"];
        NSArray *ids = [monitor[@"Spaces"] valueForKey:@"ManagedSpaceID"];
        NSUInteger i = [ids indexOfObject:current];
        if (i == NSNotFound) return s;
        s.front = NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier;
        s.current = current.unsignedLongLongValue;
        s.full = [monitor[@"Current Space"][@"type"] intValue] == 4;
        if (i) s.left = [ids[i-1] unsignedLongLongValue];
        if (i+1 < ids.count) s.right = [ids[i+1] unsignedLongLongValue];
        return s;
    }
}

static int idle(void) {
    CGEventFlags flags = CGEventSourceFlagsState(kCGEventSourceStateHIDSystemState);
    if (flags & (kCGEventFlagMaskControl | kCGEventFlagMaskShift | kCGEventFlagMaskAlternate | kCGEventFlagMaskCommand)) return 0;
    return CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateHIDSystemState, kCGAnyInputEventType) > 1 &&
        !CGEventSourceButtonState(kCGEventSourceStateHIDSystemState, kCGMouseButtonLeft);
}

// Only issue a system shortcut if the keyboard target and both adjacent
// Spaces still match the two fixtures. No modifier key is left held.
static int arrow(pid_t pid, uint64_t from, uint64_t to) {
    SpaceState s = spaces();
    if (!to || !from || s.current != from || s.front != pid || !s.full ||
        (to != s.left && to != s.right) || !CGPreflightPostEventAccess() || !idle()) return 0;
    CGKeyCode key = to == s.left ? 123 : 124;
    CGEventRef ctrlDown = CGEventCreateKeyboardEvent(NULL, 59, true);
    CGEventRef ctrlUp = CGEventCreateKeyboardEvent(NULL, 59, false);
    CGEventRef down = CGEventCreateKeyboardEvent(NULL, key, true);
    CGEventRef up = CGEventCreateKeyboardEvent(NULL, key, false);
    BOOL emit = ctrlDown && ctrlUp && down && up;
    if (emit) {
        CGEventFlags modifiers = kCGEventFlagMaskControl | kCGEventFlagMaskNumericPad | kCGEventFlagMaskSecondaryFn;
        CGEventSetFlags(ctrlDown, kCGEventFlagMaskControl);
        CGEventSetFlags(ctrlUp, 0);
        CGEventSetFlags(down, modifiers);
        CGEventSetFlags(up, kCGEventFlagMaskControl);
        CGEventPost(kCGHIDEventTap, ctrlDown);
        CGEventPost(kCGHIDEventTap, down);
        CGEventPost(kCGHIDEventTap, up);
        CGEventPost(kCGHIDEventTap, ctrlUp);
    }
    if (ctrlDown) CFRelease(ctrlDown);
    if (ctrlUp) CFRelease(ctrlUp);
    if (down) CFRelease(down);
    if (up) CFRelease(up);
    return emit ? (to == s.left ? -1 : 1) : 0;
}

static int activeCanvas(void) {
    __block int number = 0;
    dispatch_sync(dispatch_get_main_queue(), ^{
        for (NSWindow *w in NSApp.windows) {
            if ([NSStringFromClass(w.class) isEqual:@"OrbCanvasPanel"] && w.isOnActiveSpace &&
                w.isVisible && !w.isKeyWindow && !w.isOpaque && w.ignoresMouseEvents) number = (int)w.windowNumber;
        }
    });
    return number;
}

// Same window allow-list as composite(), but full-screen fixtures necessarily
// cover the center third. Never collect the entire unfiltered display.
static CFDataRef captureSpace(int pid, int overlay) {
    @autoreleasepool {
        if (@available(macOS 14.0, *)) {
            dispatch_semaphore_t done = dispatch_semaphore_create(0);
            __block NSData *data = nil;
            [SCShareableContent getShareableContentExcludingDesktopWindows:YES onScreenWindowsOnly:YES
                completionHandler:^(SCShareableContent *content, NSError *err) {
                SCDisplay *display = nil;
                SCWindow *base = nil, *ink = nil;
                for (SCDisplay *d in content.displays) if (d.displayID == CGMainDisplayID()) display = d;
                for (SCWindow *w in content.windows) {
                    if (w.owningApplication.processID == pid && w.windowLayer == 0) base = w;
                    if (w.windowID == overlay && w.owningApplication.processID == getpid()) ink = w;
                }
                if (!base || !display || (overlay && (!ink || !CGRectEqualToRect(ink.frame, display.frame)))) {
                    dispatch_semaphore_signal(done);
                    return;
                }
                SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:display includingWindows:(overlay ? @[base,ink] : @[base])];
                SCStreamConfiguration *config = [SCStreamConfiguration new];
                config.sourceRect = display.frame;
                config.width = 960;
                config.height = round(config.width * display.frame.size.height / display.frame.size.width);
                config.showsCursor = NO;
                [SCScreenshotManager captureImageWithFilter:filter configuration:config
                    completionHandler:^(CGImageRef image, NSError *error) {
                    if (image && !error) {
                        NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithCGImage:image];
                        data = [rep representationUsingType:NSBitmapImageFileTypeJPEG properties:@{NSImageCompressionFactor:@.94}];
                    }
                    dispatch_semaphore_signal(done);
                }];
            }];
            if (!dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 3*NSEC_PER_SEC))) return CFBridgingRetain(data);
        }
        return NULL;
    }
}
*/
import "C"
import "unsafe"

type Space struct {
	PID  int
	ID   uint64
	Full bool
}

func CurrentSpace() Space {
	s := C.spaces()
	return Space{int(s.front), uint64(s.current), s.full != 0}
}

func SpaceIdle() bool { return C.idle() != 0 }

func SwitchSpace(from, to Space) int {
	return int(C.arrow(C.pid_t(from.PID), C.uint64_t(from.ID), C.uint64_t(to.ID)))
}

func CaptureSpaceFixture(pid int, ink bool) []byte {
	var overlay C.int
	if ink {
		overlay = C.activeCanvas()
		if overlay <= 0 {
			return nil
		}
	}
	data := C.captureSpace(C.int(pid), overlay)
	if data == 0 {
		return nil
	}
	defer C.CFRelease(C.CFTypeRef(data))
	return C.GoBytes(unsafe.Pointer(C.CFDataGetBytePtr(data)), C.int(C.CFDataGetLength(data)))
}
