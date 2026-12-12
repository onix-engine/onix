//go:build windows && cgo

package window

import (
	"syscall"
	"unsafe"
)

const wmInput = 0x00FF

type rawInputDevice struct {
	Page, Usage uint16
	Flags       uint32
	Target      hwnd
}

type rawInputHeader struct {
	Kind, Size     uint32
	Device, WParam uintptr
}

type rawMouseInput struct {
	Header     rawInputHeader
	Flags      uint16
	Padding    uint16
	Buttons    uint32
	RawButtons uint32
	X, Y       int32
	Extra      uint32
}

var (
	registerRawInputDevicesProc = user32DLL.NewProc("RegisterRawInputDevices")
	getRawInputDataProc         = user32DLL.NewProc("GetRawInputData")
	getForegroundWindowProc     = user32DLL.NewProc("GetForegroundWindow")
	clientToScreenProc          = user32DLL.NewProc("ClientToScreen")
	clipCursorProc              = user32DLL.NewProc("ClipCursor")
	showCursorProc              = user32DLL.NewProc("ShowCursor")
)

func registerRawInputDevices(devices *rawInputDevice, count uint32, size uint32) bool {
	result, _, _ := syscall.SyscallN(registerRawInputDevicesProc.Addr(), uintptr(unsafe.Pointer(devices)), uintptr(count), uintptr(size))
	return int32(result) != 0
}

func getRawInputData(input uintptr, command uint32, data unsafe.Pointer, size *uint32, headerSize uint32) uint32 {
	result, _, _ := syscall.SyscallN(getRawInputDataProc.Addr(),
		input, uintptr(command), uintptr(data),
		uintptr(unsafe.Pointer(size)), uintptr(headerSize))
	return uint32(result)
}

func getForegroundWindow() hwnd {
	result, _, _ := syscall.SyscallN(getForegroundWindowProc.Addr())
	return hwnd(result)
}

func clientToScreen(window hwnd, position *point) bool {
	result, _, _ := syscall.SyscallN(clientToScreenProc.Addr(), uintptr(window), uintptr(unsafe.Pointer(position)))
	return int32(result) != 0
}

func clipCursor(bounds *rect) bool {
	result, _, _ := syscall.SyscallN(clipCursorProc.Addr(), uintptr(unsafe.Pointer(bounds)))
	return int32(result) != 0
}

func showCursor(show bool) int32 {
	result, _, _ := syscall.SyscallN(showCursorProc.Addr(), winBool(show))
	return int32(result)
}

func (c *Context) captureMouse(captured bool) bool {
	if c.mouseCaptured == captured {
		return true
	}
	device := rawInputDevice{Page: 1, Usage: 2, Target: c.window}
	if captured {
		if c.window == 0 || getForegroundWindow() != c.window || !c.confineMouse() {
			return false
		}
		if !registerRawInputDevices(&device, 1, uint32(unsafe.Sizeof(device))) {
			clipCursor(nil)
			return false
		}
		setCapture(c.window)
		showCursor(false)
	} else {
		device.Flags, device.Target = 1, 0 // RIDEV_REMOVE requires a null target.
		registerRawInputDevices(&device, 1, uint32(unsafe.Sizeof(device)))
		c.updateMouseCapture(false)
		clipCursor(nil)
		showCursor(true)
		releaseCapture()
	}
	c.updateMouseCapture(captured)
	return true
}

func (c *Context) confineMouse() bool {
	var bounds rect
	var origin point
	if !getClientRect(c.window, &bounds) || !clientToScreen(c.window, &origin) || bounds.Right <= 0 || bounds.Bottom <= 0 {
		return false
	}
	bounds.Left, bounds.Top = origin.X, origin.Y
	bounds.Right += origin.X
	bounds.Bottom += origin.Y
	return clipCursor(&bounds)
}

func (c *Context) handleRawMouse(handle uintptr) {
	if !c.mouseCaptured {
		return
	}
	c.rawMouseSize = uint32(unsafe.Sizeof(c.rawMouse))
	read := getRawInputData(handle, 0x10000003, unsafe.Pointer(&c.rawMouse), &c.rawMouseSize, uint32(unsafe.Sizeof(rawInputHeader{})))
	if read == ^uint32(0) || read < uint32(unsafe.Sizeof(rawInputHeader{}))+24 || c.rawMouse.Header.Kind != 0 || c.rawMouse.Flags&1 != 0 {
		return
	}
	c.addMouseDelta(float64(c.rawMouse.X), float64(c.rawMouse.Y))
}
