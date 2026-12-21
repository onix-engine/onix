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

// Store a compact snapshot of the menu. Only materialize the NSMenuItems
// for a submenu while AppKit needs to display it.
@class OnixMenuModel;
typedef struct {
    NSString *title;
    OnixMenuModel *submenu;
    int tag;
    BOOL disabled, checked;
} OnixMenuRow;

@interface OnixMenuModel : NSObject <NSMenuDelegate> {
@public
    NSMutableData *rows;
    OnixTrayTarget *target;
}
- (NSMenu *)menuWithTitle:(NSString *)title;
@end

@implementation OnixMenuModel
- (instancetype)init {
    if ((self = [super init])) rows = [[NSMutableData alloc] init];
    return self;
}

- (void)dealloc {
    const OnixMenuRow *entries = rows.bytes;
    for (NSUInteger i = 0; i < rows.length / sizeof(*entries); i++) {
        [entries[i].title release];
        [entries[i].submenu release];
    }
    [rows release];
    [super dealloc];
}

- (NSMenu *)menuWithTitle:(NSString *)title {
    NSMenu *menu = [[[NSMenu alloc] initWithTitle:title] autorelease];
    menu.autoenablesItems = NO;
    menu.delegate = self;
    return menu;
}

- (void)menuNeedsUpdate:(NSMenu *)menu {
    [NSObject cancelPreviousPerformRequestsWithTarget:self selector:@selector(clearMenu:) object:menu];
    if (menu.numberOfItems) return;
    const OnixMenuRow *entries = rows.bytes;
    for (NSUInteger i = 0; i < rows.length / sizeof(*entries); i++) {
        const OnixMenuRow *row = &entries[i];
        if (!row->title) {
            [menu addItem:[NSMenuItem separatorItem]];
            continue;
        }
        NSMenuItem *item = [menu addItemWithTitle:row->title action:@selector(choose:) keyEquivalent:@""];
        item.tag = row->tag;
        item.target = target;
        item.enabled = !row->disabled;
        item.state = row->checked ? NSControlStateValueOn : NSControlStateValueOff;
        if (row->submenu) item.submenu = [row->submenu menuWithTitle:row->title];
    }
}

- (void)menuDidClose:(NSMenu *)menu {
    // AppKit forbids structural changes inside menuDidClose. The default
    // run-loop mode resumes after tracking and action dispatch have ended.
    [self performSelector:@selector(clearMenu:) withObject:menu afterDelay:0];
}

- (void)clearMenu:(NSMenu *)menu {
    @autoreleasepool {
        [menu removeAllItems];
    }
}
@end

struct OnixTray {
    NSStatusItem *item;
    OnixTrayTarget *target;
    OnixMenuModel *model;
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
        [tray->model release];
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
        return [[OnixMenuModel alloc] init];
    }
}

void onix_menu_destroy(OnixMenu menu) {
    @autoreleasepool {
        [(OnixMenuModel *)menu release];
    }
}

int onix_menu_append(OnixTray *tray, OnixMenu menu, int id, const char *label, int disabled, int checked, OnixMenu submenu) {
    @autoreleasepool {
        OnixMenuModel *model = (OnixMenuModel *)menu;
        NSString *title = label ? [[NSString alloc] initWithUTF8String:label] : nil;
        if (label && !title) return 0;
        // The parent takes ownership of the child on success.
        OnixMenuRow row = {title, (OnixMenuModel *)submenu, id, disabled != 0, checked != 0};
        model->target = tray->target;
        [model->rows appendBytes:&row length:sizeof(row)];
        return 1;
    }
}

void onix_tray_menu(OnixTray *tray, OnixMenu menu) {
    @autoreleasepool {
        OnixMenuModel *model = (OnixMenuModel *)menu;
        // Keep the top-level status menu ready for the first click.
        NSMenu *root = [model menuWithTitle:@""];
        [model menuNeedsUpdate:root];
        root.delegate = nil;
        tray->item.menu = root;
        [tray->model release];
        tray->model = model;
    }
}
