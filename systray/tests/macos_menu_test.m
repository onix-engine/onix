#include "../native_darwin.m"
#include <assert.h>

int main(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        OnixTray tray = {.target = [[OnixTrayTarget alloc] init]};
        OnixMenuModel *root = onix_menu_create();
        OnixMenu child = onix_menu_create();
        for (int i = 1; i <= 1000; i++) {
            assert(onix_menu_append(&tray, child, i, "节点", i == 1, i == 2, NULL));
        }
        assert(onix_menu_append(&tray, root, 1001, "选择", 0, 0, child));
        assert(onix_menu_append(&tray, root, 1002, NULL, 0, 0, NULL));
        NSMenu *menu = [root menuWithTitle:@""];
        [root menuNeedsUpdate:menu];
        assert(menu.numberOfItems == 2 && [menu itemAtIndex:1].isSeparatorItem);
        NSMenu *nodes = [menu itemAtIndex:0].submenu;
        assert(nodes.delegate && nodes.numberOfItems == 0);
        for (int i = 0; i < 2; i++) {
            [nodes.delegate menuNeedsUpdate:nodes];
            [nodes.delegate menuNeedsUpdate:nodes];
            assert(nodes.numberOfItems == 1000);
            assert(![nodes itemAtIndex:0].isEnabled);
            assert([nodes itemAtIndex:1].state == NSControlStateValueOn);
            [nodes.delegate menuDidClose:nodes];
            // The selected item must survive until AppKit dispatches its action.
            [nodes performActionForItemAtIndex:999];
            assert(onix_tray_next(&tray, 0) == 1000);
            [[NSRunLoop currentRunLoop] runUntilDate:[NSDate dateWithTimeIntervalSinceNow:0.05]];
            assert(nodes.numberOfItems == 0);
        }
        onix_menu_destroy(root);
        [tray.target release];
    }
    return 0;
}
