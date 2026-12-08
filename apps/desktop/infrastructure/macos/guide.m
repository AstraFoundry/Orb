//go:build darwin

#import <Cocoa/Cocoa.h>
#import <CoreGraphics/CoreGraphics.h>
#import <AVFoundation/AVFoundation.h>
#import <ApplicationServices/ApplicationServices.h>
#include <libproc.h>
#include <sys/sysctl.h>
#include <unistd.h>
#include "guide.h"

static NSString *const settings_bundle = @"com.apple.systempreferences";

// orb_find_settings_window reads System Settings' largest on-screen document
// window from the window server, which needs no Accessibility trust: the
// guide runs exactly while a privacy consent is missing. Bounds are global
// points with a top-left origin on the primary display.
void orb_find_settings_window(orb_settings_window *out) {
    memset(out, 0, sizeof(*out));
    @autoreleasepool {
        NSMutableSet<NSNumber *> *pids = [NSMutableSet set];
        for (NSRunningApplication *app in [NSRunningApplication runningApplicationsWithBundleIdentifier:settings_bundle]) {
            [pids addObject:@(app.processIdentifier)];
        }
        if (pids.count == 0) return;
        out->running = 1;
        NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
        out->frontmost = [front.bundleIdentifier isEqualToString:settings_bundle] ? 1 : 0;
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
        if (!list) return;
        double best = 0;
        for (NSDictionary *info in (__bridge NSArray *)list) {
            if (![pids containsObject:info[(__bridge NSString *)kCGWindowOwnerPID]]) continue;
            if ([info[(__bridge NSString *)kCGWindowLayer] intValue] != 0) continue;
            NSNumber *alpha = info[(__bridge NSString *)kCGWindowAlpha];
            if (alpha && alpha.doubleValue <= 0) continue;
            CGRect bounds;
            if (!CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)info[(__bridge NSString *)kCGWindowBounds], &bounds)) continue;
            // Sheets and transient panels are smaller than the settings window.
            if (bounds.size.width < 320 || bounds.size.height < 240) continue;
            double area = bounds.size.width * bounds.size.height;
            if (area <= best) continue;
            best = area;
            out->visible = 1;
            out->x = bounds.origin.x;
            out->y = bounds.origin.y;
            out->width = bounds.size.width;
            out->height = bounds.size.height;
        }
        CFRelease(list);
    }
}

// orb_app_bundle writes the path of the running .app; it returns 0 when the
// process is not inside an application bundle (go run, test binaries).
int orb_app_bundle(char *out, size_t size) {
    out[0] = 0;
    @autoreleasepool {
        NSString *path = [NSBundle mainBundle].bundlePath;
        if (![path.pathExtension.lowercaseString isEqualToString:@"app"]) return 0;
        return strlcpy(out, path.fileSystemRepresentation, size) < size ? 1 : 0;
    }
}

int orb_microphone_granted(void) {
    return [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio] == AVAuthorizationStatusAuthorized ? 1 : 0;
}

int orb_screen_recording_granted(void) {
    return CGPreflightScreenCaptureAccess() ? 1 : 0;
}

int orb_accessibility_granted(void) {
    return AXIsProcessTrusted() ? 1 : 0;
}

// orb_microphone_status is AVAuthorizationStatus: 0 not determined,
// 1 restricted, 2 denied, 3 authorized.
int orb_microphone_status(void) {
    return (int)[AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
}

static pid_t parent_of(pid_t pid) {
    struct kinfo_proc kp;
    size_t len = sizeof(kp);
    int mib[4] = {CTL_KERN, KERN_PROC, KERN_PROC_PID, pid};
    if (sysctl(mib, 4, &kp, &len, NULL, 0) != 0 || len == 0) return 0;
    return kp.kp_eproc.e_ppid;
}

// orb_responsible_app writes the .app that privacy lists name for this
// process: its own bundle, or, run outside one (go run from a terminal),
// the first ancestor inside an .app, which is the app that macOS asks
// consent for. The outermost .app of a path is the one the lists show.
int orb_responsible_app(char *out, size_t size) {
    out[0] = 0;
    pid_t pid = getpid();
    for (int i = 0; i < 24 && pid > 1; i++) {
        char path[PROC_PIDPATHINFO_MAXSIZE];
        if (proc_pidpath(pid, path, sizeof(path)) > 0) {
            char *app = strstr(path, ".app/");
            if (app) {
                size_t n = (size_t)(app + 4 - path);
                if (n >= size) return 0;
                memcpy(out, path, n);
                out[n] = 0;
                return 1;
            }
        }
        pid = parent_of(pid);
    }
    return 0;
}

// orb_app_icon_png renders the Finder icon of path at px pixels as PNG; the
// caller frees *out.
int orb_app_icon_png(const char *path, int px, void **out, size_t *len) {
    *out = NULL;
    *len = 0;
    @autoreleasepool {
        NSImage *icon = [[NSWorkspace sharedWorkspace] iconForFile:[NSString stringWithUTF8String:path]];
        if (!icon) return 0;
        NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL pixelsWide:px pixelsHigh:px
            bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
        if (!rep) return 0;
        [NSGraphicsContext saveGraphicsState];
        NSGraphicsContext.currentContext = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
        [icon drawInRect:NSMakeRect(0, 0, px, px) fromRect:NSZeroRect operation:NSCompositingOperationCopy fraction:1];
        [NSGraphicsContext restoreGraphicsState];
        NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        if (png.length == 0) return 0;
        *out = malloc(png.length);
        if (!*out) return 0;
        memcpy(*out, png.bytes, png.length);
        *len = png.length;
        return 1;
    }
}
