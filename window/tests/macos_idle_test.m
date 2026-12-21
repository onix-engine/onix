#include "../macos_native.h"

#import <AppKit/AppKit.h>
#import <objc/runtime.h>
#include <assert.h>
#include <stdatomic.h>
#include <string.h>

static int dispatched;
static atomic_bool woke;
static NSUInteger mouse_buttons;
static NSEvent *drag_event;

static NSUInteger pressed_mouse_buttons(id object, SEL selector) {
    (void)object;
    (void)selector;
    return mouse_buttons;
}

static void perform_window_drag(id object, SEL selector, NSEvent *event) {
    (void)object;
    (void)selector;
    drag_event = event;
}

@interface OnixIdleTestApplication : NSApplication
@end

@implementation OnixIdleTestApplication
- (void)sendEvent:(NSEvent *)event {
    if (event.type == NSEventTypeApplicationDefined && event.subtype == 73) {
        dispatched++;
    } else {
        [super sendEvent:event];
    }
}
@end

static int drain(OnixMacWindow *state) {
    OnixMacEvent event;
    int redraws = 0;
    while (onix_macos_pop_event(state, &event)) {
        if (event.kind == ONIX_MAC_EVENT_REDRAW) redraws++;
        onix_macos_release_event(&event);
    }
    return redraws;
}

static void test_dispatch(OnixMacWindow *state) {
    NSEvent *event = [NSEvent otherEventWithType:NSEventTypeApplicationDefined
        location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0
        context:nil subtype:73 data1:0 data2:0];
    [NSApp postEvent:event atStart:YES];
    onix_macos_wait(state, 1000);
    assert(dispatched == 1); // The wait must dispatch, not just peek.
    onix_macos_poll(state);
    assert(dispatched == 1); // Polling must not dispatch the same event twice.
}

static void test_wake(OnixMacWindow *state) {
    for (int i = 0; i < 8; i++) {
        onix_macos_poll(state);
        drain(state);
        atomic_store(&woke, false);
        dispatch_group_t group = dispatch_group_create();
        dispatch_group_async(group, dispatch_get_global_queue(QOS_CLASS_DEFAULT, 0), ^{
            [NSThread sleepForTimeInterval:0.02];
            atomic_store(&woke, true);
            onix_macos_wake();
        });
        while (!atomic_load(&woke)) {
            onix_macos_wait(state, -1);
            onix_macos_poll(state);
            drain(state);
        }
        dispatch_group_wait(group, DISPATCH_TIME_FOREVER);
        dispatch_release(group);
    }
}

static void test_callback(OnixMacWindow *state, NSWindow *window) {
    __block BOOL exposed = NO;
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 20 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
        // A run-loop callback can enqueue Onix work without producing an NSEvent.
        [window.delegate windowDidExpose:[NSNotification notificationWithName:NSWindowDidExposeNotification object:window]];
        exposed = YES;
    });
    int redraws = 0;
    while (!exposed) {
        onix_macos_wait(state, -1);
        redraws += drain(state);
    }
    assert(redraws > 0);
    [window.delegate windowDidBecomeKey:[NSNotification notificationWithName:NSWindowDidBecomeKeyNotification object:window]];
    assert(drain(state) > 0);
    [window.delegate windowDidDeminiaturize:[NSNotification notificationWithName:NSWindowDidDeminiaturizeNotification object:window]];
    assert(drain(state) > 0);
    [NSApp.delegate applicationDidBecomeActive:[NSNotification notificationWithName:NSApplicationDidBecomeActiveNotification object:NSApp]];
    assert(drain(state) > 0);
}

static void test_reopen(OnixMacWindow *state, NSWindow *window) {
    assert([NSApp.delegate respondsToSelector:@selector(applicationShouldHandleReopen:hasVisibleWindows:)]);
    [window orderOut:nil];
    onix_macos_poll(state);
    drain(state);
    assert(!window.isVisible);
    [NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:NO];
    assert(window.isVisible);
    assert(drain(state) > 0);

    [window miniaturize:nil];
    onix_macos_poll(state);
    drain(state);
    assert(window.isMiniaturized);
    // AppKit reports miniaturized windows as visible to the reopen delegate.
    [NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:YES];
    assert(!window.isMiniaturized);
    assert(window.isVisible);
    assert(drain(state) > 0);
}

static void test_drag(OnixMacWindow *state, NSWindow *window) {
    Method buttons = class_getClassMethod([NSEvent class], @selector(pressedMouseButtons));
    Method drag = class_getInstanceMethod([NSWindow class], @selector(performWindowDragWithEvent:));
    IMP original_buttons = method_setImplementation(buttons, (IMP)pressed_mouse_buttons);
    IMP original_drag = method_setImplementation(drag, (IMP)perform_window_drag);
    OnixMacEvent events[2];
    // Queue two different presses, then let their autorelease pool expire before
    // dispatching either, just as the Go event batch does after native polling.
    @autoreleasepool {
        for (int i = 0; i < 2; i++) {
            NSEvent *press = [NSEvent mouseEventWithType:NSEventTypeLeftMouseDown
                location:NSMakePoint(100 + i * 80, 220) modifierFlags:0 timestamp:i + 1
                windowNumber:window.windowNumber context:nil eventNumber:i + 1 clickCount:1 pressure:1];
            [window.contentView mouseDown:press];
        }
    }
    for (int i = 0; i < 2; i++) {
        assert(onix_macos_pop_event(state, &events[i]));
        assert(events[i].kind == ONIX_MAC_EVENT_MOUSE_DOWN);
    }
    mouse_buttons = 1;
    for (int i = 0; i < 2; i++) {
        drag_event = nil;
        onix_macos_start_drag(state, &events[i]);
        assert(drag_event == events[i].mouse_down);
        assert(drag_event.eventNumber == i + 1);
        assert(drag_event.locationInWindow.x == 100 + i * 80);
    }
    // A completed click must not initiate a late drag from an old position.
    mouse_buttons = 0;
    drag_event = nil;
    onix_macos_start_drag(state, &events[0]);
    assert(drag_event == nil);
    mouse_buttons = 1;
    onix_macos_start_drag(state, NULL);
    assert(drag_event == nil);
    for (int i = 0; i < 2; i++) {
        onix_macos_release_event(&events[i]);
        assert(events[i].mouse_down == NULL);
        onix_macos_start_drag(state, &events[i]);
        assert(drag_event == nil);
        onix_macos_release_event(&events[i]);
    }
    method_setImplementation(buttons, original_buttons);
    method_setImplementation(drag, original_drag);
}

static void test_keys(OnixMacWindow *state, NSWindow *window, BOOL wait) {
    NSEventModifierFlags modifiers[] = {
        NSEventModifierFlagCommand,
        NSEventModifierFlagCommand | NSEventModifierFlagShift,
        NSEventModifierFlagControl,
        0,
    };
    for (size_t i = 0; i < sizeof(modifiers) / sizeof(modifiers[0]); i++) {
        // Releasing V before Command must allow the next Cmd+V to press V again.
        for (int repeat = 0; repeat < 2; repeat++) {
            for (int release = 0; release < 2; release++) {
                NSEvent *key = [NSEvent keyEventWithType:release ? NSEventTypeKeyUp : NSEventTypeKeyDown
                    location:NSZeroPoint modifierFlags:modifiers[i] timestamp:0
                    windowNumber:window.windowNumber context:nil characters:@"v"
                    charactersIgnoringModifiers:@"v" isARepeat:NO keyCode:9];
                [NSApp postEvent:key atStart:YES];
                int received = 0;
                NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:1];
                do {
                    if (wait) onix_macos_wait(state, 10);
                    else onix_macos_poll(state);
                    OnixMacEvent event;
                    while (onix_macos_pop_event(state, &event)) {
                        if (event.kind == ONIX_MAC_EVENT_KEY_DOWN || event.kind == ONIX_MAC_EVENT_KEY_UP) {
                            if (event.arg0 >= 340 && event.arg0 <= 347) continue;
                            assert(event.kind == (release ? ONIX_MAC_EVENT_KEY_UP : ONIX_MAC_EVENT_KEY_DOWN));
                            assert(event.arg0 == 86); // V
                            received++;
                        }
                        onix_macos_release_event(&event);
                    }
                } while (received == 0 && [deadline timeIntervalSinceNow] > 0);
                assert(received == 1);
                // The other pump must not deliver the same event again.
                onix_macos_poll(state);
                OnixMacEvent event;
                while (onix_macos_pop_event(state, &event)) {
                    assert(event.kind != ONIX_MAC_EVENT_KEY_DOWN && event.kind != ONIX_MAC_EVENT_KEY_UP);
                    onix_macos_release_event(&event);
                }
            }
        }
    }
}

static void drain_keyboard(OnixMacWindow *state, unsigned char *held) {
    OnixMacEvent event;
    while (onix_macos_pop_event(state, &event)) {
        if ((event.kind == ONIX_MAC_EVENT_KEY_DOWN || event.kind == ONIX_MAC_EVENT_KEY_UP) && event.arg0 > 0 && event.arg0 <= 348) {
            held[event.arg0] = event.kind == ONIX_MAC_EVENT_KEY_DOWN;
        }
        onix_macos_release_event(&event);
    }
}

static void send_keyboard(NSWindow *window, NSEventType type, unsigned short code, NSEventModifierFlags flags) {
    NSEvent *event = [NSEvent keyEventWithType:type location:NSZeroPoint modifierFlags:flags timestamp:0
        windowNumber:window.windowNumber context:nil characters:@"" charactersIgnoringModifiers:@"" isARepeat:NO keyCode:code];
    if (type == NSEventTypeFlagsChanged) [window.contentView flagsChanged:event];
    else if (type == NSEventTypeKeyDown) [window.contentView keyDown:event];
    else [window.contentView keyUp:event];
}

static void test_keyboard_lifecycle(OnixMacWindow *state, NSWindow *window) {
    unsigned char held[349] = {0};
    NSEventModifierFlags chord = NSEventModifierFlagCommand | NSEventModifierFlagShift;
    send_keyboard(window, NSEventTypeFlagsChanged, 55, NSEventModifierFlagCommand);
    send_keyboard(window, NSEventTypeFlagsChanged, 56, chord);
    send_keyboard(window, NSEventTypeKeyDown, 4, chord); // H
    drain_keyboard(state, held);
    assert(held[340] && held[343] && held['H']);
    [window.delegate windowDidResignKey:[NSNotification notificationWithName:NSWindowDidResignKeyNotification object:window]];
    drain_keyboard(state, held);
    for (int key = 1; key <= 348; key++) assert(!held[key]);

    // Missing flagsChanged releases cannot turn plain ch into Cmd+Shift+H.
    send_keyboard(window, NSEventTypeFlagsChanged, 55, NSEventModifierFlagCommand);
    send_keyboard(window, NSEventTypeFlagsChanged, 56, chord);
    send_keyboard(window, NSEventTypeKeyDown, 8, 0); // C
    send_keyboard(window, NSEventTypeKeyUp, 8, 0);
    send_keyboard(window, NSEventTypeKeyDown, 4, 0);
    drain_keyboard(state, held);
    assert(held['H']);
    for (int key = 340; key <= 347; key++) assert(!held[key]);
    send_keyboard(window, NSEventTypeKeyUp, 4, 0);

    // Releasing one Shift while the other stays down preserves only that side.
    send_keyboard(window, NSEventTypeFlagsChanged, 56, NSEventModifierFlagShift);
    send_keyboard(window, NSEventTypeFlagsChanged, 60, NSEventModifierFlagShift);
    send_keyboard(window, NSEventTypeFlagsChanged, 56, NSEventModifierFlagShift);
    drain_keyboard(state, held);
    assert(!held[340] && held[344]);
    send_keyboard(window, NSEventTypeFlagsChanged, 60, 0);
    drain_keyboard(state, held);
    for (int key = 1; key <= 348; key++) assert(!held[key]);
}

static void test_text_input(OnixMacWindow *state, NSWindow *window) {
    NSView<NSTextInputClient> *view = (NSView<NSTextInputClient> *)window.contentView;
    NSRange range = NSMakeRange(0, 0);
    assert(window.firstResponder == view && view.inputContext == nil);
    assert(NSTextInputContext.currentInputContext.client != view);
    assert(NSEqualRects([view firstRectForCharacterRange:range actualRange:&range], NSZeroRect));
    assert(range.location == NSNotFound);

    onix_macos_set_text_input_config(state, 1, 1, 0, 0, 0, 0, 0, 0);
    assert(NSTextInputContext.currentInputContext.client == view);
    assert(NSEqualRects([view firstRectForCharacterRange:NSMakeRange(0, 0) actualRange:&range], NSZeroRect));
    assert(range.location == NSNotFound);

    NSRange noReplacement = NSMakeRange(NSNotFound, 0);
    [view setMarkedText:@"ni" selectedRange:NSMakeRange(2, 0) replacementRange:noReplacement];
    onix_macos_set_text_input_config(state, 1, 1, 0, 0, 72, 48, 1, 18);
    NSRect expected = [window convertRectToScreen:[view convertRect:NSMakeRect(72, 48, 1, 18) toView:nil]];
    assert(NSEqualRects([view firstRectForCharacterRange:NSMakeRange(0, 2) actualRange:&range], expected));
    assert(NSEqualRanges(range, NSMakeRange(0, 2)) && view.hasMarkedText);

    onix_macos_set_text_input_config(state, 2, 1, 3, 3, 96, 80, 1, 18);
    assert(view.inputContext != nil && !view.hasMarkedText);
    assert(NSEqualRanges(view.selectedRange, NSMakeRange(3, 0)));
    [view setMarkedText:@"hao" selectedRange:NSMakeRange(3, 0) replacementRange:noReplacement];
    onix_macos_set_text_input_config(state, 3, 0, 0, 0, 0, 0, 0, 0);
    [NSApp updateWindows];
    assert(window.firstResponder == view && view.inputContext == nil && !view.hasMarkedText);
    assert(NSTextInputContext.currentInputContext.client != view);
    [view insertText:@"好" replacementRange:noReplacement];
    OnixMacEvent event;
    while (onix_macos_pop_event(state, &event)) {
        assert(event.kind != ONIX_MAC_EVENT_TEXT);
        onix_macos_release_event(&event);
    }
}

static void assert_titlebar_buttons(NSWindow *window, CGFloat height) {
    NSWindowButton types[] = { NSWindowCloseButton, NSWindowMiniaturizeButton, NSWindowZoomButton };
    for (size_t i = 0; i < 3; i++) {
        NSButton *button = [window standardWindowButton:types[i]];
        assert(button != nil && button.window == window && !button.hidden);
        NSRect frame = [window.contentView convertRect:button.bounds fromView:button];
        assert(NSEqualRects(frame, NSMakeRect(20 + 22 * i, (height - 18) / 2, 18, 18)));
    }
}

static void test_titlebar(OnixMacWindow *state, NSWindow *window) {
    assert_titlebar_buttons(window, 40);
    onix_macos_set_title_bar_height(state, 58);
    assert_titlebar_buttons(window, 58);
    [window setContentSize:NSMakeSize(480, 320)];
    onix_macos_set_title(state, "New title");
    [window displayIfNeeded];
    assert_titlebar_buttons(window, 58);
    NSButton *button = [window standardWindowButton:NSWindowCloseButton];
    // Simulate a system layout resetting a button between two engine polls.
    [button setFrameOrigin:NSZeroPoint];
    [window layoutIfNeeded];
    assert_titlebar_buttons(window, 58);
    [window displayIfNeeded];
    assert_titlebar_buttons(window, 58);
    onix_macos_poll(state);
    assert_titlebar_buttons(window, 58);

    onix_macos_set_decorations(state, 0);
    assert(!(window.styleMask & NSWindowStyleMaskFullSizeContentView));
    onix_macos_set_decorations(state, 1);
    assert_titlebar_buttons(window, 58);
    onix_macos_set_title_bar_height(state, 0);
    assert(!(window.styleMask & NSWindowStyleMaskTitled));
    onix_macos_set_title_bar_height(state, 42);
    assert_titlebar_buttons(window, 42);
}

static void test_windows(OnixMacWindow *first, NSWindow *firstWindow) {
    id delegate = NSApp.delegate;
    OnixMacWindow *second = onix_macos_create(320, 240, "Second window", 0, 1, 40, 1, 1);
    assert(second != NULL);
    NSWindow *secondWindow = (NSWindow *)onix_macos_native_window(second);
    assert(NSApp.delegate == delegate);
    assert([NSApp.windows containsObject:firstWindow]);
    assert([NSApp.windows containsObject:secondWindow]);
    [secondWindow makeKeyAndOrderFront:nil];
    assert(onix_macos_is_focused(second));
    onix_macos_set_text_input_config(second, 1, 1, 0, 0, 30, 40, 1, 18);
    NSTextInputContext *foregroundContext = secondWindow.contentView.inputContext;
    assert(foregroundContext != nil && NSTextInputContext.currentInputContext == foregroundContext);
    onix_macos_set_text_input_config(first, 1, 1, 0, 0, 10, 20, 1, 18);
    assert(NSTextInputContext.currentInputContext == foregroundContext);
    onix_macos_set_text_input_config(first, 2, 0, 0, 0, 0, 0, 0, 0);
    assert(NSTextInputContext.currentInputContext == foregroundContext);
    onix_macos_poll(first);
    drain(first);
    drain(second);
    [secondWindow performClose:nil];
    assert(onix_macos_should_close(second));
    assert(!onix_macos_should_close(first));
    assert(onix_macos_events_pending(second));
    onix_macos_destroy(second);
    assert([NSApp.windows containsObject:firstWindow]);
    [firstWindow makeKeyAndOrderFront:nil];
    assert(onix_macos_is_focused(first));
}

static void test_tray(OnixMacWindow *state) {
    onix_macos_set_reopen_enabled(1);
    [(NSWindow *)onix_macos_native_window(state) performClose:nil];
    assert(![NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:NO]);
    onix_macos_cancel_close(state);
    assert(!onix_macos_take_reopen());
    for (int i = 0; i < 2; i++) {
        NSWindow *window = (NSWindow *)onix_macos_native_window(state);
        assert(window.isVisible);
        onix_macos_enter_tray_mode();
        assert(NSApp.activationPolicy == NSApplicationActivationPolicyRegular);
        // Keep the view alive like AppKit can during window animations.
        NSView *view = [window.contentView retain];
        assert(view.layer == onix_macos_layer(state));
        [window performClose:nil];
        assert(onix_macos_should_close(state));
        onix_macos_destroy(state);
        assert(!view.wantsLayer && view.layer == nil);
        [view release];
        onix_macos_enter_tray_mode();
        assert(NSApp.activationPolicy == NSApplicationActivationPolicyAccessory);
        // The tray can be asleep in nextEvent when Finder sends a reopen
        // Apple event. The delegate must wake it even without an NSWindow.
        assert(!onix_macos_take_reopen());
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 20 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
            assert(![NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:NO]);
            assert(![NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:NO]);
        });
        do {
            NSEvent *event = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:[NSDate distantFuture]
                inMode:NSDefaultRunLoopMode dequeue:YES];
            if (event) [NSApp sendEvent:event];
        } while (!onix_macos_take_reopen());
        assert(!onix_macos_take_reopen());
        state = onix_macos_create(320, 240, "Reopen from tray", 0, 1, 40, 1, 1);
        assert(state != NULL);
        assert(NSApp.activationPolicy == NSApplicationActivationPolicyRegular);
        assert(((NSWindow *)onix_macos_native_window(state)).isVisible);
        assert(![NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:YES]);
        assert(!onix_macos_take_reopen());
    }
    onix_macos_set_taskbar_visible(state, 0);
    onix_macos_destroy(state);
    onix_macos_enter_tray_mode();
    assert(![NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:NO]);
    // A concurrent menu action creates the window before the UI loop polls.
    state = onix_macos_create(320, 240, "Accessory", 0, 1, 40, 1, 1);
    assert(!onix_macos_take_reopen());
    assert(NSApp.activationPolicy == NSApplicationActivationPolicyAccessory);
    onix_macos_destroy(state);
    onix_macos_set_reopen_enabled(0);
    assert([NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:NO]);
}

int main(int argc, const char **argv) {
    assert(argc == 2);
    @autoreleasepool {
        [OnixIdleTestApplication sharedApplication];
        OnixMacWindow *state = onix_macos_create(320, 240, "Onix idle test", 0, 1, 40, 1, 1);
        assert(state != NULL);
        NSWindow *window = (NSWindow *)onix_macos_native_window(state);
        onix_macos_poll(state);
        drain(state);
        if (strcmp(argv[1], "dispatch") == 0) test_dispatch(state);
        else if (strcmp(argv[1], "wake") == 0) test_wake(state);
        else if (strcmp(argv[1], "callback") == 0) test_callback(state, window);
        else if (strcmp(argv[1], "reopen") == 0) test_reopen(state, window);
        else if (strcmp(argv[1], "drag") == 0) test_drag(state, window);
        else if (strcmp(argv[1], "keys-poll") == 0) test_keys(state, window, NO);
        else if (strcmp(argv[1], "keys-wait") == 0) test_keys(state, window, YES);
        else if (strcmp(argv[1], "keyboard-lifecycle") == 0) test_keyboard_lifecycle(state, window);
        else if (strcmp(argv[1], "text-input") == 0) test_text_input(state, window);
        else if (strcmp(argv[1], "titlebar") == 0) test_titlebar(state, window);
        else if (strcmp(argv[1], "windows") == 0) test_windows(state, window);
        else if (strcmp(argv[1], "tray") == 0) {
            test_tray(state);
            return 0;
        }
        else assert(false);
        onix_macos_destroy(state);
        assert([NSApp.delegate applicationShouldHandleReopen:NSApp hasVisibleWindows:NO]);
    }
    return 0;
}
