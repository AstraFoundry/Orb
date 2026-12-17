//go:build darwin && cgo

package computer

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework Vision -framework CoreGraphics
#import <Foundation/Foundation.h>
#import <Vision/Vision.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

// Recognize exact tokens on-device. Vision's normalized boxes use the
// bottom left origin. Return top left pixel rectangles to the host.
static char *orb_cell_words(const void *source, size_t size, int width, int height) {
    @autoreleasepool {
        if (@available(macOS 10.15, *)) {
            NSData *image = [NSData dataWithBytes:source length:size];
            VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithData:image options:@{}];
            VNRecognizeTextRequest *request = [[VNRecognizeTextRequest alloc] init];
            // Mirror AUV's native Ocr.swift language order on modern Vision.
            // Only literal tokens can identify a cell, so skip autocorrection.
            if (@available(macOS 13.0, *)) {
                request.recognitionLanguages = @[@"zh-Hans", @"zh-Hant", @"en-US"];
                request.automaticallyDetectsLanguage = YES;
            }
            request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
            request.usesLanguageCorrection = NO;
            if (![handler performRequests:@[request] error:NULL]) return NULL;
            NSMutableArray *words = [NSMutableArray array];
            for (VNRecognizedTextObservation *line in request.results) {
                VNRecognizedText *candidate = [line topCandidates:1].firstObject;
                if (!candidate) continue;
                NSString *text = candidate.string;
                NSScanner *scanner = [NSScanner scannerWithString:text];
                NSCharacterSet *space = NSCharacterSet.whitespaceAndNewlineCharacterSet;
                scanner.charactersToBeSkipped = nil;
                while (!scanner.isAtEnd) {
                    [scanner scanCharactersFromSet:space intoString:NULL];
                    NSUInteger start = scanner.scanLocation;
                    NSString *word;
                    if (![scanner scanUpToCharactersFromSet:space intoString:&word]) break;
                    VNRectangleObservation *box = [candidate boundingBoxForRange:NSMakeRange(start, word.length) error:NULL];
                    // Display reads can span several apps. Window and input
                    // proofs independently enforce their original 512 word cap.
                    if (!box || words.count >= 4096) return NULL;
                    CGRect r = box.boundingBox;
                    [words addObject:@{@"text":word,@"confidence":@(candidate.confidence),
                        @"left":@(lround(r.origin.x*width)),@"top":@(lround((1-CGRectGetMaxY(r))*height)),
                        @"width":@(lround(r.size.width*width)),@"height":@(lround(r.size.height*height))}];
                }
            }
            NSData *json = [NSJSONSerialization dataWithJSONObject:words options:0 error:NULL];
            if (json.length) return strndup(json.bytes,json.length);
        }
        return NULL;
    }
}
*/
import "C"
import (
	"context"
	"encoding/json"
	"image"
	"unsafe"
)

func readCellWords(ctx context.Context, data []byte, size image.Point) []cellWord {
	if ctx.Err() != nil || len(data) == 0 {
		return nil
	}
	raw := C.orb_cell_words(unsafe.Pointer(&data[0]), C.size_t(len(data)), C.int(size.X), C.int(size.Y))
	if raw == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(raw))
	var words []cellWord
	if json.Unmarshal([]byte(C.GoString(raw)), &words) != nil {
		return nil
	}
	return words
}
