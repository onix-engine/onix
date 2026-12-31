//go:build windows && cgo

#define COBJMACROS
#include <windows.h>
#include <ole2.h>
#include "_cgo_export.h"

typedef struct {
    IDropTarget iface;
    HWND window;
    LONG refs;
    BOOL files;
} OnixDropTarget;

static HRESULT STDMETHODCALLTYPE query(IDropTarget *self, REFIID iid, void **out) {
    *out = NULL;
    if (!IsEqualIID(iid, &IID_IUnknown) && !IsEqualIID(iid, &IID_IDropTarget)) return E_NOINTERFACE;
    IDropTarget_AddRef(self);
    *out = self;
    return S_OK;
}

static ULONG STDMETHODCALLTYPE retain(IDropTarget *self) {
    return InterlockedIncrement(&((OnixDropTarget *)self)->refs);
}

static ULONG STDMETHODCALLTYPE release(IDropTarget *self) {
    ULONG refs = InterlockedDecrement(&((OnixDropTarget *)self)->refs);
    if (refs == 0) free(self);
    return refs;
}

static HRESULT STDMETHODCALLTYPE drag_over(IDropTarget *self, DWORD keys, POINTL point, DWORD *effect) {
    OnixDropTarget *target = (OnixDropTarget *)self;
    *effect &= target->files ? DROPEFFECT_COPY : DROPEFFECT_NONE;
    if (target->files) {
        POINT p = {point.x, point.y};
        ScreenToClient(target->window, &p);
        onixWindowsFileDrag((uintptr_t)target->window, p.x, p.y, *effect != 0, 0);
    }
    return S_OK;
}

static HRESULT STDMETHODCALLTYPE drag_enter(IDropTarget *self, IDataObject *data, DWORD keys, POINTL point, DWORD *effect) {
    FORMATETC format = {CF_HDROP, NULL, DVASPECT_CONTENT, -1, TYMED_HGLOBAL};
    ((OnixDropTarget *)self)->files = IDataObject_QueryGetData(data, &format) == S_OK;
    return drag_over(self, keys, point, effect);
}

static HRESULT STDMETHODCALLTYPE drag_leave(IDropTarget *self) {
    OnixDropTarget *target = (OnixDropTarget *)self;
    if (target->files) onixWindowsFileDrag((uintptr_t)target->window, 0, 0, 0, 0);
    target->files = FALSE;
    return S_OK;
}

static HRESULT STDMETHODCALLTYPE drop(IDropTarget *self, IDataObject *data, DWORD keys, POINTL point, DWORD *effect) {
    OnixDropTarget *target = (OnixDropTarget *)self;
    FORMATETC format = {CF_HDROP, NULL, DVASPECT_CONTENT, -1, TYMED_HGLOBAL};
    STGMEDIUM medium;
    if (!target->files || !(*effect & DROPEFFECT_COPY) || FAILED(IDataObject_GetData(data, &format, &medium))) {
        *effect = DROPEFFECT_NONE;
        return drag_leave(self);
    }
    POINT p = {point.x, point.y};
    ScreenToClient(target->window, &p);
    onixWindowsFileDrag((uintptr_t)target->window, p.x, p.y, 0, (uintptr_t)medium.hGlobal);
    ReleaseStgMedium(&medium);
    target->files = FALSE;
    *effect = DROPEFFECT_COPY;
    return S_OK;
}

int onix_register_file_drag(uintptr_t window) {
    static IDropTargetVtbl methods = {query, retain, release, drag_enter, drag_over, drag_leave, drop};
    if (FAILED(OleInitialize(NULL))) return 0;
    OnixDropTarget *target = calloc(1, sizeof(*target));
    if (target) {
        target->iface.lpVtbl = &methods;
        target->window = (HWND)window;
        target->refs = 1;
        HRESULT result = RegisterDragDrop(target->window, &target->iface);
        release(&target->iface);
        if (SUCCEEDED(result)) return 1;
    }
    OleUninitialize();
    return 0;
}

void onix_unregister_file_drag(uintptr_t window) {
    RevokeDragDrop((HWND)window);
    OleUninitialize();
}
