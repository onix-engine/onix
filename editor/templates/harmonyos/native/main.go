//go:build openharmony

package main

/*
#cgo LDFLAGS: -lace_napi.z -lace_ndk.z -lnative_display_manager -lhilog_ndk.z
#include <stdint.h>
*/
import "C"

import (
	onixapp "__APP_IMPORT_PATH__"
	"github.com/onix-engine/onix/window"
)

var started bool

//export OnixSurface
func OnixSurface(surface C.uintptr_t, width, height C.int, density C.float) {
	w, h := int(width), int(height)
	if err := window.SetNativeSurface(uintptr(surface), w, h); err != nil {
		panic(err)
	}
	window.SetDevicePixelRatio(float64(density))
	if !started {
		onixapp.OnixMain()
		started = true
	}
	window.SetSurfaceSize(w, h)
}

//export OnixResize
func OnixResize(width, height C.int, density C.float) {
	window.SetDevicePixelRatio(float64(density))
	window.SetSurfaceSize(int(width), int(height))
}

//export OnixDestroy
func OnixDestroy() { window.ClearNativeSurface() }

//export OnixFrame
func OnixFrame() { window.Update() }

//export OnixTouchStart
func OnixTouchStart(x, y C.float) { window.DispatchTouchStart(float64(x), float64(y)) }

//export OnixTouchMove
func OnixTouchMove(x, y C.float) { window.DispatchTouchMove(float64(x), float64(y)) }

//export OnixTouchEnd
func OnixTouchEnd(x, y C.float) { window.DispatchTouchEnd(float64(x), float64(y)) }

func main() {}
