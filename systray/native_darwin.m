//go:build darwin && cgo && !ios && !onix_drm

#import <AppKit/AppKit.h>
#include "native.h"

@interface OnixTrayTarget : NSObject
@property(nonatomic, assign) int selected;
@end

@implementation OnixTrayTarget
- (void)choose:(NSMenuItem *)sender {
    self.selected = (int)sender.tag;
    onix_tray_wake(NULL);
}
@end

struct OnixTray {
    NSStatusItem *item;
    OnixTrayTarget *target;
};

OnixTray *onix_tray_open(const char *title, const uint8_t *rgba, int width, int height, int templateIcon) {
    if (![NSThread isMainThread]) return NULL;
    @autoreleasepool {
        if (NSApp == nil) {
            [NSApplication sharedApplication];
            [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
            [NSApp finishLaunching];
        }
        OnixTray *tray = calloc(1, sizeof(*tray));
        if (!tray) return NULL;
        tray->item = [[[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength] retain];
        tray->target = [[OnixTrayTarget alloc] init];
        tray->item.button.toolTip = [NSString stringWithUTF8String:title];
        if (!onix_tray_icon(tray, rgba, width, height, templateIcon)) {
            onix_tray_close(tray);
            return NULL;
        }
        return tray;
    }
}

int onix_tray_icon(OnixTray *tray, const uint8_t *rgba, int width, int height, int templateIcon) {
    @autoreleasepool {
        NSStatusBarButton *button = tray->item.button;
        if (rgba) {
            NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                pixelsWide:width pixelsHigh:height bitsPerSample:8 samplesPerPixel:4
                hasAlpha:YES isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace
                bytesPerRow:width*4 bitsPerPixel:32];
            if (!rep) return 0;
            memcpy(rep.bitmapData, rgba, (size_t)width*height*4);
            NSImage *icon = [[NSImage alloc] initWithSize:NSMakeSize(18, 18)];
            [icon addRepresentation:rep];
            [icon setTemplate:templateIcon != 0];
            button.title = @"";
            button.image = icon;
            [icon release];
            [rep release];
        } else {
            button.image = nil;
            button.title = button.toolTip;
        }
        return 1;
    }
}

void onix_tray_close(OnixTray *tray) {
    @autoreleasepool {
        [[NSStatusBar systemStatusBar] removeStatusItem:tray->item];
        [tray->item release];
        [tray->target release];
        free(tray);
    }
}

void onix_tray_wake(OnixTray *tray) {
    @autoreleasepool {
        NSEvent *event = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
            location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0 context:nil
            subtype:0 data1:0 data2:0];
        [NSApp postEvent:event atStart:NO];
    }
}

int onix_tray_next(OnixTray *tray, int wait) {
    if (wait && !tray->target.selected) {
        @autoreleasepool {
            NSEvent *event = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:[NSDate distantFuture]
                inMode:NSDefaultRunLoopMode dequeue:YES];
            if (event) [NSApp sendEvent:event];
            [NSApp updateWindows];
        }
    }
    int id = tray->target.selected;
    tray->target.selected = 0;
    return id;
}

OnixMenu onix_menu_create(void) {
    @autoreleasepool {
        NSMenu *menu = [[NSMenu alloc] initWithTitle:@""];
        menu.autoenablesItems = NO;
        return menu;
    }
}

void onix_menu_destroy(OnixMenu menu) {
    @autoreleasepool {
        [(NSMenu *)menu release];
    }
}

int onix_menu_append(OnixTray *tray, OnixMenu menu, int id, const char *label, int disabled, int checked, OnixMenu submenu) {
    @autoreleasepool {
        if (!label) {
            [(NSMenu *)menu addItem:[NSMenuItem separatorItem]];
            return 1;
        }
        NSString *title = [NSString stringWithUTF8String:label];
        if (!title) return 0;
        NSMenuItem *item = [(NSMenu *)menu addItemWithTitle:title action:@selector(choose:) keyEquivalent:@""];
        item.tag = id;
        item.target = tray->target;
        item.enabled = !disabled;
        item.state = checked ? NSControlStateValueOn : NSControlStateValueOff;
        if (submenu) {
            [(NSMenu *)submenu setTitle:title];
            item.submenu = (NSMenu *)submenu;
            onix_menu_destroy(submenu);
        }
        return 1;
    }
}

void onix_tray_menu(OnixTray *tray, OnixMenu menu) {
    @autoreleasepool {
        tray->item.menu = (NSMenu *)menu;
        onix_menu_destroy(menu);
    }
}
