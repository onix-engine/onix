//go:build cgo && (windows || (darwin && !ios)) && !onix_drm

package systray

/*
#cgo windows LDFLAGS: -lshell32 -luser32 -lgdi32
#cgo darwin LDFLAGS: -mmacosx-version-min=13.3 -framework AppKit
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"errors"
	"image"
	"image/draw"
	"runtime"
	"strings"
	"unsafe"
)

type backend struct{ handle *C.OnixTray }

func init() {
	if runtime.GOOS == "darwin" {
		runtime.LockOSThread()
	}
}

func iconPixels(icon image.Image) (*C.uint8_t, C.int, C.int) {
	if icon == nil {
		return nil, 0, 0
	}
	r := icon.Bounds()
	rgba, ok := icon.(*image.RGBA)
	if !ok || rgba.Stride != r.Dx()*4 {
		rgba = image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(rgba, rgba.Bounds(), icon, r.Min, draw.Src)
	}
	return (*C.uint8_t)(unsafe.Pointer(&rgba.Pix[0])), C.int(r.Dx()), C.int(r.Dy())
}

func (b *backend) setIcon(icon image.Image, template bool) error {
	pixels, width, height := iconPixels(icon)
	if C.onix_tray_icon(b.handle, pixels, width, height, flag(template)) == 0 {
		return errors.New("systray: failed to update icon")
	}
	return nil
}

func (b *backend) open(title string, icon image.Image, template bool) error {
	pixels, width, height := iconPixels(icon)
	name := C.CString(title)
	// Win32 and AppKit dispatch events on the thread that owns the tray.
	runtime.LockOSThread()
	b.handle = C.onix_tray_open(name, pixels, width, height, flag(template))
	C.free(unsafe.Pointer(name))
	if b.handle == nil {
		runtime.UnlockOSThread()
		return ErrUnavailable
	}
	return nil
}

func (b *backend) close() {
	C.onix_tray_close(b.handle)
	runtime.UnlockOSThread()
}

func (b *backend) wake() { C.onix_tray_wake(b.handle) }

// AppKit and Win32 wake the thread's event queue without a window reference.
func (*backend) setWindow(interface{ Wake() }) {}

func (b *backend) next(wait bool) int32 {
	return int32(C.onix_tray_next(b.handle, flag(wait)))
}

func flag(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

func (b *backend) setMenu(m *menu, items []Item) error {
	root := b.buildMenu(m, items, false)
	if root == nil {
		return errors.New("systray: failed to create menu")
	}
	C.onix_tray_menu(b.handle, root)
	return nil
}

func (b *backend) buildMenu(m *menu, items []Item, disabled bool) C.OnixMenu {
	parent := C.onix_menu_create()
	if parent == nil {
		return nil
	}
	for _, item := range items {
		off := disabled || item.Disabled
		id := m.add(item, off)
		var child C.OnixMenu
		var label *C.char
		if !item.Separator {
			if len(item.Submenu) > 0 {
				child = b.buildMenu(m, item.Submenu, off)
				if child == nil {
					C.onix_menu_destroy(parent)
					return nil
				}
			}
			text := item.Label
			if runtime.GOOS == "windows" {
				text = strings.ReplaceAll(text, "&", "&&")
			}
			label = C.CString(text)
		}
		ok := C.onix_menu_append(b.handle, parent, C.int(id), label, flag(off), flag(item.Checked), child)
		C.free(unsafe.Pointer(label))
		if ok == 0 {
			C.onix_menu_destroy(child)
			C.onix_menu_destroy(parent)
			return nil
		}
	}
	return parent
}
