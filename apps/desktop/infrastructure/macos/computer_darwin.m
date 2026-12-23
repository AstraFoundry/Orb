//go:build darwin

#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#import <CoreText/CoreText.h>
#import <Carbon/Carbon.h>
#import <QuartzCore/QuartzCore.h>
#include "display.h"
#include <stdatomic.h>
#include <math.h>
#include <unistd.h>
#include <time.h>
#include <string.h>

// Track physical input without suppressing, recording or replaying events.
// AppKit delivers both monitors on the main thread.
static id localKeys, globalInput;
static double previousEscape;
static atomic_bool stopRequested, toggleVoice;
int orb_voice_shortcut(void){return atomic_exchange(&toggleVoice,false);}
static atomic_ullong generation, overlayRevision;
static atomic_ullong pointerAt, keyboardAt, clickAt;
static atomic_bool monitorReady;
static unsigned long long inputTime(void) { return clock_gettime_nsec_np(CLOCK_UPTIME_RAW); }

// Skydive separates physical pointer motion from keyboard and click input.
// AUV posts from a process, so exclude those events from manual activity.
static void physicalInput(NSEvent *event) {
    CGEventRef cg = event.CGEvent;
    if (cg && CGEventGetIntegerValueField(cg,kCGEventSourceUnixProcessID) != 0) return;
    switch (event.type) {
        case NSEventTypeMouseMoved:
            atomic_store(&pointerAt,inputTime());
            return;
        case NSEventTypeKeyDown:
        case NSEventTypeFlagsChanged:
            atomic_store(&keyboardAt,inputTime());
            break;
        default:
            atomic_store(&clickAt,inputTime());
            break;
    }
    atomic_fetch_add(&generation,1);
}

int orb_input_activity(unsigned long long *out) {
    out[0] = atomic_load(&pointerAt);
    out[1] = atomic_load(&keyboardAt);
    out[2] = atomic_load(&clickAt);
    out[3] = inputTime();
    CGEventSourceStateID hid = kCGEventSourceStateHIDSystemState;
    CGEventFlags mask = kCGEventFlagMaskShift | kCGEventFlagMaskControl |
        kCGEventFlagMaskAlternate | kCGEventFlagMaskCommand | kCGEventFlagMaskSecondaryFn;
    return !atomic_load(&monitorReady) || (CGEventSourceFlagsState(hid) & mask) ||
        CGEventSourceButtonState(hid,kCGMouseButtonLeft) ||
        CGEventSourceButtonState(hid,kCGMouseButtonRight) ||
        CGEventSourceButtonState(hid,kCGMouseButtonCenter);
}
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
    atomic_store(&monitorReady,false);
    if (localKeys) [NSEvent removeMonitor:localKeys];
    if (globalInput) [NSEvent removeMonitor:globalInput];
    localKeys = globalInput = nil;
    previousEscape = 0;
    atomic_store(&pointerAt,0);
    atomic_store(&keyboardAt,0);
    atomic_store(&clickAt,0);
    atomic_store(&toggleVoice,false);
    atomic_store(&stopRequested, false);
    if (screenChange) [NSNotificationCenter.defaultCenter removeObserver:screenChange];
    screenChange=nil;
    if (!enabled) return;
    screenChange=[NSNotificationCenter.defaultCenter addObserverForName:NSApplicationDidChangeScreenParametersNotification
        object:nil queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *n){orb_invalidate_ink();}];
    localKeys = [NSEvent addLocalMonitorForEventsMatchingMask:(NSEventMaskKeyDown | NSEventMaskFlagsChanged) handler:^NSEvent *(NSEvent *e) {
        if (e.type == NSEventTypeFlagsChanged) {
            physicalInput(e);
            return e;
        }
        if (!e.isARepeat && e.keyCode==2 && (e.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask)==NSEventModifierFlagCommand && e.window.level>=NSFloatingWindowLevel){
            atomic_store(&toggleVoice,true);return nil;
        }
        checkInput(e);
        return e;
    }];
    NSEventMask mask = NSEventMaskKeyDown | NSEventMaskFlagsChanged | NSEventMaskMouseMoved |
        NSEventMaskLeftMouseDown | NSEventMaskRightMouseDown | NSEventMaskOtherMouseDown |
        NSEventMaskLeftMouseUp | NSEventMaskRightMouseUp | NSEventMaskOtherMouseUp |
        NSEventMaskLeftMouseDragged | NSEventMaskRightMouseDragged | NSEventMaskOtherMouseDragged |
        NSEventMaskScrollWheel;
    globalInput = [NSEvent addGlobalMonitorForEventsMatchingMask:mask handler:^(NSEvent *e) {
        checkInput(e);
        physicalInput(e);
    }];
    atomic_store(&monitorReady,globalInput && localKeys);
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

// Like Orca's recoverWindow, bind activation to a particular window. Unlike
// background automation, never restore a minimized target or guess another
// window of the same app. Keep Arion's PID/window identity local to the host.
static NSDictionary *visibleTarget(void) {
    NSRunningApplication *front = NSWorkspace.sharedWorkspace.frontmostApplication;
    if (!front || front.terminated) return nil;
    NSArray *list = CFBridgingRelease(CGWindowListCopyWindowInfo(
        kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
    NSDictionary *target = nil;
    CGRect screen = CGDisplayBounds(CGMainDisplayID());
    for (NSDictionary *info in list) {
        if ([info[(id)kCGWindowLayer] intValue] != 0 || [info[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
        CGRect bounds;
        if (!CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)info[(id)kCGWindowBounds], &bounds)
            || CGRectIsEmpty(bounds)) continue;
        pid_t pid = [info[(id)kCGWindowOwnerPID] intValue];
        // Even on another display, an active document takes precedence.
        if (pid == front.processIdentifier && (target || !CGRectIntersectsRect(bounds,screen))) return nil;
        if (target || !CGRectIntersectsRect(bounds, screen)) continue;
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
        if (pid == getpid() || !app.bundleIdentifier || app.hidden || app.terminated ||
            app.activationPolicy != NSApplicationActivationPolicyRegular || !CGRectContainsRect(screen, bounds)) return nil;
        NSNumber *number = info[(id)kCGWindowNumber];
        if (!number.unsignedIntValue) return nil;
        target = @{@"Front":@(front.processIdentifier), @"PID":@(pid), @"ID":number,
            @"App":app.bundleIdentifier, @"Name":app.localizedName ?: app.bundleIdentifier,
            @"Title":text(info[(id)kCGWindowName]), @"X":@(lround(bounds.origin.x)), @"Y":@(lround(bounds.origin.y)),
            @"W":@(lround(bounds.size.width)), @"H":@(lround(bounds.size.height))};
        if (pid == front.processIdentifier) return target;
    }
    return target;
}

char *orb_visible_target(void) {
    @autoreleasepool {
        NSDictionary *target = visibleTarget();
        if (!target) return NULL;
        NSData *data = [NSJSONSerialization dataWithJSONObject:target options:0 error:nil];
        return data ? strdup([[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding].UTF8String) : NULL;
    }
}

extern int orb_dispatch_cancelled(uintptr_t call);

static BOOL interrupted(uintptr_t call, unsigned long long expected) {
    return atomic_load(&generation) != expected || atomic_load(&stopRequested) || orb_dispatch_cancelled(call);
}

int orb_activate_target(const char *raw, unsigned long long expectedGeneration, uintptr_t call) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:raw length:strlen(raw)];
        NSDictionary *target = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        if (!target || [target[@"Front"] isEqual:target[@"PID"]] || ![target isEqual:visibleTarget()]) return 0;
        pid_t pid = [target[@"PID"] intValue];
        AXUIElementRef app = AXUIElementCreateApplication(pid);
        AXUIElementSetMessagingTimeout(app, 0.15);
        NSArray *windows = attribute(app, kAXWindowsAttribute);
        CFRelease(app);
        id match = nil;
        for (id object in windows) {
            AXUIElementRef window = (__bridge AXUIElementRef)object;
            CGRect frame;
            if (![attribute(window,kAXMinimizedAttribute) isEqual:@NO] || !rectOf(window,&frame)) continue;
            if (fabs(frame.origin.x-[target[@"X"] doubleValue]) >= 2 || fabs(frame.origin.y-[target[@"Y"] doubleValue]) >= 2 ||
                fabs(frame.size.width-[target[@"W"] doubleValue]) >= 2 || fabs(frame.size.height-[target[@"H"] doubleValue]) >= 2) continue;
            if (match || ![windowNumber(pid, frame) isEqual:target[@"ID"]]) return 0;
            match = object;
        }
        if (!match || ![target isEqual:visibleTarget()] || interrupted(call,expectedGeneration)) return 0;
        NSRunningApplication *owner = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
        if (![owner activateWithOptions:0]) return 0;
        pid_t current = NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier;
        if ((current != pid && current != [target[@"Front"] intValue]) ||
            interrupted(call,expectedGeneration)) return 0;
        return AXUIElementPerformAction((__bridge AXUIElementRef)match, kAXRaiseAction) == kAXErrorSuccess;
    }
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

// A SwiftUI sidebar can put the title on a nested cell instead of the row.
// Use a single, visible local caption. Never derive it from an editable value.
static NSString *visibleCaption(AXUIElementRef node, CGRect rect, int depth, BOOL link) {
    if (secure(node)) return @"";
    NSString *role = text(attribute(node,kAXRoleAttribute));
    if ([role isEqual:@"AXStaticText"]) {
        NSString *value = text(attribute(node,kAXValueAttribute));
        if (value.length) return value;
    } else if (![role isEqual:@"AXRow"] && ![role isEqual:@"AXCell"] && ![role isEqual:@"AXGroup"] && !(link && ([role isEqual:@"AXHeading"] || (depth == 3 && [role isEqual:@"AXLink"])))) return @"";
    NSString *label = text(attribute(node,kAXTitleAttribute));
    if (!label.length) label = text(attribute(node,kAXDescriptionAttribute));
    if (label.length || !depth) return label;
    CFArrayRef children = NULL;
    if (AXUIElementCopyAttributeValues(node,kAXChildrenAttribute,0,8,&children)!=kAXErrorSuccess || !children) return @"";
    NSString *found = @"";
    for (id child in CFBridgingRelease(children)) {
        AXUIElementRef sub = (__bridge AXUIElementRef)child;
        CGRect frame;
        if (!rectOf(sub,&frame) || !CGRectIntersectsRect(rect,frame)) continue;
        NSString *candidate = visibleCaption(sub,rect,depth-1,link);
        if (!candidate.length) continue;
        if (found.length && ![found isEqual:candidate]) return @"";
        found = candidate;
    }
    return found;
}

static NSString *rowCaption(AXUIElementRef node, CGRect rect, int depth) {
    return visibleCaption(node,rect,depth,NO);
}

// As in Orca's AXLink snapshot, collect the destination independently of
// descendant text. Keep it on this Mac and compare it again at dispatch.
static NSString *linkDestination(AXUIElementRef node) {
    id url = attribute(node,kAXURLAttribute);
    NSString *value = [url isKindOfClass:NSURL.class] ? [url absoluteString] : text(url);
    return value.length <= 1024 ? value : @"";
}

// Adapt Orca's VisibleRowSelection and RowSelectionClick. Only the left
// list of System Settings can use this path. Choose a single supported
// selection attribute before review, never follow a write with a click.
static id settingsList(AXUIElementRef node, CGRect rect, CGRect bounds) {
    if (CGRectGetMidX(rect)>=CGRectGetMidX(bounds) || !CGRectContainsRect(bounds,rect)) return nil;
    id parent = attribute(node,kAXParentAttribute);
    if (!parent) return nil;
    AXUIElementRef list = (__bridge AXUIElementRef)parent;
    NSString *role = text(attribute(list,kAXRoleAttribute));
    if (![@[@"AXOutline",@"AXTable",@"AXList"] containsObject:role]) return nil;
    id area = attribute(list,kAXParentAttribute);
    CGRect viewport;
    if (!area || ![text(attribute((__bridge AXUIElementRef)area,kAXRoleAttribute)) isEqual:@"AXScrollArea"] ||
        !rectOf((__bridge AXUIElementRef)area,&viewport) || !CGRectContainsPoint(viewport,CGPointMake(CGRectGetMidX(rect),CGRectGetMidY(rect)))) return nil;
    return parent;
}

static CFStringRef selectionKey(AXUIElementRef row, AXUIElementRef list) {
    Boolean writable = false;
    if (AXUIElementIsAttributeSettable(list,kAXSelectedRowsAttribute,&writable)==kAXErrorSuccess && writable) return kAXSelectedRowsAttribute;
    if (AXUIElementIsAttributeSettable(list,kAXSelectedChildrenAttribute,&writable)==kAXErrorSuccess && writable) return kAXSelectedChildrenAttribute;
    if (AXUIElementIsAttributeSettable(row,kAXSelectedAttribute,&writable)==kAXErrorSuccess && writable) return kAXSelectedAttribute;
    return NULL;
}

// Settings exposes pane navigation in View even when its sidebar is
// scrolled away. Read only these native menu commands. Never reveal a
// hidden row, construct a deep link or change a network switch.
static NSArray *menuChildren(id object) {
    if (!object || CFGetTypeID((__bridge CFTypeRef)object)!=AXUIElementGetTypeID()) return @[];
    CFArrayRef children = NULL;
    if (AXUIElementCopyAttributeValues((__bridge AXUIElementRef)object,kAXChildrenAttribute,0,96,&children)!=kAXErrorSuccess || !children)
        return @[];
    return CFBridgingRelease(children);
}

static NSDictionary *settingsViewPanes(AXUIElementRef app) {
    NSArray *allowed = @[@"Wi‑Fi",@"Wi-Fi",@"Bluetooth",@"Network",@"VPN",@"蓝牙",@"网络"];
    NSMutableDictionary *panes = [NSMutableDictionary dictionary];
    for (id barItem in menuChildren(attribute(app,kAXMenuBarAttribute))) {
        AXUIElementRef entry = (__bridge AXUIElementRef)barItem;
        NSString *title = text(attribute(entry,kAXTitleAttribute));
        if (!([title isEqual:@"View"] || [title isEqual:@"显示"])) continue;
        NSArray *menus = menuChildren(barItem);
        if (menus.count!=1 || ![attribute((__bridge AXUIElementRef)menus[0],kAXRoleAttribute) isEqual:@"AXMenu"]) continue;
        for (id object in menuChildren(menus[0])) {
            AXUIElementRef item = (__bridge AXUIElementRef)object;
            NSString *name = text(attribute(item,kAXTitleAttribute));
            if (![allowed containsObject:name] || ![attribute(item,kAXRoleAttribute) isEqual:@"AXMenuItem"] ||
                ![attribute(item,kAXEnabledAttribute) isEqual:@YES]) continue;
            if (panes[name]) return @{};
            panes[name] = object;
        }
    }
    return panes;
}

static BOOL dialogWindow(AXUIElementRef window);

static int pressSettingsPane(NSRunningApplication *front, NSDictionary *args, unsigned long long expected, unsigned long long pointer, uintptr_t call) {
    AXUIElementRef app = AXUIElementCreateApplication(front.processIdentifier);
    AXUIElementSetMessagingTimeout(app,0.15);
    id object = settingsViewPanes(app)[args[@"item"][@"label"]];
    id window = attribute(app,kAXFocusedWindowAttribute);
    CFRelease(app);
    AXUIElementRef win = (__bridge AXUIElementRef)window;
    if (!object || !window || dialogWindow(win) || ![text(attribute(win,kAXTitleAttribute)) isEqual:args[@"title"]] ||
        !orb_front_matches([args[@"id"] unsignedIntValue]) ||
        NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier != front.processIdentifier ||
        interrupted(call,expected) || atomic_load(&pointerAt) != pointer) return 0;
    return AXUIElementPerformAction((__bridge AXUIElementRef)object,kAXPressAction)==kAXErrorSuccess;
}

static BOOL nativeAddressField(AXUIElementRef node);

static BOOL searchBox(AXUIElementRef node) {
    return [text(attribute(node,kAXSubroleAttribute)) isEqual:@"AXSearchField"] ||
        [text(attribute(node,CFSTR("AXARIARole"))) isEqual:@"searchbox"];
}

// Hit-test the reviewed center in global points. A web button may wrap
// its own icon and text. Only its exact bounds, label and window qualify.
int orb_press_button(const char *raw, unsigned long long expected, unsigned long long pointer, uintptr_t call) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:raw length:strlen(raw)];
        NSDictionary *args = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        NSDictionary *item = args[@"item"];
        BOOL field = [item[@"search_field"] boolValue] || [item[@"address_bar"] boolValue];
        BOOL link = [item[@"role"] isEqual:@"AXLink"] && [args[@"url"] length] > 0;
        BOOL row = [item[@"native_select"] boolValue] && [item[@"sidebar"] boolValue] &&
            [item[@"role"] isEqual:@"AXRow"] && [args[@"app"] isEqual:@"com.apple.systempreferences"];
        NSRunningApplication *front = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (!front || front.processIdentifier == getpid() || ![front.bundleIdentifier isEqual:args[@"app"]]) return 0;
        if ([item[@"role"] isEqual:@"AXMenuItem"]) {
            if (![item[@"native_select"] boolValue] || ![front.bundleIdentifier isEqual:@"com.apple.systempreferences"]) return 0;
            return pressSettingsPane(front,args,expected,pointer,call);
        }
        CGRect r = CGRectMake([item[@"X"] doubleValue], [item[@"Y"] doubleValue],
                              [item[@"W"] doubleValue], [item[@"H"] doubleValue]);
        AXUIElementRef system = AXUIElementCreateSystemWide(), hit = NULL;
        AXError err = AXUIElementCopyElementAtPosition(system, CGRectGetMidX(r), CGRectGetMidY(r), &hit);
        CFRelease(system);
        if (err != kAXErrorSuccess || !hit) return 0;
        __attribute__((objc_precise_lifetime)) id object = CFBridgingRelease(hit);
        AXUIElementRef node = NULL;
        pid_t pid = 0;
        for (int depth = 0; object && depth < (row ? 7 : 4); depth++) {
            node = (__bridge AXUIElementRef)object;
            AXUIElementSetMessagingTimeout(node, 0.15);
            if (AXUIElementGetPid(node, &pid) != kAXErrorSuccess || pid != front.processIdentifier || secure(node)) return 0;
            NSString *role = text(attribute(node,kAXRoleAttribute));
            if ([role isEqual:(row ? @"AXRow" : link ? @"AXLink" : field ? item[@"role"] : @"AXButton")]) break;
            if (row && [role isEqual:@"AXCell"]) {
                object = attribute(node,kAXParentAttribute);
                node = NULL;
                continue;
            }
            if (![role isEqual:@"AXGroup"] && ![role isEqual:@"AXStaticText"] && ![role isEqual:@"AXImage"] &&
                !(link && [role isEqual:@"AXHeading"])) return 0;
            object = attribute(node,kAXParentAttribute);
            node = NULL;
        }
        if (!node || ((row || link || field) ? [attribute(node,kAXEnabledAttribute) isEqual:@NO] : ![attribute(node,kAXEnabledAttribute) isEqual:@YES])) return 0;
        id window = attribute(node,kAXWindowAttribute);
        CGRect bounds, rect;
        if (!window || !rectOf((__bridge AXUIElementRef)window,&bounds) || !rectOf(node,&rect) ||
            ![windowNumber(pid,bounds) isEqual:args[@"id"]] ||
            ![text(attribute((__bridge AXUIElementRef)window,kAXTitleAttribute)) isEqual:args[@"title"]]) return 0;
        rect = CGRectIntersection(bounds,rect);
        if (CGRectIsNull(rect) || lround(rect.origin.x)!=r.origin.x || lround(rect.origin.y)!=r.origin.y ||
            lround(rect.size.width)!=r.size.width || lround(rect.size.height)!=r.size.height) return 0;
        if (row) {
            id parent = settingsList(node,rect,bounds);
            if (!parent || ![rowCaption(node,rect,3) isEqual:item[@"label"]] ||
                ![attribute(node,kAXSelectedAttribute) isEqual:@NO]) return 0;
            AXUIElementRef list = (__bridge AXUIElementRef)parent;
            CFStringRef key = selectionKey(node,list);
            if (!key || !orb_front_matches([args[@"id"] unsignedIntValue]) || interrupted(call,expected) || atomic_load(&pointerAt) != pointer) return 0;
            if (CFEqual(key,kAXSelectedAttribute))
                return AXUIElementSetAttributeValue(node,key,kCFBooleanTrue)==kAXErrorSuccess;
            return AXUIElementSetAttributeValue(list,key,(__bridge CFArrayRef)@[object])==kAXErrorSuccess;
        }
        NSString *label = text(attribute(node,kAXTitleAttribute));
        if (!label.length) label = text(attribute(node,kAXDescriptionAttribute));
        if (!label.length) label = text(attribute(node,kAXPlaceholderValueAttribute));
        if (field) {
            if ([item[@"address_bar"] boolValue] && !nativeAddressField(node)) return 0;
            if ([item[@"search_field"] boolValue] && !searchBox(node)) return 0;
            if (![attribute(node,kAXValueAttribute) isEqual:(item[@"value"] ?: @"")]) return 0;
            if (!label.length) {
                id title = attribute(node,kAXTitleUIElementAttribute);
                if (title) label = visibleCaption((__bridge AXUIElementRef)title,bounds,0,NO);
                if (!label.length) label = item[@"role"];
            }
            if (label.length>72) label = [label substringWithRange:[label rangeOfComposedCharacterSequencesForRange:NSMakeRange(0,71)]];
        }
        if (link) {
            if (!label.length) label = visibleCaption(node,rect,3,YES);
            if (label.length>72) label = [label substringWithRange:[label rangeOfComposedCharacterSequencesForRange:NSMakeRange(0,71)]];
            if (![linkDestination(node) isEqual:args[@"url"]]) return 0;
        }
        if (!label.length || ![label isEqual:item[@"label"]] || !orb_front_matches([args[@"id"] unsignedIntValue]) ||
            interrupted(call,expected) || atomic_load(&pointerAt) != pointer) return 0;
        // A negative result means dispatch was attempted and must never be replayed.
        AXError result = field ? AXUIElementSetAttributeValue(node,kAXFocusedAttribute,kCFBooleanTrue)
                               : AXUIElementPerformAction(node,kAXPressAction);
        return result == kAXErrorSuccess ? 1 : -1;
    }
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

// Adapt Orca's VisibleRowSelection. In Settings, AXChildren on a list can
// materialize offscreen rows. Unlike an ordinary table, never fall back to
// enumerating every row. Descend from the window so focus cannot skip a clip.
static NSArray *controlChildren(AXUIElementRef node, NSString *role, BOOL settings, NSUInteger remaining) {
    if (!remaining) return @[];
    CFIndex limit = MIN(80,remaining);
    CFArrayRef children = NULL;
    BOOL list = settings && [@[@"AXOutline",@"AXList",@"AXTable"] containsObject:role];
    if (list && AXUIElementCopyAttributeValues(node,kAXVisibleRowsAttribute,0,limit,&children)==kAXErrorSuccess && children)
        return CFBridgingRelease(children);
    CFStringRef key = list ? kAXVisibleChildrenAttribute : kAXChildrenAttribute;
    if (AXUIElementCopyAttributeValues(node,key,0,limit,&children)==kAXErrorSuccess && children)
        return CFBridgingRelease(children);
    return @[];
}

// Only the native browser toolbar can establish address field provenance.
// Web search inputs have their own narrower user-turn policy.
static BOOL nativeAddressField(AXUIElementRef node) {
    BOOL toolbar = NO;
    id ancestor = attribute(node,kAXParentAttribute);
    for (int depth=0; ancestor && depth<10; depth++) {
        AXUIElementRef parent = (__bridge AXUIElementRef)ancestor;
        NSString *role = text(attribute(parent,kAXRoleAttribute));
        if (!role.length || [role isEqual:@"AXWebArea"] || [role isEqual:@"AXSheet"]) return NO;
        if ([role isEqual:@"AXWindow"]) return toolbar;
        if ([role isEqual:@"AXToolbar"]) toolbar = YES;
        ancestor = attribute(parent,kAXParentAttribute);
    }
    return NO;
}

char *orb_foreground_app(void) {
    @autoreleasepool {
        NSString *bundle = NSWorkspace.sharedWorkspace.frontmostApplication.bundleIdentifier;
        return bundle.length ? strdup(bundle.UTF8String) : NULL;
    }
}

// Never classify a denied, unsupported or protected AX read as a window
// that is still opening. Launching processes can also miss the AX deadline.
static id focusedAttribute(AXUIElementRef app, CFStringRef key, int *pending) {
    CFTypeRef value = NULL;
    AXError err = AXUIElementCopyAttributeValue(app,key,&value);
    if (err == kAXErrorNoValue || err == kAXErrorCannotComplete || (err == kAXErrorSuccess && !value))
        *pending = 1;
    return err == kAXErrorSuccess ? CFBridgingRelease(value) : nil;
}

// Unsupported optional attributes differ from an unreachable control.
static BOOL optionalAttribute(AXUIElementRef node, CFStringRef key, id *value) {
    CFTypeRef raw = NULL;
    AXError result = AXUIElementCopyAttributeValue(node,key,&raw);
    *value = CFBridgingRelease(raw);
    return result == kAXErrorAttributeUnsupported || (result == kAXErrorSuccess && *value);
}

static BOOL readAXRange(id raw, CFRange *range) {
    return raw && CFGetTypeID((__bridge CFTypeRef)raw) == AXValueGetTypeID() &&
        AXValueGetValue((__bridge AXValueRef)raw,kAXValueCFRangeType,range) &&
        range->location >= 0 && range->length >= 0;
}

// A read-only AXValue can be the transcript of a live keyboard surface.
// Bind only the single, visible insertion line. Never send scrollback to
// the driver or infer a keyboard target from a role or application name.
static NSString *keyboardLine(AXUIElementRef node, NSString *value) {
    id protectedContent, subrole;
    Boolean writable = false;
    if (!optionalAttribute(node,CFSTR("AXProtectedContent"),&protectedContent) || (protectedContent && ![protectedContent isEqual:@NO]) ||
        !optionalAttribute(node,kAXSubroleAttribute,&subrole) || [subrole isEqual:@"AXSecureTextField"] ||
        ![attribute(node,kAXFocusedAttribute) isEqual:@YES] ||
        AXUIElementIsAttributeSettable(node,kAXSelectedTextRangeAttribute,&writable) != kAXErrorSuccess || !writable)
        return nil;
    CFRange caret, visible;
    if (!readAXRange(attribute(node,kAXSelectedTextRangeAttribute),&caret) || caret.length != 0 ||
        !readAXRange(attribute(node,kAXVisibleCharacterRangeAttribute),&visible) ||
        caret.location < visible.location || caret.location-visible.location > visible.length ||
        (NSUInteger)caret.location > value.length) return nil;
    id ranges;
    if (!optionalAttribute(node,kAXSelectedTextRangesAttribute,&ranges)) return nil;
    if (ranges) {
        CFRange selected;
        if (![ranges isKindOfClass:NSArray.class] || [ranges count] != 1 ||
            !readAXRange([ranges firstObject],&selected) || selected.length || selected.location != caret.location)
            return nil;
    }
    NSRange trailing = NSMakeRange(caret.location, value.length-caret.location);
    if ([value rangeOfCharacterFromSet:NSCharacterSet.whitespaceAndNewlineCharacterSet.invertedSet
                              options:0 range:trailing].location != NSNotFound) return nil;
    NSUInteger start = NSMaxRange([value rangeOfCharacterFromSet:NSCharacterSet.newlineCharacterSet
                                                        options:NSBackwardsSearch range:NSMakeRange(0,caret.location)]);
    if (start == NSNotFound) start = 0;
    if (start < (NSUInteger)visible.location || caret.location-start > 1024) return nil;
    return [value substringWithRange:NSMakeRange(start,caret.location-start)];
}

char *orb_front_controls(int *own, int *pending, int passive, const char *expected, int *mismatch) {
    @autoreleasepool {
        NSRunningApplication *front = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (expected && ![front.bundleIdentifier isEqualToString:[NSString stringWithUTF8String:expected]]) {
            *mismatch = 1;
            return NULL;
        }
        *own = front && front.processIdentifier == getpid();
        if (!front || *own || !front.bundleIdentifier) return NULL;
        // Resolving rows in a virtualized Settings list can move the viewport.
        // Decide on the same process we will inspect, before the first AX call.
        BOOL settings = [front.bundleIdentifier isEqual:@"com.apple.systempreferences"];
        if (settings && passive) return NULL;
        AXUIElementRef app = AXUIElementCreateApplication(front.processIdentifier);
        AXUIElementSetMessagingTimeout(app, 0.15);
        id window = focusedAttribute(app,kAXFocusedWindowAttribute,pending);
        id focused = window ? focusedAttribute(app,kAXFocusedUIElementAttribute,pending) : nil;
        CFRelease(app);
        if (!window || !focused || secure((__bridge AXUIElementRef)focused)) return NULL;
        CGRect bounds;
        if (!rectOf((__bridge AXUIElementRef)window, &bounds)) return NULL;
        NSNumber *number = windowNumber(front.processIdentifier, bounds);
        if (!number) { *pending = 1; return NULL; }
        NSString *title = text(attribute((__bridge AXUIElementRef)window,kAXTitleAttribute));
        BOOL dialog = dialogWindow((__bridge AXUIElementRef)window);
        NSMutableArray *queue = settings ? [NSMutableArray arrayWithObject:window] :
            [NSMutableArray arrayWithObjects:focused, window, nil];
        NSMapTable *clips = settings ? [NSMapTable strongToStrongObjectsMapTable] : nil;
        NSMutableArray *items = [NSMutableArray array];
        NSMutableSet *seen = [NSMutableSet set];
        // Only reuse short static text included in this frame. A title
        // relationship alone must never expose another window's value.
        NSMapTable *captions = [NSMapTable strongToStrongObjectsMapTable];
        NSMutableDictionary<NSNumber *,id> *titles = [NSMutableDictionary dictionary];
        BOOL sensitive = NO;
        double deadline = NSProcessInfo.processInfo.systemUptime + 0.8;
        // Web apps can put hundreds of structural nodes before a visible
        // toolbar. Bound the worklist separately from the exposed controls.
        const NSUInteger nodeBudget = 1024;
        for (NSUInteger n=0; n<queue.count && items.count<192; n++) {
            if (NSProcessInfo.processInfo.systemUptime > deadline) break;
            id object = queue[n];
            if ([seen containsObject:object]) continue;
            [seen addObject:object];
            AXUIElementRef node = (__bridge AXUIElementRef)object;
            if (secure(node)) { sensitive = YES; continue; }
            NSString *role = text(attribute(node, kAXRoleAttribute));
            if (!role.length) continue;
            NSValue *clip = [clips objectForKey:object];
            CGRect viewport = clip ? clip.rectValue : bounds;
            CGRect rect = CGRectZero;
            BOOL hasFrame = settings && rectOf(node,&rect);
            BOOL row = settings && [role isEqual:@"AXRow"];
            BOOL area = settings && [role isEqual:@"AXScrollArea"];
            if (settings) {
                if ((row || area) && !hasFrame) continue;
                if (hasFrame && !CGRectIntersectsRect(rect,viewport)) continue;
                if (row && !CGRectContainsPoint(viewport,CGPointMake(CGRectGetMidX(rect),CGRectGetMidY(rect)))) continue;
                if (area) {
                    viewport = CGRectIntersection(viewport,rect);
                    clip = [NSValue valueWithRect:viewport];
                }
            }
            BOOL contained = hasFrame && CGRectContainsRect(bounds,rect);
            id list = row && contained && !dialog ? settingsList(node,rect,bounds) : nil;
            // The sidebar caption belongs to its row. Do not issue a
            // separate clickable AXStaticText for the same pane.
            if (!list && queue.count < nodeBudget) {
                NSArray *children = controlChildren(node,role,settings,nodeBudget-queue.count);
                if (clip) for (id child in children) [clips setObject:clip forKey:child];
                [queue addObjectsFromArray:children];
            }
            if ([role isEqualToString:@"AXWindow"] || [role isEqualToString:@"AXGroup"] || [role isEqualToString:@"AXWebArea"]) continue;
            if (!hasFrame && !rectOf(node,&rect)) continue;
            contained = CGRectContainsRect(bounds,rect);
            rect = CGRectIntersection(rect,viewport);
            if (CGRectIsNull(rect) || rect.size.width<3 || rect.size.height<3) continue;
            NSString *label = text(attribute(node,kAXTitleAttribute));
            if (!label.length) label = text(attribute(node,kAXDescriptionAttribute));
            if (!label.length) label = text(attribute(node,kAXPlaceholderValueAttribute));
            NSString *value = @"", *selectedText = @"", *scrollY = @"";
            BOOL truncated = NO, readOnly = NO, visualOnly = NO, rangeEditable = NO;
            BOOL searchField = NO;
            NSString *caretLine = nil;
            NSString *destination = @"";
            if (contained && [role isEqual:@"AXLink"] && ![attribute(node,kAXEnabledAttribute) isEqual:@NO]) {
                if (!label.length) label = visibleCaption(node,rect,3,YES);
                destination = linkDestination(node);
            }
            BOOL sidebar = NO, nativeSelect = NO;
            if (list) {
                if (!label.length) label = rowCaption(node,rect,3);
                sidebar = label.length && label.length<=72 && ![attribute(node,kAXEnabledAttribute) isEqual:@NO];
                nativeSelect = sidebar && [attribute(node,kAXSelectedAttribute) isEqual:@NO] &&
                    selectionKey(node,(__bridge AXUIElementRef)list)!=NULL;
            }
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
                id enabled;
                BOOL enabledKnown = optionalAttribute(node,kAXEnabledAttribute,&enabled);
                AXError access = AXUIElementIsAttributeSettable(node,kAXValueAttribute,&writable);
                BOOL fixedValue = access == kAXErrorSuccess && !writable;
                BOOL unavailable = !enabledKnown || (access != kAXErrorSuccess && access != kAXErrorAttributeUnsupported);
                // A failed read must not turn a transcript into a writable field.
                // Keep unrelated controls available when this one times out.
                readOnly = unavailable || [enabled isEqual:@NO] || fixedValue;
                if ([role isEqual:@"AXTextArea"] && [object isEqual:focused]) {
                    // Secure event input is process-wide. Serialize the
                    // Carbon query across foreground and passive reads.
                    @synchronized (NSProcessInfo.processInfo) {
                        if (IsSecureEventInputEnabled()) return NULL;
                    }
                }
                if (contained && !readOnly && ![role isEqual:@"AXTextArea"]) {
                    searchField = searchBox(node);
                }
                id raw = unavailable ? nil : attribute(node,kAXValueAttribute);
                value = text(raw);
                truncated = ![raw isKindOfClass:NSString.class] || value.length > 1024;
                if (fixedValue && [role isEqual:@"AXTextArea"]) {
                    id line;
                    BOOL known = optionalAttribute(node,kAXInsertionPointLineNumberAttribute,&line);
                    // Keep ordinary static values readable, but never project a
                    // transcript or treat an AX failure as permission to type.
                    if (!known || line) truncated = YES;
                    if ([object isEqual:focused] && known && [line isKindOfClass:NSNumber.class] && [line integerValue] >= 0 &&
                        !dialog && contained && (!enabled || [enabled isEqual:@YES]) && [raw isKindOfClass:NSString.class])
                        caretLine = keyboardLine(node,value);
                }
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
            BOOL addressBar = [front.bundleIdentifier isEqual:@"com.apple.Safari"] &&
                [object isEqual:focused] && [role isEqual:@"AXTextField"] && nativeAddressField(node);
            [items addObject:@{@"CaretLine":caretLine ?: NSNull.null,@"address_bar":@(addressBar),@"search_field":@(searchField),@"destination":destination,
                @"sidebar":@(sidebar),@"native_select":@(nativeSelect),@"id":@(items.count+1),@"label":label,@"value":value,@"truncated":@(truncated),@"visual_only":@(visualOnly),@"read_only":@(readOnly),@"range_editable":@(rangeEditable),@"selected_text":selectedText,@"scroll_y":scrollY,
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
        if (settings && !dialog && !sensitive && CGRectContainsRect(CGDisplayBounds(CGMainDisplayID()), bounds)) {
            AXUIElementRef owner = AXUIElementCreateApplication(front.processIdentifier);
            AXUIElementSetMessagingTimeout(owner,0.15);
            NSMutableDictionary *panes = [settingsViewPanes(owner) mutableCopy];
            CFRelease(owner);
            [panes removeObjectForKey:title];
            for (NSDictionary *item in items) {
                if ([item[@"sidebar"] boolValue]) [panes removeObjectForKey:item[@"label"]];
            }
            // These commands have no coordinates. Assign stable IDs ahead
            // of the detail pane, which can change during a network scan.
            NSUInteger index = 0;
            for (NSString *name in [panes.allKeys sortedArrayUsingSelector:@selector(compare:)]) {
                [items insertObject:@{@"role":@"AXMenuItem",@"native_select":@YES,@"label":name} atIndex:index++];
            }
            if (index) {
                while (items.count>192) [items removeLastObject];
                for (NSUInteger i=0; i<items.count; i++) {
                    NSMutableDictionary *item = [items[i] mutableCopy];
                    item[@"id"] = @(i+1);
                    items[i] = item;
                }
            }
            if (NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier!=front.processIdentifier ||
                dialogWindow((__bridge AXUIElementRef)window) ||
                ![title isEqual:text(attribute((__bridge AXUIElementRef)window,kAXTitleAttribute))]) return NULL;
        }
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
        // A C logical expression has type int. Box it as a JSON boolean
        // so Go can decode the entire Window, including protected views.
        BOOL noPreview = sensitive || !CGRectContainsRect(CGDisplayBounds(CGMainDisplayID()), bounds);
        NSDictionary *result = @{@"NoPreview":@(noPreview),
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

// A display drawing can outlive the app underneath it. Do not let a
// foreground change dismiss it or invalidate its in-flight updates.
static NSPanel *displayCanvas, *displayDismiss;
static __weak NSWindow *displayPill;
static NSWindowLevel pillLevel;
static NSTimer *displayHover;
static id displayChange;
static atomic_ullong displayRevision;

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
             @"orange":NSColor.systemOrangeColor, @"purple":NSColor.systemPurpleColor,
             @"pink":NSColor.systemPinkColor, @"brown":NSColor.systemBrownColor,
             @"cyan":NSColor.systemCyanColor, @"teal":NSColor.systemTealColor,
             @"indigo":NSColor.systemIndigoColor, @"magenta":NSColor.magentaColor,
             @"gray":NSColor.systemGrayColor, @"mint":NSColor.systemMintColor,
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
    NSPanel *mark = (NSPanel *)self.window;
    if (!mark) return;
    if (mark == displayCanvas) {
        orb_clear_display_ink();
        return;
    }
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

// As in Arion/MyGo's menu contrast check, use relative luminance after
// resolving the actual appearance. A contrasting edge survives an equal
// undercoat without sampling the desktop or changing the requested paint.
static CGFloat linearChannel(CGFloat c) {
    return c<=0.04045 ? c/12.92 : pow((c+0.055)/1.055,2.4);
}
static NSColor *canvasContrast(NSColor *ink) {
    NSColor *rgb=[ink colorUsingColorSpace:NSColorSpace.sRGBColorSpace];
    CGFloat light=0.2126*linearChannel(rgb.redComponent)
                 +0.7152*linearChannel(rgb.greenComponent)
                 +0.0722*linearChannel(rgb.blueComponent);
    NSColor *edge=(light+0.05)/0.05 >= 1.05/(light+0.05) ? NSColor.blackColor : NSColor.whiteColor;
    return [edge colorWithAlphaComponent:ink.alphaComponent];
}

// Core Text gives the visible outline, independent of baseline and advance.
// Prefer a monochrome symbol over an emoji so ink retains the requested color.
static BOOL paintCanvasGlyph(NSString *symbol, NSPoint lo, NSPoint hi, NSColor *ink) {
    // Playback interpolates the second corner and may round it back to
    // the first. A zero-area tip is an empty frame, not a completed box.
    if (hi.x==lo.x || hi.y==lo.y) return YES;
    if (symbol.length<1 || symbol.length>2 || hi.x<lo.x || hi.y<lo.y) return NO;
    UniChar chars[2];
    [symbol getCharacters:chars range:NSMakeRange(0,symbol.length)];
    if (symbol.length==2 && (!CFStringIsSurrogateHighCharacter(chars[0]) ||
                             !CFStringIsSurrogateLowCharacter(chars[1]))) return NO;
    CTFontRef primary=CTFontCreateWithName(CFSTR("AppleSymbols"),128,NULL);
    CTFontRef font=CTFontCreateForString(primary,(__bridge CFStringRef)symbol,CFRangeMake(0,symbol.length));
    CFRelease(primary);
    if (!font) return NO;
    CGGlyph glyphs[2]={0};
    CGPathRef path=NULL;
    if (CTFontGetGlyphsForCharacters(font,chars,glyphs,symbol.length) && glyphs[0])
        path=CTFontCreatePathForGlyph(font,glyphs[0],NULL);
    CFRelease(font);
    if (!path) return NO;
    CGRect bounds=CGPathGetPathBoundingBox(path);
    if (CGRectIsEmpty(bounds)) {
        CGPathRelease(path);
        return NO;
    }
    CGFloat w=hi.x-lo.x,h=hi.y-lo.y;
    CGFloat edge=MIN(1.25,MIN(w,h)/16);
    CGFloat scale=MIN((w-2*edge)/bounds.size.width,(h-2*edge)/bounds.size.height);
    CGContextRef context=NSGraphicsContext.currentContext.CGContext;
    CGContextSaveGState(context);
    CGContextTranslateCTM(context,(lo.x+hi.x)/2,(lo.y+hi.y)/2);
    // The view is flipped. Core Text outlines use an upward y axis.
    CGContextScaleCTM(context,scale,-scale);
    CGContextTranslateCTM(context,-CGRectGetMidX(bounds),-CGRectGetMidY(bounds));
    CGContextAddPath(context,path);
    // Stroke behind the fill to preserve the interior of thin symbols.
    [canvasContrast(ink) setStroke];
    CGContextSetLineWidth(context,2*edge/scale);
    CGContextSetLineJoin(context,kCGLineJoinRound);
    CGContextStrokePath(context);
    CGContextAddPath(context,path);
    CGPathRelease(path);
    CGContextFillPath(context);
    CGContextRestoreGState(context);
    return YES;
}

// Preserve Skydive's separation between authored fill and stroke. Use the
// same adaptive contrast as glyphs, but only on indistinguishable backing.
// The backing consists of Orb's own opaque vector paths in paint order.
// Never read window pixels, approximate a footprint by its box or attach
// decoration to the editable scene.
@interface OrbPathPaint : NSObject {
@public
    CGPathRef area;
    CGRect bounds;
    NSColor *color;
}
@end
@implementation OrbPathPaint
- (void)dealloc { CGPathRelease(area); }
@end

// Two one-dimensional coverage maps keep a bit for each painted path.
// Intersection gives candidates in paint order without walking the whole
// scene for each segment. Each axis has roughly one bin per square root
// of the path capacity. A bin match alone never establishes coverage.
@interface OrbPathStack : NSObject {
@public
    NSMutableArray<OrbPathPaint *> *paints;
    NSUInteger bins,words;
    CGFloat xScale,yScale;
    uint64_t *rows,*columns;
}
@end
@implementation OrbPathStack
- (instancetype)initWithStrokes:(NSArray<NSDictionary *> *)strokes size:(NSSize)size {
    if (!(self=[super init])) return nil;
    NSUInteger capacity=0;
    for (NSDictionary *stroke in strokes) {
        NSArray *points=stroke[@"Points"];
        // A drawable path needs at least two points. This also covers
        // partial playback, which can end with a single move.
        capacity+=points.count/2;
    }
    bins=MAX(1,ceil(sqrt(capacity)));
    words=MAX(1,(capacity+63)/64);
    xScale=bins/MAX(1,size.width);
    yScale=bins/MAX(1,size.height);
    paints=[NSMutableArray array];
    rows=calloc(2*bins*words,sizeof(*rows));
    if (!rows) return nil;
    columns=rows+bins*words;
    return self;
}
- (void)dealloc { free(rows); }

static NSUInteger paintBin(CGFloat value, NSUInteger count) {
    // A stroke can extend beyond either boundary. Keep those candidates
    // in the outer bins and apply the exact vector test afterwards.
    return (NSUInteger)MIN((CGFloat)(count-1),MAX(0,value));
}
- (void)addPaint:(OrbPathPaint *)paint {
    NSUInteger i=paints.count;
    [paints addObject:paint];
    CGRect b=paint->bounds;
    if (CGRectIsEmpty(b)) return;
    uint64_t bit=UINT64_C(1)<<(i%64);
    NSUInteger last=paintBin(CGRectGetMaxX(b)*xScale,bins);
    for (NSUInteger x=paintBin(CGRectGetMinX(b)*xScale,bins);x<=last;x++)
        columns[x*words+i/64]|=bit;
    last=paintBin(CGRectGetMaxY(b)*yScale,bins);
    for (NSUInteger y=paintBin(CGRectGetMinY(b)*yScale,bins);y<=last;y++)
        rows[y*words+i/64]|=bit;
}
@end

static BOOL matchingPaint(OrbPathStack *stack, CGPoint point, CGPoint across,
                          NSColor *color, CGPathRef area) {
    const uint64_t *row=stack->rows+paintBin(point.y*stack->yScale,stack->bins)*stack->words;
    const uint64_t *column=stack->columns+paintBin(point.x*stack->xScale,stack->bins)*stack->words;
    for (NSUInteger w=stack->words;w>0;) {
        w--;
        uint64_t candidates=row[w]&column[w];
        while (candidates) {
            NSUInteger bit=63-__builtin_clzll(candidates);
            candidates&=~(UINT64_C(1)<<bit);
            OrbPathPaint *paint=stack->paints[w*64+bit];
            if (CGRectContainsPoint(paint->bounds,point) &&
                CGPathContainsPoint(paint->area,NULL,point,false))
                return [paint->color isEqual:color] &&
                    CGPathContainsPoint(paint->area,NULL,across,false) &&
                    !CGPathContainsPoint(area,NULL,point,false);
        }
    }
    return NO;
}

// Sample the visible backing outside each segment. It has to continue
// across the boundary to qualify, so adjacent fills remain seamless.
// Never derive the edge from a buried color beneath the new shape.
static BOOL needsPathEdge(OrbPathStack *stack, NSBezierPath *path,
                          OrbPathPaint *mark, CGFloat offset) {
    if (!stack->paints.count) return NO;
    NSPoint a;
    [path elementAtIndex:0 associatedPoints:&a];
    for (NSInteger i=1;i<path.elementCount;i++) {
        NSPoint b;
        if ([path elementAtIndex:i associatedPoints:&b]!=NSBezierPathElementLineTo) continue;
        CGFloat dx=b.x-a.x,dy=b.y-a.y,length=hypot(dx,dy);
        if (length>0) {
            CGFloat x=(a.x+b.x)/2,y=(a.y+b.y)/2;
            CGFloat u=dy*offset/length,v=-dx*offset/length;
            CGPoint left=CGPointMake(x+u,y+v),right=CGPointMake(x-u,y-v);
            if (matchingPaint(stack,left,right,mark->color,mark->area) ||
                matchingPaint(stack,right,left,mark->color,mark->area)) return YES;
        }
        a=b;
    }
    return NO;
}

// A separately authored contour tracing this fill already defines its
// edge. Keep its exact color and width, including the projection's own
// stroke when such a pair is present.
static BOOL hasCanvasOutline(NSArray<NSDictionary *> *points, NSUInteger start, NSUInteger end) {
    NSUInteger n=end-start;
    if (end+n>points.count || [points[end][@"Fill"] boolValue] ||
        points[end][@"Glyph"] || (end+n<points.count && ![points[end+n][@"Move"] boolValue])) return NO;
    for (NSUInteger i=0;i<n;i++) {
        NSDictionary *a=points[start+i], *b=points[end+i];
        if (![a[@"X"] isEqual:b[@"X"]] || ![a[@"Y"] isEqual:b[@"Y"]]) return NO;
    }
    return YES;
}

static void paintCanvasPath(OrbPathStack *stack, NSBezierPath *path,
                            NSColor *ink, BOOL fill, BOOL outlined) {
    // During playback the tip may stop just after a lift.
    if (path.elementCount<2) return;
    // All input contours are linear. Store their actual area, including
    // round joins and caps for open strokes, for the next paint operation.
    CGMutablePathRef outline=CGPathCreateMutable();
    for (NSInteger i=0;i<path.elementCount;i++) {
        NSPoint p;
        NSBezierPathElement kind=[path elementAtIndex:i associatedPoints:&p];
        if (kind==NSBezierPathElementMoveTo) CGPathMoveToPoint(outline,NULL,p.x,p.y);
        if (kind==NSBezierPathElementLineTo) CGPathAddLineToPoint(outline,NULL,p.x,p.y);
    }
    OrbPathPaint *mark=[OrbPathPaint new];
    mark->color=[ink colorWithAlphaComponent:1];
    if (fill) {
        [path closePath];
        CGPathCloseSubpath(outline);
        mark->area=outline;
    } else {
        mark->area=CGPathCreateCopyByStrokingPath(outline,NULL,path.lineWidth,kCGLineCapRound,kCGLineJoinRound,0);
        CGPathRelease(outline);
    }
    mark->bounds=CGPathGetBoundingBox(mark->area);
    CGFloat edge=fill ? MIN(1.25,MIN(mark->bounds.size.width,mark->bounds.size.height)/16) : 1;
    if (fill) [path fill];
    if (!outlined && edge>0 && needsPathEdge(stack,path,mark,edge+(fill?0:path.lineWidth/2))) {
        // Inset fill edges so a flush cover hides the whole silhouette.
        // Open strokes keep their exact central width and original paint.
        CGFloat width=path.lineWidth;
        [NSGraphicsContext saveGraphicsState];
        if (fill) [path addClip];
        [canvasContrast(ink) setStroke];
        path.lineWidth=(fill?0:width)+2*edge;
        [path stroke];
        path.lineWidth=width;
        [NSGraphicsContext restoreGraphicsState];
    }
    if (!fill) [path stroke];
    if (ink.alphaComponent==1) [stack addPaint:mark];
}

@interface OrbCanvasView : OrbInkView
@property(nonatomic,copy) NSArray<NSDictionary *> *strokes;
@property(nonatomic) NSUInteger draws;
@end
@implementation OrbCanvasView
- (BOOL)isFlipped { return YES; }
- (NSPoint)location:(NSDictionary *)p square:(BOOL)square {
    CGFloat w=NSWidth(self.bounds),h=NSHeight(self.bounds);
    CGFloat x=[p[@"X"] doubleValue]/1000,y=[p[@"Y"] doubleValue]/1000;
    if (square) {
        CGFloat side=MIN(w,h);
        return NSMakePoint((w-side)/2+x*side,(h-side)/2+y*side);
    }
    return NSMakePoint(w*x,h*y);
}
- (void)drawRect:(NSRect)dirty {
    NSRectFillUsingOperation(dirty,NSCompositingOperationClear);
    OrbPathStack *stack=[[OrbPathStack alloc] initWithStrokes:self.strokes size:self.bounds.size];
    if (!stack) return;
    for (NSDictionary *stroke in self.strokes) {
        NSArray *points=stroke[@"Points"];
        if (!points.count) continue;
        BOOL square=[stroke[@"Square"] boolValue];
        NSPoint first=[self location:points.firstObject square:square];
        NSColor *color=orbInk(stroke[@"Color"],NSColor.systemBlueColor);
        NSString *tool=stroke[@"Tool"];
        if ([tool isEqual:@"text"]) {
            NSString *text=stroke[@"Text"];
            NSColor *back=canvasContrast(color);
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
        // One logical mark may contain independent colored subpaths. Keep
        // the same width and opacity through preview and final playback.
        NSColor *(^strokeColor)(NSDictionary *)=^NSColor *(NSDictionary *point){
            NSString *key=point[@"Color"];
            NSColor *chosen=key.length ? orbInk(key,color) : color;
            if ([tool isEqual:@"marker"]) chosen=[chosen colorWithAlphaComponent:0.35];
            return chosen;
        };
        NSColor *ink=strokeColor(points.firstObject);
        [ink set];
        if (points.count==1) {
            if (points[0][@"Glyph"]) continue;
            [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(first.x-width/2,first.y-width/2,width,width)] fill];
            continue;
        }
        NSBezierPath *path=[NSBezierPath bezierPath];
        path.lineWidth=width;
        path.lineJoinStyle=NSLineJoinStyleRound;
        path.lineCapStyle=NSLineCapStyleRound;
        // Fill only when the tip closes its contour. Until then show
        // the advancing outline without an implicit closing segment.
        NSUInteger start=0;
        [path moveToPoint:first];
        for (NSUInteger i=1;i<=points.count;i++) {
            if (i<points.count && ![points[i][@"Move"] boolValue]) {
                [path lineToPoint:[self location:points[i] square:square]];
                continue;
            }
            NSString *glyph=points[start][@"Glyph"];
            if (glyph) {
                // A glyph segment is a box, never a diagonal. An unavailable
                // outline must not increment the renderer's completion receipt.
                if (i-start>2) return;
                if (i-start==2 && !paintCanvasGlyph(glyph,[self location:points[start] square:square],
                    [self location:points[i-1] square:square],ink)) return;
            } else if ([points[start][@"Fill"] boolValue] && i-start>=4 &&
                NSEqualPoints([self location:points[start] square:square], [self location:points[i-1] square:square])) {
                paintCanvasPath(stack,path,ink,YES,hasCanvasOutline(points,start,i));
            } else {
                paintCanvasPath(stack,path,ink,NO,NO);
            }
            if (i<points.count) {
                start=i;
                [path removeAllPoints];
                ink=strokeColor(points[i]);
                [ink set];
                [path moveToPoint:[self location:points[i] square:square]];
            }
        }
    }
    self.draws++;
}
@end

static NSArray *canvasStrokes(NSDictionary *scene) {
    NSMutableArray *strokes=[NSMutableArray array];
    if ([scene[@"Marks"] isKindOfClass:NSArray.class]) [strokes addObjectsFromArray:scene[@"Marks"]];
    if ([scene[@"Preview"] isKindOfClass:NSDictionary.class]) [strokes addObject:scene[@"Preview"]];
    return strokes;
}

static NSPanel *newCanvasPanel(NSRect frame) {
    NSPanel *panel=[[OrbCanvasPanel alloc] initWithContentRect:frame
        styleMask:NSWindowStyleMaskBorderless|NSWindowStyleMaskNonactivatingPanel
        backing:NSBackingStoreBuffered defer:NO];
    panel.backgroundColor=NSColor.clearColor;
    panel.opaque=NO;
    panel.hasShadow=NO;
    panel.ignoresMouseEvents=YES;
    panel.hidesOnDeactivate=NO;
    panel.animationBehavior=NSWindowAnimationBehaviorNone;
    panel.level=NSPopUpMenuWindowLevel+1;
    panel.collectionBehavior=NSWindowCollectionBehaviorFullScreenAuxiliary;
    panel.contentView=[[OrbCanvasView alloc] initWithFrame:NSMakeRect(0,0,frame.size.width,frame.size.height)];
    return panel;
}

static BOOL paintCanvas(NSDictionary *d, NSDictionary *surface, CGFloat top) {
    if ([d[@"epoch"] unsignedLongLongValue]!=orb_overlay_revision() || orb_escape_stop()) return NO;
    NSArray *strokes=canvasStrokes(d[@"scene"]);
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
    if (!orbCanvas) orbCanvas=newCanvasPanel(frame);
    [orbCanvas setFrame:frame display:NO];
    OrbCanvasView *view=(OrbCanvasView *)orbCanvas.contentView;
    view.strokes=strokes;
    view.needsDisplay=YES;
    orbMarkOwner=surface;
    [orbCanvas orderFrontRegardless];
    return YES;
}

// Both canvases keep their paths click-through. Only the small close
// button beside the last stroke's starting point accepts mouse events.
static NSRect canvasHandle(NSPanel *panel) {
    OrbCanvasView *v=(OrbCanvasView *)panel.contentView;
    NSDictionary *last=v.strokes.lastObject;
    NSPoint pt=[v location:[last[@"Points"] firstObject] square:[last[@"Square"] boolValue]];
    NSRect area=panel.screen.visibleFrame;
    CGFloat x=MIN(NSMaxX(area)-10,MAX(NSMinX(area)+10,NSMinX(panel.frame)+pt.x));
    CGFloat y=MIN(NSMaxY(area)-10,MAX(NSMinY(area)+10,NSMaxY(panel.frame)-pt.y));
    return NSMakeRect(x-10,y-10,20,20);
}

static NSPanel *showDismiss(NSPanel *panel, NSPanel *mark, NSRect hit) {
    if (!panel) {
        panel=[[NSPanel alloc] initWithContentRect:NSMakeRect(0,0,22,22)
            styleMask:NSWindowStyleMaskBorderless|NSWindowStyleMaskNonactivatingPanel
            backing:NSBackingStoreBuffered defer:NO];
        panel.level=NSPopUpMenuWindowLevel+2;
        panel.opaque=NO;
        panel.backgroundColor=NSColor.clearColor;
        panel.hidesOnDeactivate=NO;
        NSButton *close=[NSButton buttonWithTitle:@"×" target:nil action:@selector(dismissMark:)];
        close.bezelStyle=NSBezelStyleCircular;
        close.font=[NSFont systemFontOfSize:14 weight:NSFontWeightSemibold];
        panel.contentView=close;
    }
    panel.collectionBehavior=mark.collectionBehavior;
    ((NSButton *)panel.contentView).target=mark.contentView;
    NSRect area=mark.screen.visibleFrame;
    [panel setFrameOrigin:NSMakePoint(MAX(NSMinX(area), NSMinX(hit)-11),
        MIN(NSMaxY(area)-22, NSMaxY(hit)-11))];
    [panel orderFrontRegardless];
    return panel;
}

static void refreshMarks(void) {
    if (![frontMarkSurface() isEqual:orbMarkOwner]) {
        orb_invalidate_ink();
        return;
    }
    NSPoint mouse=NSEvent.mouseLocation;
    if (orbDismissPanel.isVisible && NSPointInRect(mouse,orbDismissPanel.frame)) return;
    NSArray *panels=orbMarks ?: @[];
    if (orbCanvas) panels=[panels arrayByAddingObject:orbCanvas];
    for (NSPanel *mark in panels.reverseObjectEnumerator) {
        NSRect hit=mark==orbCanvas ? canvasHandle(mark) : mark.frame;
        if (!NSPointInRect(mouse,NSInsetRect(hit,-4,-4))) continue;
        orbDismissPanel=showDismiss(orbDismissPanel,mark,hit);
        return;
    }
    [orbDismissPanel orderOut:nil];
}

static void refreshDisplayHandle(void) {
    if (!displayCanvas) return;
    NSPoint mouse=NSEvent.mouseLocation;
    if (displayDismiss.isVisible && NSPointInRect(mouse,displayDismiss.frame)) return;
    NSRect hit=canvasHandle(displayCanvas);
    if (NSPointInRect(mouse,NSInsetRect(hit,-4,-4))) {
        displayDismiss=showDismiss(displayDismiss,displayCanvas,hit);
    } else {
        [displayDismiss orderOut:nil];
        displayDismiss=nil;
    }
}

// Spoken language can differ from the macOS locale. Reading bundle
// metadata never loads the application's executable code.
static NSArray *bundleNames(NSBundle *bundle) {
    NSMutableSet *names = [NSMutableSet set];
    for (NSString *locale in @[@"Base", @"en", @"zh-Hans"]) {
        NSDictionary *info = bundle.infoDictionary;
        if (![locale isEqualToString:@"Base"]) {
            NSURL *url = [bundle URLForResource:@"InfoPlist" withExtension:@"strings"
                                  subdirectory:nil localization:locale];
            NSData *data = url ? [NSData dataWithContentsOfURL:url] : nil;
            if (!data || data.length > 256*1024) continue;
            id decoded = [NSPropertyListSerialization propertyListWithData:data options:0 format:nil error:nil];
            if (![decoded isKindOfClass:NSDictionary.class]) continue;
            info = decoded;
        }
        for (NSString *key in @[@"CFBundleName", @"CFBundleDisplayName"]) {
            NSString *name = text(info[key]);
            if (name.length && name.length <= 100) [names addObject:name];
        }
    }
    return names.allObjects;
}

static NSArray *displayAppNames(pid_t pid) {
    NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
    NSBundle *bundle = app.bundleURL ? [NSBundle bundleWithURL:app.bundleURL] : nil;
    NSArray *names = bundle ? bundleNames(bundle) : @[];
    return app.localizedName.length ? [names arrayByAddingObject:app.localizedName] : names;
}

// Use the same declared names for passive window matching and app lookup.
// Only an exact, unique match in an application directory is eligible.
char *orb_resolve_app(const char *raw) {
    @autoreleasepool {
        NSString *query = [NSString stringWithUTF8String:raw];
        NSRunningApplication *front = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (!query.length) return NULL;
        NSFileManager *fm = NSFileManager.defaultManager;
        NSDictionary *match = nil;
        for (NSString *root in @[@"/System/Applications", @"/System/Applications/Utilities",
                                 @"/Applications", @"/Applications/Utilities",
                                 [NSHomeDirectory() stringByAppendingPathComponent:@"Applications"]]) {
            for (NSString *file in [fm contentsOfDirectoryAtPath:root error:nil]) {
                if (![file.pathExtension.lowercaseString isEqualToString:@"app"] || [file hasPrefix:@"."]) continue;
                @autoreleasepool {
                    NSString *path = [root stringByAppendingPathComponent:file];
                    NSBundle *bundle = [NSBundle bundleWithPath:path];
                    if (!bundle.bundleIdentifier.length || [bundle.bundleIdentifier isEqual:NSBundle.mainBundle.bundleIdentifier] ||
                        ![bundle.infoDictionary[@"CFBundlePackageType"] isEqual:@"APPL"]) continue;
                    NSString *name = file.stringByDeletingPathExtension;
                    // Some macOS builds keep system localizations outside the app
                    // bundle. A Chinese voice session can run on an English Mac.
                    BOOL found = [name caseInsensitiveCompare:query] == NSOrderedSame ||
                        [[fm displayNameAtPath:path] caseInsensitiveCompare:query] == NSOrderedSame ||
                        ([bundle.bundleIdentifier isEqualToString:@"com.apple.systempreferences"] &&
                         [query isEqualToString:@"系统设置"]);
                    if (!found) {
                        for (NSString *alias in bundleNames(bundle)) {
                            if ([alias caseInsensitiveCompare:query] == NSOrderedSame) { found = YES; break; }
                        }
                    }
                    if (!found) continue;
                    if (match) return NULL;
                    match = @{@"Name":name, @"Bundle":bundle.bundleIdentifier,
                              @"Path":path.stringByResolvingSymlinksInPath, @"Front":@(front.processIdentifier)};
                }
            }
        }
        if (!match) return NULL;
        NSData *data = [NSJSONSerialization dataWithJSONObject:match options:0 error:nil];
        return data ? strdup([[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding].UTF8String) : NULL;
    }
}

// Adapt Arion's IME openApp: NSWorkspace launch. Orb binds dispatch to
// the reviewed bundle and checks foreground identity separately.
int orb_open_app(const char *path, const char *identifier, int front, unsigned long long expected, uintptr_t call) {
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path] isDirectory:YES];
        NSWorkspaceOpenConfiguration *config = [NSWorkspaceOpenConfiguration configuration];
        config.activates = YES;
        if (![[NSBundle bundleWithURL:url].bundleIdentifier isEqualToString:[NSString stringWithUTF8String:identifier]] ||
            NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier != front ||
            !AXIsProcessTrusted() || !CGPreflightScreenCaptureAccess() || interrupted(call,expected)) return 0;
        [NSWorkspace.sharedWorkspace openApplicationAtURL:url configuration:config completionHandler:nil];
        return 1;
    }
}

int orb_app_frontmost(const char *path, const char *identifier) {
    @autoreleasepool {
        NSRunningApplication *app = NSWorkspace.sharedWorkspace.frontmostApplication;
        return [app.bundleIdentifier isEqualToString:[NSString stringWithUTF8String:identifier]] &&
            [app.bundleURL.path.stringByResolvingSymlinksInPath isEqualToString:[NSString stringWithUTF8String:path]];
    }
}

// A caption needs only Orb's own rectangles to reject transcript echoes.
// Named windows need front-to-back geometry to rule out covered targets.
char *orb_display_surfaces(int named) {
    @autoreleasepool {
        NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
            kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID));
        if (!windows) return NULL;
        NSMutableArray *out = [NSMutableArray array];
        NSMutableDictionary *apps = [NSMutableDictionary dictionary];
        for (NSDictionary *w in windows) {
            pid_t pid = [w[(id)kCGWindowOwnerPID] intValue];
            BOOL own = pid == getpid();
            if (!named && !own) continue;
            if ((!own && [w[(id)kCGWindowLayer] intValue] != 0) || [w[(id)kCGWindowAlpha] doubleValue] <= 0) continue;
            CGRect r;
            if (!CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)w[(id)kCGWindowBounds], &r)
                || CGRectIsEmpty(r) || !CGRectIntersectsRect(r,CGDisplayBounds(CGMainDisplayID()))) continue;
            if (own && [w[(id)kCGWindowLayer] intValue] == NSPopUpMenuWindowLevel+1 &&
                CGRectEqualToRect(r, CGDisplayBounds(CGMainDisplayID()))) continue;
            if (!own && !apps[@(pid)]) apps[@(pid)] = displayAppNames(pid);
            NSArray *names = own ? @[] : [apps[@(pid)] arrayByAddingObject:text(w[(id)kCGWindowOwnerName])];
            [out addObject:@{@"ID":w[(id)kCGWindowNumber] ?: @0, @"Own":@(own),
                @"Names":names, @"Title":own ? @"" : text(w[(id)kCGWindowName]), @"X":@(lround(r.origin.x)), @"Y":@(lround(r.origin.y)),
                @"W":@(lround(r.size.width)), @"H":@(lround(r.size.height))}];
        }
        NSData *data = [NSJSONSerialization dataWithJSONObject:out options:0 error:NULL];
        return data ? strndup(data.bytes,data.length) : NULL;
    }
}

orb_display orb_canvas_display(void) {
    CGDirectDisplayID display=CGMainDisplayID();
    CGRect bounds=CGDisplayBounds(display);
    if (!display || !CGDisplayIsActive(display) || CGRectIsEmpty(bounds) || display!=CGMainDisplayID())
        return (orb_display){0};
    return (orb_display){display,lround(bounds.origin.x),lround(bounds.origin.y),
                         lround(bounds.size.width),lround(bounds.size.height)};
}

unsigned long long orb_display_ink_revision(void) {
    return atomic_load(&displayRevision);
}

// MyGo's floating panel normally sits below the click-through canvas.
// Keep the pill readable above both ink and the small dismiss button.
// Changing its level neither shows it nor makes it the key window.
static void raiseDisplayPill(void) {
    pillLevel=displayPill.level;
    displayPill.level=MAX(pillLevel, NSPopUpMenuWindowLevel+3);
}

void orb_register_display_pill(uintptr_t handle) {
    NSWindow *pill=(__bridge NSWindow *)(void *)handle;
    void (^bind)(void)=^{
        if (displayPill==pill) return;
        if (displayCanvas) displayPill.level=pillLevel;
        displayPill=pill;
        if (displayCanvas) raiseDisplayPill();
    };
    if (NSThread.isMainThread) bind();
    else dispatch_sync(dispatch_get_main_queue(),bind);
}

static void removeDisplayCanvas(void) {
    [displayHover invalidate];
    displayHover=nil;
    if (displayChange) [NSNotificationCenter.defaultCenter removeObserver:displayChange];
    displayChange=nil;
    [displayDismiss orderOut:nil];
    displayDismiss=nil;
    [displayCanvas orderOut:nil];
    if (displayCanvas) displayPill.level=pillLevel;
    displayCanvas=nil;
}

void orb_clear_display_ink(void) {
    @autoreleasepool {
        // Publish the next revision in the same main-queue operation as the
        // dismissal, so a newer submission cannot race an older removal.
        void (^clear)(void)=^{
            atomic_fetch_add(&displayRevision,1);
            if (NSApp) removeDisplayCanvas();
        };
        if (!NSApp || NSThread.isMainThread) clear();
        else dispatch_sync(dispatch_get_main_queue(),clear);
    }
}

static BOOL displayCurrent(orb_display expected, unsigned long long epoch, uintptr_t call) {
    orb_display d=orb_canvas_display();
    return d.display && d.display==expected.display && d.x==expected.x && d.y==expected.y &&
        d.width==expected.width && d.height==expected.height &&
        epoch==orb_display_ink_revision() && !orb_escape_stop() && !orb_dispatch_cancelled(call);
}

// AppKit also reports screen parameter changes when Orb's full-screen
// window switches Spaces. Only changes to the displays and their coordinate
// systems invalidate display ink. The Dock and menu bar affect visibleFrame.
static NSDictionary *canvasDisplayLayout(void) {
    CGDirectDisplayID primary=CGMainDisplayID();
    NSMutableDictionary *layout=[NSMutableDictionary dictionary];
    for (NSScreen *screen in NSScreen.screens) {
        NSNumber *number=screen.deviceDescription[@"NSScreenNumber"];
        if (!number) return nil;
        CGDirectDisplayID display=number.unsignedIntValue;
        layout[number]=@[@(display==primary), [NSValue valueWithRect:screen.frame],
                         @(screen.backingScaleFactor), @(CGDisplayRotation(display))];
    }
    return layout[@(primary)] ? layout : nil;
}

static void installDisplayCanvas(NSRect frame) {
    displayCanvas=newCanvasPanel(frame);
    raiseDisplayPill();
    // Port Arion's macOS overlay policy to a fresh, nonactivating NSPanel.
    // Its Space and Stage Manager membership is independent of the target app.
    NSWindowCollectionBehavior policy=NSWindowCollectionBehaviorCanJoinAllSpaces |
        NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorTransient |
        NSWindowCollectionBehaviorIgnoresCycle;
    if (@available(macOS 13.0,*)) policy|=NSWindowCollectionBehaviorCanJoinAllApplications;
    displayCanvas.collectionBehavior=policy;
    NSDictionary *layout=canvasDisplayLayout();
    __weak NSPanel *installed=displayCanvas;
    displayChange=[NSNotificationCenter.defaultCenter addObserverForName:NSApplicationDidChangeScreenParametersNotification
        object:nil queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *note){
            if (displayCanvas && displayCanvas==installed && ![layout isEqual:canvasDisplayLayout()])
                orb_clear_display_ink();
        }];
    displayHover=[NSTimer scheduledTimerWithTimeInterval:0.1 repeats:YES
        block:^(NSTimer *timer){refreshDisplayHandle();}];
}

// No Accessibility read, foreground owner or screenshot enters this path.
// AppKit drawing completion is a local renderer receipt, not a pixel capture.
int orb_paint_display(orb_display expected, const char *raw, unsigned long long epoch, uintptr_t call) {
    @autoreleasepool {
        if (!NSApp || !displayCurrent(expected,epoch,call)) return 0;
        NSDictionary *scene=[NSJSONSerialization JSONObjectWithData:[NSData dataWithBytes:raw length:strlen(raw)] options:0 error:nil];
        if (!scene) return 0;
        NSArray *strokes=canvasStrokes(scene);
        __block int ok=0;
        void (^draw)(void)=^{
            if (!displayCurrent(expected,epoch,call)) return;
            if (!strokes.count) {
                removeDisplayCanvas();
                ok=1;
                return;
            }
            // NSScreen.mainScreen follows keyboard focus, even on secondary
            // displays. Match the physical ID and use the complete AppKit frame.
            NSScreen *screen=nil;
            for (NSScreen *candidate in NSScreen.screens) {
                if ([candidate.deviceDescription[@"NSScreenNumber"] unsignedIntValue]==expected.display) {
                    screen=candidate;
                    break;
                }
            }
            if (!screen || NSWidth(screen.frame)!=expected.width || NSHeight(screen.frame)!=expected.height) return;
            if (!displayCanvas) installDisplayCanvas(screen.frame);
            NSPanel *panel=displayCanvas;
            OrbCanvasView *view=(OrbCanvasView *)panel.contentView;
            NSArray *prior=view.strokes;
            NSUInteger draws=view.draws;
            [displayDismiss orderOut:nil];
            [panel setFrame:screen.frame display:NO];
            view.strokes=strokes;
            [panel orderFrontRegardless];
            // A newly ordered layer-backed view can defer drawRect until
            // the next transaction. Complete the pass before checking its receipt.
            [view layoutSubtreeIfNeeded];
            view.needsDisplay=YES;
            [panel displayIfNeeded];
            [view.layer displayIfNeeded];
            if (displayCanvas!=panel) return;
            if (view.draws!=draws && panel.isVisible && !panel.isKeyWindow &&
                NSEqualRects(panel.frame,screen.frame) && displayCurrent(expected,epoch,call)) {
                ok=1;
            } else if (prior.count && epoch==orb_display_ink_revision()) {
                view.strokes=prior;
                view.needsDisplay=YES;
            } else {
                removeDisplayCanvas();
            }
        };
        if (NSThread.isMainThread) draw(); else dispatch_sync(dispatch_get_main_queue(),draw);
        return ok;
    }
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
