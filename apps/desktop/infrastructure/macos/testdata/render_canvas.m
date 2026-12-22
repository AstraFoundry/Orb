// Run the production view on the main thread with no app, windows, screen
// lookup or input. Use the same bitmap context as guide.m's icon renderer.
#import "../computer_darwin.m"

int orb_dispatch_cancelled(uintptr_t call) { abort(); }

int main(void) {
    @autoreleasepool {
        NSData *data=NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile;
        NSDictionary *scene=[NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        if (!scene || NSApp) return 1;
        NSRect frame=NSMakeRect(0,0,600,400);
        OrbCanvasView *view=[[OrbCanvasView alloc] initWithFrame:frame];
        view.strokes=canvasStrokes(scene);
        NSBitmapImageRep *bitmap=[[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
            pixelsWide:NSWidth(frame) pixelsHigh:NSHeight(frame) bitsPerSample:8 samplesPerPixel:4
            hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
        [NSGraphicsContext saveGraphicsState];
        NSGraphicsContext.currentContext=[NSGraphicsContext graphicsContextWithBitmapImageRep:bitmap];
        CGContextRef ctx=NSGraphicsContext.currentContext.CGContext;
        if (view.isFlipped) {
            CGContextTranslateCTM(ctx,0,NSHeight(frame));
            CGContextScaleCTM(ctx,1,-1);
        }
        [view drawRect:frame];
        [NSGraphicsContext restoreGraphicsState];
        if (NSApp || view.window || view.draws!=1) return 2;
        NSData *png=[bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        if (!png.length) return 3;
        [NSFileHandle.fileHandleWithStandardOutput writeData:png];
        return 0;
    }
}
