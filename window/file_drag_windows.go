//go:build windows && cgo

package window

/*
#cgo LDFLAGS: -lole32 -luuid -luser32
#include <stdint.h>
int onix_register_file_drag(uintptr_t window);
void onix_unregister_file_drag(uintptr_t window);
*/
import "C"

// WM_DROPFILES only reports the final drop. Register an OLE target when
// the host requests hover feedback, on the window's STA thread.
func (c *Context) OnFileDrag(f func(x, y float64, over bool)) {
	if f == nil || c.onFileDrag == nil && C.onix_register_file_drag(C.uintptr_t(c.window)) == 0 {
		return
	}
	c.fileDragSupport.OnFileDrag(f)
}

func (c *Context) unregisterFileDrag() {
	if c.onFileDrag != nil {
		C.onix_unregister_file_drag(C.uintptr_t(c.window))
		c.onFileDrag = nil
	}
}

//export onixWindowsFileDrag
func onixWindowsFileDrag(window C.uintptr_t, px, py, over C.int, drop C.uintptr_t) {
	c := windowContexts[hwnd(window)]
	if c == nil || c.onFileDrag == nil {
		return
	}
	x, y := c.GetLogicalXY(float64(px), float64(py))
	c.onFileDrag(x, y, over != 0)
	if drop != 0 {
		c.emitDroppedFiles(uintptr(drop), x, y)
	}
}
