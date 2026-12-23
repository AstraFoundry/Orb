// Run the production view on the main thread with no app, windows, screen
// lookup or input. Use the same bitmap context as guide.m's icon renderer.
#import "../computer_darwin.m"

int orb_dispatch_cancelled(uintptr_t call) { abort(); }

static NSBitmapImageRep *render(NSArray *strokes) {
    NSRect frame=NSMakeRect(0,0,600,400);
    OrbCanvasView *view=[[OrbCanvasView alloc] initWithFrame:frame];
    view.strokes=strokes;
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
    if (NSApp || view.window || view.draws!=1) return nil;
    return bitmap;
}

// Hold all other layers fixed. Re-rendering without one submitted contour
// catches both occlusion by later strokes and a match to the undercoat.
// Compare the full premultiplied bitmap, including alpha. No expected
// glyphs, colors, coordinates, self-reported outcomes or case identifiers.
static NSDictionary *difference(NSBitmapImageRep *a, NSBitmapImageRep *b) {
    NSUInteger pixels=0, peak=0;
    for (NSInteger y=0;y<a.pixelsHigh;y++) {
        unsigned char *p=a.bitmapData+y*a.bytesPerRow, *q=b.bitmapData+y*b.bytesPerRow;
        for (NSInteger x=0;x<a.pixelsWide;x++,p+=4,q+=4) {
            int delta=0;
            for (int c=0;c<4;c++) delta=MAX(delta,abs(p[c]-q[c]));
            if (delta) pixels++;
            peak=MAX(peak,delta);
        }
    }
    return @{@"pixels":@(pixels),@"peak":@(peak)};
}

static NSArray *contributions(NSArray *strokes, NSBitmapImageRep *full) {
    NSMutableArray *report=[NSMutableArray array];
    for (NSUInteger layer=0;layer<strokes.count;layer++) {
        NSDictionary *stroke=strokes[layer];
        NSArray *points=stroke[@"Points"];
        for (NSUInteger start=0;start<points.count;) @autoreleasepool {
            NSUInteger end=start+1;
            while (end<points.count && ![points[end][@"Move"] boolValue]) end++;
            NSMutableArray *rest=[strokes mutableCopy];
            if (end-start==points.count) {
                [rest removeObjectAtIndex:layer];
            } else {
                NSMutableArray *kept=[points mutableCopy];
                [kept removeObjectsInRange:NSMakeRange(start,end-start)];
                NSMutableDictionary *replacement=[stroke mutableCopy];
                replacement[@"Points"]=kept;
                rest[layer]=replacement;
            }
            NSBitmapImageRep *minus=render(rest);
            if (!minus) return nil;
            NSMutableDictionary *item=[difference(full,minus) mutableCopy];
            item[@"layer"]=@(layer);
            item[@"point"]=@(start);
            item[@"kind"]=points[start][@"Glyph"] ? @"glyph" : stroke[@"Tool"];
            [report addObject:item];
            start=end;
        }
    }
    return report;
}

int main(int argc, const char **argv) {
    @autoreleasepool {
        NSData *data=NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile;
        NSDictionary *scene=[NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        if (!scene || NSApp) return 1;
        NSArray *strokes=canvasStrokes(scene);
        NSBitmapImageRep *bitmap=render(strokes);
        if (!bitmap) return 2;
        if (argc>1 && !strcmp(argv[1],"--components")) {
            NSArray *report=contributions(strokes,bitmap);
            if (!report) return 2;
            if (argc>2) {
                NSData *png=[bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
                if (!png.length || ![png writeToFile:[NSString stringWithUTF8String:argv[2]]
                                              options:NSDataWritingWithoutOverwriting error:nil]) return 3;
            }
            NSData *json=[NSJSONSerialization dataWithJSONObject:report options:0 error:nil];
            if (!json.length) return 4;
            [NSFileHandle.fileHandleWithStandardOutput writeData:json];
            return 0;
        }
        NSData *png=[bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        if (!png.length) return 3;
        [NSFileHandle.fileHandleWithStandardOutput writeData:png];
        return 0;
    }
}
