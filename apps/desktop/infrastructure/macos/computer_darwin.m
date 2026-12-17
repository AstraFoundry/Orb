//go:build darwin

#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#include <stdatomic.h>
#include <math.h>
#include <unistd.h>
#include <string.h>

// Track physical input without suppressing, recording or replaying events.
// AppKit delivers both monitors on the main thread.
static id localKeys, globalInput;
static double previousEscape;
static atomic_bool stopRequested, toggleVoice;
int orb_voice_shortcut(void){return atomic_exchange(&toggleVoice,false);}
static atomic_ullong generation, overlayRevision;
static id screenChange;
unsigned long long orb_overlay_revision(void) { return atomic_load(&overlayRevision); }
void orb_invalidate_ink(void);

static void checkInput(NSEvent *event) {
    if (event.type == NSEventTypeKeyDown && event.keyCode == 53 && !event.isARepeat) {
        if (previousEscape > 0 && event.timestamp - previousEscape <= 1.0)
            atomic_store(&stopRequested, true);
        previousEscape = event.timestamp;
    }
}
void orb_watch_input(int enabled) {
    if (localKeys) [NSEvent removeMonitor:localKeys];
    if (globalInput) [NSEvent removeMonitor:globalInput];
    localKeys = globalInput = nil;
    previousEscape = 0;
    atomic_store(&toggleVoice,false);
    atomic_store(&stopRequested, false);
    if (screenChange) [NSNotificationCenter.defaultCenter removeObserver:screenChange];
    screenChange=nil;
    if (!enabled) return;
    screenChange=[NSNotificationCenter.defaultCenter addObserverForName:NSApplicationDidChangeScreenParametersNotification
        object:nil queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *n){orb_invalidate_ink();}];
    localKeys = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown handler:^NSEvent *(NSEvent *e) {
        if (!e.isARepeat && e.keyCode==2 && (e.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask)==NSEventModifierFlagCommand && e.window.level>=NSFloatingWindowLevel){
            atomic_store(&toggleVoice,true);return nil;
        }
        checkInput(e);
        return e;
    }];
    NSEventMask mask = NSEventMaskKeyDown | NSEventMaskMouseMoved | NSEventMaskLeftMouseDown |
        NSEventMaskRightMouseDown | NSEventMaskLeftMouseDragged | NSEventMaskScrollWheel;
    globalInput = [NSEvent addGlobalMonitorForEventsMatchingMask:mask handler:^(NSEvent *e) {
        checkInput(e);
        CGEventRef cg = e.CGEvent;
        if (cg && CGEventGetIntegerValueField(cg, kCGEventSourceUnixProcessID) == 0)
            atomic_fetch_add(&generation, 1);
    }];
}
int orb_escape_stop(void) { return atomic_load(&stopRequested); }
unsigned long long orb_input_generation(void) { return atomic_load(&generation); }

static id attribute(AXUIElementRef node, CFStringRef key) {
    CFTypeRef value = NULL;
    if (AXUIElementCopyAttributeValue(node, key, &value) != kAXErrorSuccess) return nil;
    return CFBridgingRelease(value);
}
static NSString *text(id value) {
    return [value isKindOfClass:NSString.class] ? value : @"";
}
// A long document can move without changing any exposed text. Use
// the host's vertical scrollbar, never infer motion from a wheel receipt.
static NSString *verticalPosition(AXUIElementRef area) {
    id child = attribute(area, kAXVerticalScrollBarAttribute);
    if (!child || CFGetTypeID((__bridge CFTypeRef)child) != AXUIElementGetTypeID()) return @"";
    AXUIElementRef bar = (__bridge AXUIElementRef)child;
    id value = attribute(bar,kAXValueAttribute);
    id lo = attribute(bar,kAXMinValueAttribute), hi = attribute(bar,kAXMaxValueAttribute);
    if (![value isKindOfClass:NSNumber.class] || ![lo isKindOfClass:NSNumber.class] ||
        ![hi isKindOfClass:NSNumber.class]) return @"";
    double a = [lo doubleValue], b = [hi doubleValue], y = [value doubleValue];
    if (!isfinite(a) || !isfinite(b) || !isfinite(y) || !(a < b && a <= y && y <= b)) return @"";
    if (y == a) return @"0%";
    if (y == b) return @"100%";
    return [NSString stringWithFormat:@"%.1f%%",fmax(0.1,fmin(99.9,100*(y-a)/(b-a)))];
}
// Keep formatting observations local to a single, verified selection.
// AX attributed strings can contain links or arbitrary metadata. Expose
// only the PostScript face name and underline state of one uniform run.
static NSString *selectionStyle(AXUIElementRef node, NSString *selected) {
    id range = attribute(node, kAXSelectedTextRangeAttribute);
    CFRange span;
    if (!range || CFGetTypeID((__bridge CFTypeRef)range) != AXValueGetTypeID() ||
        !AXValueGetValue((__bridge AXValueRef)range,kAXValueCFRangeType,&span) ||
        span.location < 0 || span.length < 1 || span.length != (CFIndex)selected.length) return @"";
    CFTypeRef result = NULL;
    if (AXUIElementCopyParameterizedAttributeValue(node,kAXAttributedStringForRangeParameterizedAttribute,
            (__bridge CFTypeRef)range,&result) != kAXErrorSuccess || !result) return @"";
    NSAttributedString *run = CFBridgingRelease(result);
    if (![run isKindOfClass:NSAttributedString.class] || ![run.string isEqual:selected]) return @"";
    NSRange effective;
    NSDictionary *attrs = [run attributesAtIndex:0 effectiveRange:&effective];
    if (effective.length != selected.length) return @"";
    id font = attrs[@"AXFont"];
    NSString *name = [font isKindOfClass:NSDictionary.class] ? text(font[@"AXFontName"]) : @"";
    NSCharacterSet *safe = [NSCharacterSet characterSetWithCharactersInString:
        @"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._+"];
    if (name.length > 64 || [name rangeOfCharacterFromSet:safe.invertedSet].location != NSNotFound) name = @"";
    id underline = attrs[@"AXUnderline"];
    if ([underline isKindOfClass:NSNumber.class] && [underline boolValue])
        return name.length ? [name stringByAppendingString:@" underline"] : @"underline";
    return name;
}

static BOOL rectOf(AXUIElementRef node, CGRect *rect) {
    id position = attribute(node, kAXPositionAttribute);
    id size = attribute(node, kAXSizeAttribute);
    return position && size &&
        CFGetTypeID((__bridge CFTypeRef)position) == AXValueGetTypeID() &&
        CFGetTypeID((__bridge CFTypeRef)size) == AXValueGetTypeID() &&
        AXValueGetValue((__bridge AXValueRef)position, kAXValueCGPointType, &rect->origin) &&
        AXValueGetValue((__bridge AXValueRef)size, kAXValueCGSizeType, &rect->size);
}
static BOOL secure(AXUIElementRef node) {
    return [text(attribute(node, kAXSubroleAttribute)) isEqualToString:@"AXSecureTextField"] ||
        [attribute(node, CFSTR("AXProtectedContent")) isEqual:@YES];
}

// AX and the window server use the same logical coordinate space. Match
// the front window before issuing the numeric window handle used by AUV.
static NSNumber *windowNumber(pid_t pid, CGRect frame) {
    NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
        kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
    for (NSDictionary *info in windows) {
        if ([info[(__bridge NSString *)kCGWindowOwnerPID] intValue] != pid ||
            [info[(__bridge NSString *)kCGWindowLayer] intValue] != 0) continue;
        CGRect r;
        if (CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)info[(__bridge NSString *)kCGWindowBounds], &r) &&
            fabs(r.origin.x-frame.origin.x)<2 && fabs(r.origin.y-frame.origin.y)<2 &&
            fabs(r.size.width-frame.size.width)<2 && fabs(r.size.height-frame.size.height)<2)
            return info[(__bridge NSString *)kCGWindowNumber];
    }
    return nil;
}

int orb_front_matches(unsigned int expected) {
    @autoreleasepool {
        NSRunningApplication *front = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (!front || front.processIdentifier == getpid()) return 0;
        AXUIElementRef app = AXUIElementCreateApplication(front.processIdentifier);
        AXUIElementSetMessagingTimeout(app, 0.15);
        id window = attribute(app, kAXFocusedWindowAttribute);
        id focused = attribute(app, kAXFocusedUIElementAttribute);
        CFRelease(app);
        CGRect bounds;
        if (!window || !focused || secure((__bridge AXUIElementRef)focused) ||
            !rectOf((__bridge AXUIElementRef)window, &bounds) ||
            !CGRectContainsRect(CGDisplayBounds(CGMainDisplayID()), bounds)) return 0;
        return windowNumber(front.processIdentifier, bounds).unsignedIntValue == expected;
    }
}

// AX ranges count UTF-16 units. A missing or partial viewport cannot
// opt a larger document into checked single-line edits.
static BOOL visibleDocument(AXUIElementRef node, NSString *value) {
    if (value.length <= 120) return YES;
    if (value.length > 1024 || ![value containsString:@"\n"]) return NO;
    id raw = attribute(node,kAXVisibleCharacterRangeAttribute);
    CFRange range;
    return raw && CFGetTypeID((__bridge CFTypeRef)raw) == AXValueGetTypeID() &&
        AXValueGetValue((__bridge AXValueRef)raw,kAXValueCFRangeType,&range) &&
        range.location == 0 && range.length == (CFIndex)value.length;
}

// Check identity and the complete previous value before changing the
// selection. NSString and AX ranges both use UTF-16 offsets. Only AUV
// supplies the replacement keystrokes after this selection is read back.
int orb_select_text(const char *raw) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:raw length:strlen(raw)];
        NSDictionary *args = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        NSString *old = text(args[@"old"]), *value = text(args[@"value"]);
        if (!old.length || !value.length) return 0;
        NSRange r = [value rangeOfString:old options:NSLiteralSearch];
        NSRange last = [value rangeOfString:old options:NSLiteralSearch | NSBackwardsSearch];
        if (r.location == NSNotFound || !NSEqualRanges(r, last)) return 0;

        NSRunningApplication *front = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (!front || front.processIdentifier == getpid() ||
            ![front.bundleIdentifier isEqual:args[@"app"]]) return 0;
        AXUIElementRef app = AXUIElementCreateApplication(front.processIdentifier);
        AXUIElementSetMessagingTimeout(app, 0.15);
        id window = attribute(app, kAXFocusedWindowAttribute);
        id focus = attribute(app, kAXFocusedUIElementAttribute);
        CFRelease(app);
        AXUIElementRef field = (__bridge AXUIElementRef)focus;
        AXUIElementRef win = (__bridge AXUIElementRef)window;
        CGRect bounds, rect;
        if (!window || !focus || secure(field) ||
            ![attribute(field,kAXRoleAttribute) isEqual:@"AXTextArea"] ||
            ![attribute(field,kAXEnabledAttribute) isEqual:@YES] ||
            ![attribute(field,kAXFocusedAttribute) isEqual:@YES] ||
            ![text(attribute(win,kAXTitleAttribute)) isEqual:args[@"title"]] ||
            !rectOf(win,&bounds) || !rectOf(field,&rect) ||
            ![windowNumber(front.processIdentifier,bounds) isEqual:args[@"id"]]) return 0;
        if (value.length > 120 && (!CGRectContainsRect(bounds,rect) || !visibleDocument(field,value))) return 0;
        rect = CGRectIntersection(rect,bounds);
        if (CGRectIsNull(rect) || lround(rect.origin.x) != [args[@"x"] longValue] ||
            lround(rect.origin.y) != [args[@"y"] longValue] ||
            lround(rect.size.width) != [args[@"w"] longValue] ||
            lround(rect.size.height) != [args[@"h"] longValue] ||
            ![attribute(field,kAXValueAttribute) isEqual:value]) return 0;
        CFRange span = CFRangeMake(r.location,r.length), readback;
        AXValueRef selection = AXValueCreate(kAXValueCFRangeType,&span);
        if (!selection) return 0;
        AXError result = AXUIElementSetAttributeValue(field,kAXSelectedTextRangeAttribute,selection);
        CFRelease(selection);
        if (result != kAXErrorSuccess) return 0;
        id current = attribute(field,kAXSelectedTextRangeAttribute);
        return current && CFGetTypeID((__bridge CFTypeRef)current) == AXValueGetTypeID() &&
            AXValueGetValue((__bridge AXValueRef)current,kAXValueCFRangeType,&readback) &&
            readback.location == span.location && readback.length == span.length &&
            [attribute(field,kAXValueAttribute) isEqual:value] &&
            [attribute(field,kAXSelectedTextAttribute) isEqual:old] &&
            [attribute(field,kAXFocusedAttribute) isEqual:@YES] &&
            NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier == front.processIdentifier;
    }
}

// An attached sheet can keep the parent window number and title.
// Do not infer dialog state from names, labels or the app identifier.
static BOOL dialogWindow(AXUIElementRef window) {
    NSString *subrole = text(attribute(window,kAXSubroleAttribute));
    if ([subrole isEqualToString:@"AXDialog"] || [subrole isEqualToString:@"AXSystemDialog"] ||
        [text(attribute(window,kAXRoleAttribute)) isEqualToString:@"AXSheet"] ||
        [attribute(window,CFSTR("AXModal")) isEqual:@YES]) return YES;
    id sheets = attribute(window,CFSTR("AXSheets"));
    return [sheets isKindOfClass:NSArray.class] && [sheets count] > 0;
}

char *orb_front_controls(void) {
    @autoreleasepool {
        NSRunningApplication *front = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (!front || front.processIdentifier == getpid() || !front.bundleIdentifier) return NULL;
        AXUIElementRef app = AXUIElementCreateApplication(front.processIdentifier);
        AXUIElementSetMessagingTimeout(app, 0.15);
        id window = attribute(app, kAXFocusedWindowAttribute);
        id focused = attribute(app, kAXFocusedUIElementAttribute);
        CFRelease(app);
        if (!window || !focused || secure((__bridge AXUIElementRef)focused)) return NULL;
        CGRect bounds;
        if (!rectOf((__bridge AXUIElementRef)window, &bounds)) return NULL;
        NSNumber *number = windowNumber(front.processIdentifier, bounds);
        if (!number) return NULL;
        NSString *title = text(attribute((__bridge AXUIElementRef)window,kAXTitleAttribute));
        BOOL dialog = dialogWindow((__bridge AXUIElementRef)window);
        NSMutableArray *queue = [NSMutableArray arrayWithObjects:focused, window, nil];
        NSMutableArray *items = [NSMutableArray array];
        NSMutableSet *seen = [NSMutableSet set];
        // Only reuse short static text included in this frame. A title
        // relationship alone must never expose another window's value.
        NSMapTable *captions = [NSMapTable strongToStrongObjectsMapTable];
        NSMutableDictionary<NSNumber *,id> *titles = [NSMutableDictionary dictionary];
        BOOL sensitive = NO;
        double deadline = NSProcessInfo.processInfo.systemUptime + 0.8;
        for (NSUInteger n=0; n<queue.count && n<320 && items.count<192; n++) {
            if (NSProcessInfo.processInfo.systemUptime > deadline) break;
            id object = queue[n];
            if ([seen containsObject:object]) continue;
            [seen addObject:object];
            AXUIElementRef node = (__bridge AXUIElementRef)object;
            if (secure(node)) { sensitive = YES; continue; }
            NSString *role = text(attribute(node, kAXRoleAttribute));
            if (!role.length) continue;
            CFArrayRef children = NULL;
            if (queue.count < 400 && AXUIElementCopyAttributeValues(node,kAXChildrenAttribute,0,80,&children)==kAXErrorSuccess && children)
                [queue addObjectsFromArray:CFBridgingRelease(children)];
            if ([role isEqualToString:@"AXWindow"] || [role isEqualToString:@"AXGroup"] || [role isEqualToString:@"AXWebArea"]) continue;
            CGRect rect;
            if (!rectOf(node,&rect)) continue;
            BOOL contained = CGRectContainsRect(bounds,rect);
            rect = CGRectIntersection(rect,bounds);
            if (CGRectIsNull(rect) || rect.size.width<3 || rect.size.height<3) continue;
            NSString *label = text(attribute(node,kAXTitleAttribute));
            if (!label.length) label = text(attribute(node,kAXDescriptionAttribute));
            if (!label.length) label = text(attribute(node,kAXPlaceholderValueAttribute));
            NSString *value = @"", *selectedText = @"", *scrollY = @"";
            BOOL truncated = NO, readOnly = NO, visualOnly = NO, rangeEditable = NO;
            BOOL popup = contained && [role isEqualToString:@"AXPopUpButton"];
            if (!label.length && (popup || [role isEqualToString:@"AXButton"]) && [attribute(node,kAXEnabledAttribute) isEqual:@YES]) {
                visualOnly = YES;
                label = [NSString stringWithFormat:@"%@ at %.1f%%, %.1f%%", popup ? @"Dropdown" : @"Icon",
                    100*(CGRectGetMidX(rect)-CGRectGetMinX(bounds))/CGRectGetWidth(bounds),
                    100*(CGRectGetMidY(rect)-CGRectGetMinY(bounds))/CGRectGetHeight(bounds)];
            }
            if ([role isEqualToString:@"AXScrollArea"] || [role isEqualToString:@"AXTextArea"])
                scrollY = verticalPosition(node);
            if ([role isEqualToString:@"AXScrollArea"]) {
                if (!label.length) label = role;
            } else if ([role isEqualToString:@"AXSlider"] || [role isEqualToString:@"AXScrollBar"]) {
                if (!label.length) label = role;
                id numberValue = attribute(node,kAXValueAttribute);
                if ([numberValue isKindOfClass:NSNumber.class]) value = [numberValue stringValue];
            } else if ([role isEqualToString:@"AXCheckBox"] || [role isEqualToString:@"AXToggleButton"] || [role isEqualToString:@"AXSwitch"] || [role isEqualToString:@"AXRadioButton"]) {
                id state = attribute(node,kAXValueAttribute);
                if ([state isKindOfClass:NSNumber.class]) {
                    value = [state isEqualToNumber:@1] ? @"on" : ([state isEqualToNumber:@0] ? @"off" : @"mixed");
                }
            } else if ([role isEqualToString:@"AXStaticText"]) {
                if (!label.length) label = text(attribute(node,kAXValueAttribute));
                if (![object isEqual:focused] && ![attribute(node,kAXSelectedAttribute) isEqual:@YES] &&
                    ![[label stringByReplacingOccurrencesOfString:@"\u200B" withString:@""]
                        stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet].length) continue;
                if (label.length && label.length <= 72) [captions setObject:label forKey:object];
            } else if ([role isEqualToString:@"AXTextField"] || [role isEqualToString:@"AXTextArea"] || [role isEqualToString:@"AXComboBox"]) {
                if (!label.length) {
                    id caption = attribute(node,kAXTitleUIElementAttribute);
                    if (caption) titles[@(items.count)] = caption;
                }
                Boolean writable = false;
                readOnly = [attribute(node,kAXEnabledAttribute) isEqual:@NO] ||
                    (AXUIElementIsAttributeSettable(node,kAXValueAttribute,&writable) == kAXErrorSuccess && !writable);
                id raw = attribute(node,kAXValueAttribute);
                value = text(raw);
                truncated = ![raw isKindOfClass:NSString.class] || value.length > 1024;
                if (!readOnly && !truncated && [role isEqual:@"AXTextArea"] && [object isEqual:focused] && [attribute(node,kAXEnabledAttribute) isEqual:@YES]) {
                    Boolean selectable = false;
                    rangeEditable = AXUIElementIsAttributeSettable(node,kAXSelectedTextRangeAttribute,&selectable)
                        == kAXErrorSuccess && selectable;
                    if (value.length > 120 && (!contained || !visibleDocument(node,value))) rangeEditable = NO;
                    if (rangeEditable) {
                        NSString *selection = text(attribute(node,kAXSelectedTextAttribute));
                        if (selection.length && [value rangeOfString:selection options:NSLiteralSearch].location != NSNotFound)
                            selectedText = selection;
                    }
                }
                if (value.length > 120 && !rangeEditable) truncated = YES;
                if (truncated) value = @"";
                if (!label.length) label = role;
            }
            if (!label.length && ![object isEqual:focused]) continue;
            if (!label.length) label = role;
            if (label.length>72) label = [label substringWithRange:[label rangeOfComposedCharacterSequencesForRange:NSMakeRange(0,71)]];
            [items addObject:@{@"id":@(items.count+1),@"label":label,@"value":value,@"truncated":@(truncated),@"visual_only":@(visualOnly),@"read_only":@(readOnly),@"range_editable":@(rangeEditable),@"selected_text":selectedText,@"scroll_y":scrollY,
                @"selection_style":(selectedText.length ? selectionStyle(node,selectedText) : @""),@"role":role,@"focused":@([object isEqual:focused]),
                @"selected":@([attribute(node,kAXSelectedAttribute) isEqual:@YES]),
                @"X":@(lround(rect.origin.x)),@"Y":@(lround(rect.origin.y)),@"W":@(lround(rect.size.width)),@"H":@(lround(rect.size.height))}];
        }
        for (NSNumber *index in titles) {
            NSString *label = [captions objectForKey:titles[index]];
            if (!label.length) continue;
            NSMutableDictionary *field = [items[index.unsignedIntegerValue] mutableCopy];
            field[@"label"] = label;
            items[index.unsignedIntegerValue] = field;
        }
        if (dialog != dialogWindow((__bridge AXUIElementRef)window) ||
            ![title isEqualToString:text(attribute((__bridge AXUIElementRef)window,kAXTitleAttribute))] ||
            NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier != front.processIdentifier) return NULL;
        // AXEdited is optional. Never turn an unsupported attribute into
        // a clean document or expose a document URL to the voice client.
        id edited = nil;
        if (!dialog && !sensitive && title.length && [text(attribute((__bridge AXUIElementRef)focused,kAXRoleAttribute)) isEqualToString:@"AXTextArea"]) {
            edited = attribute((__bridge AXUIElementRef)window,kAXEditedAttribute);
            if (!edited) {
                id close = attribute((__bridge AXUIElementRef)window,kAXCloseButtonAttribute);
                if (close && CFGetTypeID((__bridge CFTypeRef)close) == AXUIElementGetTypeID())
                    edited = attribute((__bridge AXUIElementRef)close,kAXEditedAttribute);
            }
            if (edited && CFGetTypeID((__bridge CFTypeRef)edited) != CFBooleanGetTypeID()) edited = nil;
        }
        NSDictionary *result = @{@"NoPreview":@(sensitive || !CGRectContainsRect(CGDisplayBounds(CGMainDisplayID()), bounds)),
            @"Edited":edited ?: NSNull.null,
            @"Title":title,@"Dialog":@(dialog),
            @"App":front.bundleIdentifier,@"Name":front.localizedName ?: front.bundleIdentifier,@"ID":number,@"Items":items,
            @"X":@(lround(bounds.origin.x)),@"Y":@(lround(bounds.origin.y)),@"W":@(lround(bounds.size.width)),@"H":@(lround(bounds.size.height))};
        NSData *data = [NSJSONSerialization dataWithJSONObject:result options:0 error:nil];
        return data ? strndup(data.bytes,data.length) : NULL;
    }
}

// Marks are separate non-activating windows. Keep AppKit work on the main
// queue and use AX global points, including displays left of the primary.
static NSMutableArray<NSPanel *> *orbMarks;
static NSPanel *orbDismissPanel, *orbCanvas;
static NSTimer *orbHoverTimer;
static NSDictionary *orbMarkOwner;

// A panel floats over other windows in the same application. Check the
// frontmost normal window of the foreground process, including geometry.
// This runs on the main queue. Avoid synchronous AX calls in the timer.
static NSDictionary *frontMarkSurface(void) {
    NSRunningApplication *front = NSWorkspace.sharedWorkspace.frontmostApplication;
    if (!front.bundleIdentifier || front.processIdentifier == getpid()) return nil;
    NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
        kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
    for (NSDictionary *info in windows) {
        if ([info[(__bridge NSString *)kCGWindowOwnerPID] intValue] != front.processIdentifier ||
            [info[(__bridge NSString *)kCGWindowLayer] intValue] != 0) continue;
        NSNumber *wid = info[(__bridge NSString *)kCGWindowNumber];
        NSDictionary *bounds = info[(__bridge NSString *)kCGWindowBounds];
        if (!wid || !bounds) return nil;
        return @{@"app":front.bundleIdentifier, @"id":wid, @"bounds":bounds,
            @"title":text(info[(__bridge NSString *)kCGWindowName])};
    }
    return nil;
}

static BOOL matchesMarkSurface(NSDictionary *surface, NSDictionary *request) {
    NSArray *frame = request[@"window"];
    if (![surface[@"app"] isEqual:request[@"app"]] || ![surface[@"id"] isEqual:request[@"id"]] ||
        frame.count != 4) return NO;
    CGRect r;
    return CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)surface[@"bounds"], &r) &&
        fabs(r.origin.x-[frame[0] doubleValue])<2 && fabs(r.origin.y-[frame[1] doubleValue])<2 &&
        fabs(r.size.width-[frame[2] doubleValue])<2 && fabs(r.size.height-[frame[3] doubleValue])<2;
}
void orb_erase_marks(void);
static NSColor *orbInk(NSString *key, NSColor *fallback) {
    return @{@"blue":NSColor.systemBlueColor, @"red":NSColor.systemRedColor,
             @"green":NSColor.systemGreenColor, @"yellow":NSColor.systemYellowColor,
             @"white":NSColor.whiteColor, @"black":NSColor.blackColor}[key] ?: fallback;
}
@interface OrbInkView : NSView
@property(nonatomic,copy) NSString *kind;
@property(nonatomic,strong) NSColor *ink;
@end
@implementation OrbInkView
- (void)drawRect:(NSRect)dirty {
    if ([self.kind isEqual:@"note"]) return;
    NSRect r=NSInsetRect(self.bounds,3,3);
    NSBezierPath *path;
    if ([self.kind isEqual:@"arrow"]) {
        path=[NSBezierPath bezierPath];
        CGFloat y=NSMidY(r);
        [path moveToPoint:NSMakePoint(NSMinX(r),y)];
        [path lineToPoint:NSMakePoint(NSMaxX(r),y)];
        [path lineToPoint:NSMakePoint(NSMaxX(r)-10,y+8)];
        [path moveToPoint:NSMakePoint(NSMaxX(r),y)];
        [path lineToPoint:NSMakePoint(NSMaxX(r)-10,y-8)];
    } else if ([self.kind isEqual:@"highlight"]) {
        path=[NSBezierPath bezierPathWithRoundedRect:r xRadius:5 yRadius:5];
    } else if (NSWidth(r) >= 2 * NSHeight(r)) {
        // Rounded ends leave the first and last glyphs inside the ring.
        CGFloat radius = MIN(24, NSHeight(r) / 2);
        path=[NSBezierPath bezierPathWithRoundedRect:r xRadius:radius yRadius:radius];
    } else path=[NSBezierPath bezierPathWithOvalInRect:r];
    [self.ink setStroke]; path.lineWidth=3; [path stroke];
}
- (void)dismissMark:(id)sender {
    NSWindow *mark = self.window;
    [orbDismissPanel orderOut:nil];
    [mark orderOut:nil];
    atomic_fetch_add(&overlayRevision,1);
    if (mark==orbCanvas) orbCanvas=nil;
    [orbMarks removeObject:mark];
    if (!orbMarks.count && !orbCanvas) orb_erase_marks();
}
@end

void orb_invalidate_ink(void) {
    atomic_fetch_add(&overlayRevision,1);
    orb_erase_marks();
}

void orb_erase_marks(void) {
    [orbCanvas orderOut:nil];
    orbCanvas=nil;
    [orbHoverTimer invalidate];
    orbHoverTimer = nil;
    [orbDismissPanel orderOut:nil];
    orbDismissPanel = nil;
    orbMarkOwner = nil;
    for (NSPanel *p in orbMarks) [p orderOut:nil];
    [orbMarks removeAllObjects];
}

// A single, non-key window owns all paths for the current surface. Each
// snapshot replaces its predecessor, including when a preview is committed.
@interface OrbCanvasPanel : NSPanel
@end
@implementation OrbCanvasPanel
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

@interface OrbCanvasView : OrbInkView
@property(nonatomic,copy) NSArray<NSDictionary *> *strokes;
@end
@implementation OrbCanvasView
- (BOOL)isFlipped { return YES; }
- (NSPoint)location:(NSDictionary *)p {
    return NSMakePoint(NSWidth(self.bounds)*[p[@"X"] doubleValue]/1000,
                       NSHeight(self.bounds)*[p[@"Y"] doubleValue]/1000);
}
- (void)drawRect:(NSRect)dirty {
    NSRectFillUsingOperation(dirty,NSCompositingOperationClear);
    for (NSDictionary *stroke in self.strokes) {
        NSArray *points=stroke[@"Points"];
        if (!points.count) continue;
        NSPoint first=[self location:points.firstObject];
        NSColor *color=orbInk(stroke[@"Color"],NSColor.systemBlueColor);
        NSString *tool=stroke[@"Tool"];
        if ([tool isEqual:@"text"]) {
            NSString *text=stroke[@"Text"];
            NSColor *back=([stroke[@"Color"] isEqual:@"black"] || [stroke[@"Color"] isEqual:@"blue"])
                ? NSColor.whiteColor : NSColor.blackColor;
            NSDictionary *attributes=@{NSFontAttributeName:[NSFont systemFontOfSize:15 weight:NSFontWeightMedium],
                NSForegroundColorAttributeName:color, NSBackgroundColorAttributeName:[back colorWithAlphaComponent:0.9]};
            CGFloat width=MIN(320,NSWidth(self.bounds));
            NSRect box=[text boundingRectWithSize:NSMakeSize(width,NSHeight(self.bounds))
                options:NSStringDrawingUsesLineFragmentOrigin attributes:attributes];
            first.x=MAX(0,MIN(first.x,NSWidth(self.bounds)-ceil(NSWidth(box))));
            first.y=MAX(0,MIN(first.y,NSHeight(self.bounds)-ceil(NSHeight(box))));
            [text drawInRect:NSMakeRect(first.x,first.y,width,ceil(NSHeight(box))) withAttributes:attributes];
            continue;
        }
        CGFloat width=[stroke[@"Width"] doubleValue];
        if ([tool isEqual:@"marker"]) color=[color colorWithAlphaComponent:0.35];
        [color set];
        if (points.count==1) {
            [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(first.x-width/2,first.y-width/2,width,width)] fill];
            continue;
        }
        NSBezierPath *path=[NSBezierPath bezierPath];
        path.lineWidth=width;
        path.lineJoinStyle=NSLineJoinStyleRound;
        path.lineCapStyle=NSLineCapStyleRound;
        [path moveToPoint:first];
        for (NSUInteger i=1;i<points.count;i++) {
            NSPoint p=[self location:points[i]];
            if ([points[i][@"Move"] boolValue]) [path moveToPoint:p];
            else [path lineToPoint:p];
        }
        [path stroke];
    }
}
@end

static BOOL paintCanvas(NSDictionary *d, NSDictionary *surface, CGFloat top) {
    if ([d[@"epoch"] unsignedLongLongValue]!=orb_overlay_revision() || orb_escape_stop()) return NO;
    NSDictionary *scene=d[@"scene"];
    NSMutableArray *strokes=[NSMutableArray array];
    if ([scene[@"Marks"] isKindOfClass:NSArray.class]) [strokes addObjectsFromArray:scene[@"Marks"]];
    if ([scene[@"Preview"] isKindOfClass:NSDictionary.class]) [strokes addObject:scene[@"Preview"]];
    if (!strokes.count) {
        [orbDismissPanel orderOut:nil];
        [orbCanvas orderOut:nil];
        orbCanvas=nil;
        if (!orbMarks.count) orb_erase_marks();
        return YES;
    }
    NSArray *f=d[@"window"];
    NSRect frame=NSMakeRect([f[0] doubleValue],top-[f[1] doubleValue]-[f[3] doubleValue],
                            [f[2] doubleValue],[f[3] doubleValue]);
    if (!orbCanvas) {
        orbCanvas=[[OrbCanvasPanel alloc] initWithContentRect:frame
            styleMask:NSWindowStyleMaskBorderless|NSWindowStyleMaskNonactivatingPanel
            backing:NSBackingStoreBuffered defer:NO];
        orbCanvas.backgroundColor=NSColor.clearColor;
        orbCanvas.opaque=NO;
        orbCanvas.hasShadow=NO;
        orbCanvas.ignoresMouseEvents=YES;
        orbCanvas.hidesOnDeactivate=NO;
        orbCanvas.level=NSPopUpMenuWindowLevel+1;
        orbCanvas.collectionBehavior=NSWindowCollectionBehaviorFullScreenAuxiliary;
        orbCanvas.contentView=[[OrbCanvasView alloc] initWithFrame:NSMakeRect(0,0,frame.size.width,frame.size.height)];
    }
    [orbCanvas setFrame:frame display:NO];
    OrbCanvasView *view=(OrbCanvasView *)orbCanvas.contentView;
    view.strokes=strokes;
    view.needsDisplay=YES;
    orbMarkOwner=surface;
    [orbCanvas orderFrontRegardless];
    return YES;
}

// The ink stays click-through. Only the small close button receives input,
// even when the marked control is inside the circle.
static void refreshMarks(void) {
    if (![frontMarkSurface() isEqual:orbMarkOwner]) {
        orb_invalidate_ink();
        return;
    }
    NSPoint mouse = NSEvent.mouseLocation;
    if (orbDismissPanel.isVisible && NSPointInRect(mouse,orbDismissPanel.frame)) return;
    NSArray *panels=orbMarks ?: @[];
    if (orbCanvas) panels=[panels arrayByAddingObject:orbCanvas];
    for (NSPanel *mark in panels.reverseObjectEnumerator) {
        NSRect hit=mark.frame;
        if (mark==orbCanvas) {
            OrbCanvasView *v=(OrbCanvasView *)mark.contentView;
            NSPoint pt=[v location:[v.strokes.lastObject[@"Points"] firstObject]];
            hit=NSMakeRect(NSMinX(hit)+pt.x-10,NSMaxY(hit)-pt.y-10,20,20);
        }
        if (!NSPointInRect(mouse,NSInsetRect(hit,-4,-4))) continue;
        if (!orbDismissPanel) {
            orbDismissPanel = [[NSPanel alloc] initWithContentRect:NSMakeRect(0,0,22,22)
                styleMask:NSWindowStyleMaskBorderless|NSWindowStyleMaskNonactivatingPanel
                backing:NSBackingStoreBuffered defer:NO];
            orbDismissPanel.level = NSPopUpMenuWindowLevel+2;
            orbDismissPanel.opaque = NO;
            orbDismissPanel.backgroundColor = NSColor.clearColor;
            orbDismissPanel.hidesOnDeactivate = NO;
            orbDismissPanel.collectionBehavior = mark.collectionBehavior;
            NSButton *close = [NSButton buttonWithTitle:@"×" target:nil action:@selector(dismissMark:)];
            close.bezelStyle = NSBezelStyleCircular;
            close.font = [NSFont systemFontOfSize:14 weight:NSFontWeightSemibold];
            orbDismissPanel.contentView = close;
        }
        ((NSButton *)orbDismissPanel.contentView).target = mark.contentView;
        NSRect area = mark.screen.visibleFrame;
        [orbDismissPanel setFrameOrigin:NSMakePoint(MAX(NSMinX(area), NSMinX(hit)-11),
            MIN(NSMaxY(area)-22, NSMaxY(hit)-11))];
        [orbDismissPanel orderFrontRegardless];
        return;
    }
    [orbDismissPanel orderOut:nil];
}

int orb_draw_mark(const char *raw) {
    @autoreleasepool {
        NSDictionary *d=[NSJSONSerialization JSONObjectWithData:[NSData dataWithBytes:raw length:strlen(raw)] options:0 error:nil];
        if (!d) return 0;
        __block int ok=0;
        void (^draw)(void)=^{
            NSString *op=d[@"op"];
            if ([op isEqual:@"clear"]) { orb_erase_marks(); ok=1; return; }
            NSDictionary *surface = frontMarkSurface();
            if (orbMarkOwner && ![orbMarkOwner isEqual:surface]) orb_invalidate_ink();
            if (!matchesMarkSurface(surface, d)) return;
            NSArray<NSScreen *> *screens=NSScreen.screens;
            if (!screens.count) return;
            CGFloat top=NSMaxY([screens.firstObject frame]);
            if ([op isEqual:@"ink"]) {
                ok=paintCanvas(d,surface,top);
                if (ok && orbCanvas && !orbHoverTimer)
                    orbHoverTimer=[NSTimer scheduledTimerWithTimeInterval:0.1 repeats:YES
                        block:^(NSTimer *timer){refreshMarks();}];
                return;
            }
            NSRect r=NSMakeRect([d[@"x"] doubleValue],top-[d[@"y"] doubleValue]-[d[@"h"] doubleValue],[d[@"w"] doubleValue],[d[@"h"] doubleValue]);
            NSScreen *display=nil;
            for (NSScreen *s in screens) if (NSPointInRect(NSMakePoint(NSMidX(r),NSMidY(r)),s.frame)) {display=s;break;}
            if (!display) return;
            NSRect box=NSInsetRect(r,-6,-6);
            if ([op isEqual:@"circle"] && NSWidth(r) >= 2 * NSHeight(r)) {
                CGFloat radius = MIN(24, (NSHeight(r) + 6) / 2);
                box=NSInsetRect(r,-radius-3,-6);
            }
            BOOL note=[op isEqual:@"note"];
            NSTextField *label=nil;
            if (note) {
                label=[NSTextField wrappingLabelWithString:d[@"text"]];
                label.font=[NSFont systemFontOfSize:15 weight:NSFontWeightMedium];
                label.textColor=orbInk(d[@"color"],NSColor.whiteColor);
                NSSize size=[label.cell cellSizeForBounds:NSMakeRect(0,260,1000,1000)];
                box=NSMakeRect(NSMinX(r),NSMinY(r)-ceil(size.height)-22,MIN(260,ceil(size.width))+20,ceil(size.height)+14);
                if (NSMinY(box)<NSMinY(display.visibleFrame)) box.origin.y=NSMaxY(r)+8;
            } else if ([op isEqual:@"arrow"]) {
                box=NSMakeRect(NSMinX(r)-50,NSMidY(r)-12,50,24);
                if (NSMinX(box)<NSMinX(display.frame)) box.origin.x=NSMinX(r);
            }
            if (note) {
                NSRect area=display.visibleFrame;
                box.origin.x=MAX(NSMinX(area),MIN(box.origin.x,NSMaxX(area)-box.size.width));
                box.origin.y=MAX(NSMinY(area),MIN(box.origin.y,NSMaxY(area)-box.size.height));
            }
            NSPanel *p=[[NSPanel alloc] initWithContentRect:box styleMask:NSWindowStyleMaskBorderless|NSWindowStyleMaskNonactivatingPanel backing:NSBackingStoreBuffered defer:NO];
            p.opaque=NO;p.backgroundColor=NSColor.clearColor;p.hidesOnDeactivate=NO;
            p.level=NSPopUpMenuWindowLevel+1;p.releasedWhenClosed=NO;
            p.collectionBehavior=NSWindowCollectionBehaviorCanJoinAllSpaces|NSWindowCollectionBehaviorFullScreenAuxiliary;
            OrbInkView *v=[[OrbInkView alloc]initWithFrame:NSMakeRect(0,0,box.size.width,box.size.height)];
            v.kind=op;v.ink=orbInk(d[@"color"],NSColor.systemBlueColor);
            p.contentView=v;
            p.ignoresMouseEvents=YES;
            if(note) {
                label.frame=NSInsetRect(v.bounds,10,7);
                [v addSubview:label];p.backgroundColor=orbInk(d[@"background"],NSColor.blackColor);
            }
            orbMarkOwner = surface;
            if (!orbHoverTimer) {
                orbHoverTimer = [NSTimer scheduledTimerWithTimeInterval:0.1 repeats:YES
                    block:^(NSTimer *timer) { refreshMarks(); }];
            }
            if (!orbMarks) orbMarks=[NSMutableArray array];
            if(orbMarks.count>=16){[orbDismissPanel orderOut:nil];[orbMarks.firstObject orderOut:nil];[orbMarks removeObjectAtIndex:0];}
            [orbMarks addObject:p];[p orderFrontRegardless];ok=1;
        };
        if (NSThread.isMainThread) draw(); else dispatch_sync(dispatch_get_main_queue(),draw);
        return ok;
    }
}
