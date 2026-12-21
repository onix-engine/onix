//go:build windows && cgo && !onix_drm

#define UNICODE
#include <windows.h>
#include <shellapi.h>
#include "native.h"

#define TRAY_EVENT (WM_APP + 1)

struct OnixTray {
    NOTIFYICONDATAW icon;
    HMENU menu;
    UINT taskbarCreated;
    int selected;
    BOOL ownsIcon;
};

static LRESULT CALLBACK tray_proc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    OnixTray *tray = (OnixTray *)GetWindowLongPtrW(hwnd, GWLP_USERDATA);
    if (tray && msg == TRAY_EVENT) {
        if (lp == WM_RBUTTONUP || lp == WM_LBUTTONUP) {
            POINT pos;
            if (tray->menu && GetCursorPos(&pos)) {
                SetForegroundWindow(hwnd);
                tray->selected = TrackPopupMenu(tray->menu, TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTBUTTON,
                                               pos.x, pos.y, 0, hwnd, NULL);
                PostMessageW(hwnd, WM_NULL, 0, 0);
            }
        }
        return 0;
    }
    if (tray && tray->taskbarCreated && msg == tray->taskbarCreated) {
        Shell_NotifyIconW(NIM_ADD, &tray->icon);
        return 0;
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

static HICON tray_icon(const uint8_t *rgba, int width, int height) {
    BITMAPINFO bitmap = {0};
    bitmap.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
    bitmap.bmiHeader.biWidth = width;
    bitmap.bmiHeader.biHeight = -height;
    bitmap.bmiHeader.biPlanes = 1;
    bitmap.bmiHeader.biBitCount = 32;
    void *data;
    ICONINFO info = {.fIcon = TRUE};
    info.hbmColor = CreateDIBSection(NULL, &bitmap, DIB_RGB_COLORS, &data, NULL, 0);
    if (!info.hbmColor) return NULL;
    uint8_t *dst = data;
    for (size_t i = 0; i < (size_t)width * height * 4; i += 4) {
        dst[i] = rgba[i+2];
        dst[i+1] = rgba[i+1];
        dst[i+2] = rgba[i];
        dst[i+3] = rgba[i+3];
    }
    info.hbmMask = CreateBitmap(width, height, 1, 1, NULL);
    HICON icon = info.hbmMask ? CreateIconIndirect(&info) : NULL;
    DeleteObject(info.hbmColor);
    DeleteObject(info.hbmMask);
    return icon;
}

int onix_tray_icon(OnixTray *tray, const uint8_t *rgba, int width, int height, int templateIcon) {
    (void)templateIcon;
    HICON next = rgba ? tray_icon(rgba, width, height) : LoadIconW(NULL, IDI_APPLICATION);
    if (!next) return 0;
    NOTIFYICONDATAW update = tray->icon;
    update.hIcon = next;
    if (!Shell_NotifyIconW(tray->icon.hIcon ? NIM_MODIFY : NIM_ADD, &update)) {
        if (rgba) DestroyIcon(next);
        return 0;
    }
    if (tray->ownsIcon) DestroyIcon(tray->icon.hIcon);
    tray->icon.hIcon = next;
    tray->ownsIcon = rgba != NULL;
    return 1;
}

static WCHAR *wide(const char *text) {
    int size = MultiByteToWideChar(CP_UTF8, 0, text, -1, NULL, 0);
    if (!size) return NULL;
    WCHAR *out = malloc((size_t)size * sizeof(WCHAR));
    if (out) MultiByteToWideChar(CP_UTF8, 0, text, -1, out, size);
    return out;
}

OnixTray *onix_tray_open(const char *title, const uint8_t *rgba, int width, int height, int templateIcon) {
    WNDCLASSW wc = {.lpfnWndProc = tray_proc, .hInstance = GetModuleHandleW(NULL), .lpszClassName = L"OnixTray"};
    if (!RegisterClassW(&wc) && GetLastError() != ERROR_CLASS_ALREADY_EXISTS) return NULL;
    OnixTray *tray = calloc(1, sizeof(*tray));
    if (!tray) return NULL;
    // A hidden top-level window receives TaskbarCreated after Explorer restarts.
    HWND hwnd = CreateWindowExW(WS_EX_TOOLWINDOW, wc.lpszClassName, NULL, WS_POPUP,
                                0, 0, 0, 0, NULL, NULL, wc.hInstance, NULL);
    if (!hwnd) {
        free(tray);
        return NULL;
    }
    SetWindowLongPtrW(hwnd, GWLP_USERDATA, (LONG_PTR)tray);
    tray->taskbarCreated = RegisterWindowMessageW(L"TaskbarCreated");
    NOTIFYICONDATAW *icon = &tray->icon;
    icon->cbSize = sizeof(*icon);
    icon->hWnd = hwnd;
    icon->uID = 1;
    icon->uFlags = NIF_ICON | NIF_MESSAGE | NIF_TIP;
    icon->uCallbackMessage = TRAY_EVENT;
    WCHAR *tip = wide(title);
    if (tip) {
        lstrcpynW(icon->szTip, tip, ARRAYSIZE(icon->szTip));
        free(tip);
    }
    if (!onix_tray_icon(tray, rgba, width, height, templateIcon)) {
        onix_tray_close(tray);
        return NULL;
    }
    return tray;
}

void onix_tray_close(OnixTray *tray) {
    Shell_NotifyIconW(NIM_DELETE, &tray->icon);
    DestroyWindow(tray->icon.hWnd);
    if (tray->ownsIcon) DestroyIcon(tray->icon.hIcon);
    onix_menu_destroy(tray->menu);
    free(tray);
}

void onix_tray_wake(OnixTray *tray) { PostMessageW(tray->icon.hWnd, WM_NULL, 0, 0); }

int onix_tray_next(OnixTray *tray, int wait) {
    if (wait && !tray->selected) {
        MSG msg;
        if (GetMessageW(&msg, NULL, 0, 0) <= 0) return -1;
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
    }
    int id = tray->selected;
    tray->selected = 0;
    return id;
}

OnixMenu onix_menu_create(void) { return CreatePopupMenu(); }
void onix_menu_destroy(OnixMenu menu) { if (menu) DestroyMenu(menu); }

int onix_menu_append(OnixTray *tray, OnixMenu menu, int id, const char *label, int disabled, int checked, OnixMenu submenu) {
    if (!label) return AppendMenuW(menu, MF_SEPARATOR, 0, NULL);
    UINT flags = (disabled ? MF_GRAYED : 0) | (checked ? MF_CHECKED : 0) | (submenu ? MF_POPUP : 0);
    WCHAR *text = wide(label);
    if (!text) return 0;
    BOOL ok = AppendMenuW(menu, flags, submenu ? (UINT_PTR)submenu : (UINT_PTR)id, text);
    free(text);
    return ok;
}

void onix_tray_menu(OnixTray *tray, OnixMenu menu) {
    onix_menu_destroy(tray->menu);
    tray->menu = menu;
}
