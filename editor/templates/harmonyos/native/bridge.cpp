//go:build openharmony

#include <ace/xcomponent/native_interface_xcomponent.h>
#include <napi/native_api.h>
#include <window_manager/oh_display_manager.h>
#include <hilog/log.h>
#include "_cgo_export.h"

// XComponent dispatches its surface, touch and frame callbacks on the UI thread.
// Keep the Go application alive across surface recreation, just like Android.
static OH_NativeXComponent *active;
static void *surface;
static bool visible;

static void frame(OH_NativeXComponent *component, uint64_t, uint64_t) {
    if (active == component && visible) OnixFrame();
}

static void show(OH_NativeXComponent *component, void *window) {
    if (active != component || surface != window || visible) return;
    visible = OH_NativeXComponent_RegisterOnFrameCallback(component, frame) == 0;
}

static void hide(OH_NativeXComponent *component, void *window) {
    if (active != component || surface != window || !visible) return;
    visible = false;
    OH_NativeXComponent_UnregisterOnFrameCallback(component);
}

static void destroy(OH_NativeXComponent *component, void *window) {
    if (active != component || surface != window) return;
    hide(component, window);
    active = nullptr;
    surface = nullptr;
    OnixDestroy();
}

static void resize(OH_NativeXComponent *component, void *window) {
    uint64_t width, height;
    if (!window || OH_NativeXComponent_GetXComponentSize(component, window, &width, &height) != 0 ||
        !width || !height) return;
    float density = 1;
    OH_NativeDisplayManager_GetDefaultDisplayDensityPixels(&density);
    if (active == component && surface == window) {
        OnixResize(width, height, density);
        return;
    }
    if (active) destroy(active, surface);
    active = component;
    surface = window;
    OnixSurface(reinterpret_cast<uintptr_t>(window), width, height, density);
    show(component, window);
}

static void touch(OH_NativeXComponent *component, void *window) {
    OH_NativeXComponent_TouchEvent event;
    if (active != component || surface != window ||
        OH_NativeXComponent_GetTouchEvent(component, window, &event) != 0) return;
    switch (event.type) {
    case OH_NATIVEXCOMPONENT_DOWN: OnixTouchStart(event.x, event.y); break;
    case OH_NATIVEXCOMPONENT_MOVE: OnixTouchMove(event.x, event.y); break;
    case OH_NATIVEXCOMPONENT_UP:
    case OH_NATIVEXCOMPONENT_CANCEL: OnixTouchEnd(event.x, event.y); break;
    default: break;
    }
}

static napi_value init(napi_env env, napi_value exports) {
    static OH_NativeXComponent_Callback callbacks = {resize, resize, destroy, touch};
    napi_value value;
    OH_NativeXComponent *component = nullptr;
    if (napi_get_named_property(env, exports, OH_NATIVE_XCOMPONENT_OBJ, &value) != napi_ok ||
        napi_unwrap(env, value, reinterpret_cast<void **>(&component)) != napi_ok || !component ||
        OH_NativeXComponent_RegisterCallback(component, &callbacks) != 0 ||
        OH_NativeXComponent_RegisterSurfaceShowCallback(component, show) != 0 ||
        OH_NativeXComponent_RegisterSurfaceHideCallback(component, hide) != 0) {
        OH_LOG_Print(LOG_APP, LOG_ERROR, 0, "Onix", "XComponent registration failed");
    }
    return exports;
}

NAPI_MODULE(onix, init)
