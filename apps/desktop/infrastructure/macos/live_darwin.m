//go:build darwin

#import <Cocoa/Cocoa.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>

// Called by a Go worker. The completion blocks retain only native objects.
// A late callback cannot touch a Go pointer or publish into another session.
void *orb_clean_jpeg(unsigned int expected, int *length) {
    @autoreleasepool {
        if (!expected || NSThread.isMainThread) return NULL;
        if (@available(macOS 14.0, *)) {
            dispatch_semaphore_t done=dispatch_semaphore_create(0);
            __block NSData *data=nil;
            [SCShareableContent getShareableContentExcludingDesktopWindows:YES
                onScreenWindowsOnly:YES completionHandler:^(SCShareableContent *content, NSError *error) {
                SCWindow *window=nil;
                for (SCWindow *item in content.windows) {
                    if (item.windowID==expected) { window=item; break; }
                }
                CGRect frame=window.frame;
                if (error || !window || window.owningApplication.processID==NSProcessInfo.processInfo.processIdentifier ||
                    CGRectIsEmpty(frame)) {
                    dispatch_semaphore_signal(done);
                    return;
                }
                SCContentFilter *filter=[[SCContentFilter alloc] initWithDesktopIndependentWindow:window];
                SCStreamConfiguration *config=[SCStreamConfiguration new];
                CGFloat scale=MIN(1280.0/MAX(frame.size.width,frame.size.height),filter.pointPixelScale);
                config.width=MAX(1,round(frame.size.width*scale));
                config.height=MAX(1,round(frame.size.height*scale));
                config.showsCursor=NO;
                config.ignoreShadowsSingleWindow=YES;
                [SCScreenshotManager captureImageWithFilter:filter configuration:config
                    completionHandler:^(CGImageRef image, NSError *captureError) {
                    if (image && !captureError) {
                        NSBitmapImageRep *pixels=[[NSBitmapImageRep alloc] initWithCGImage:image];
                        data=[pixels representationUsingType:NSBitmapImageFileTypeJPEG
                            properties:@{NSImageCompressionFactor:@0.85}];
                    }
                    dispatch_semaphore_signal(done);
                }];
            }];
            if (dispatch_semaphore_wait(done,dispatch_time(DISPATCH_TIME_NOW, 650*NSEC_PER_MSEC))
                || !data.length || data.length>2*1024*1024) return NULL;
            void *copy=malloc(data.length);
            if (copy) {
                *length=(int)data.length;
                memcpy(copy,data.bytes,data.length);
            }
            return copy;
        }
        return NULL;
    }
}
