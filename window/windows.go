//go:build windows && cgo

package window

import (
	"errors"
	"image"
	"math"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/render"
)

const (
	cwUseDefault          = ^0x7fffffff
	swShow                = 5
	pmRemove              = 0x0001
	wsOverlappedWindow    = 0x00CF0000
	swpNoZOrder           = 0x0004
	swpNoActivate         = 0x0010
	smCXScreen            = 0
	smCYScreen            = 1
	monitorDefaultNearest = 2

	wmClose               = 0x0010
	wmDestroy             = 0x0002
	wmSetFocus            = 0x0007
	wmKillFocus           = 0x0008
	wmQuit                = 0x0012
	wmGetMinMaxInfo       = 0x0024
	wmCancelMode          = 0x001F
	wmNCCalcSize          = 0x0083
	wmNCHitTest           = 0x0084
	wmSetIcon             = 0x0080
	wmSize                = 0x0005
	wmDpiChanged          = 0x02E0
	wmKeyDown             = 0x0100
	wmKeyUp               = 0x0101
	wmChar                = 0x0102
	wmSysKeyDown          = 0x0104
	wmSysKeyUp            = 0x0105
	wmSysChar             = 0x0106
	wmUnichar             = 0x0109
	wmImeStartComposition = 0x010D
	wmImeEndComposition   = 0x010E
	wmImeComposition      = 0x010F
	wmImeSetContext       = 0x0281
	wmMouseMove           = 0x0200
	wmMouseActivate       = 0x0021
	wmLButtonDown         = 0x0201
	wmLButtonUp           = 0x0202
	wmRButtonDown         = 0x0204
	wmRButtonUp           = 0x0205
	wmMButtonDown         = 0x0207
	wmMButtonUp           = 0x0208
	wmMouseWheel          = 0x020A
	wmCaptureChanged      = 0x0215
	wmDropFiles           = 0x0233
	sizeMinimized         = 1
	maActivate            = 1

	vkShift      = 0x10
	vkControl    = 0x11
	vkMenu       = 0x12
	vkLeft       = 0x25
	vkUp         = 0x26
	vkRight      = 0x27
	vkDown       = 0x28
	vkEscape     = 0x1B
	vkReturn     = 0x0D
	vkTab        = 0x09
	vkBack       = 0x08
	vkInsert     = 0x2D
	vkDelete     = 0x2E
	vkHome       = 0x24
	vkEnd        = 0x23
	vkPrior      = 0x21
	vkNext       = 0x22
	vkCaps       = 0x14
	vkScroll     = 0x91
	vkNumLock    = 0x90
	vkPrint      = 0x2C
	vkPause      = 0x13
	vkProcessKey = 0xE5
	vkLShift     = 0xA0
	vkRShift     = 0xA1
	vkLControl   = 0xA2
	vkRControl   = 0xA3
	vkLMenu      = 0xA4
	vkRMenu      = 0xA5
	vkLWin       = 0x5B
	vkRWin       = 0x5C
	vkApps       = 0x5D

	iconSmall = 0
	iconBig   = 1

	biRGB           = 0
	defaultDPI      = 96
	dpiPerMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2

	gcsCompStr   = 0x0008
	gcsResultStr = 0x0800

	iscShowUICompositionWindow = 0x80000000
	iaceDefault                = 0x0010
	unicodeNoChar              = 0xffff
	niCompositionString        = 0x0015
	cpsCancel                  = 0x0004
	cfsExclude                 = 0x0080
	cfUnicodeText              = 13
	gmemMoveable               = 0x0002
)

type (
	atom     uint16
	handle   uintptr
	hwnd     handle
	hcursor  handle
	hicon    handle
	hbitmap  handle
	hbrush   handle
	hmenu    handle
	hinst    handle
	hmonitor handle
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   hinst
	Icon       hicon
	Cursor     hcursor
	Background hbrush
	MenuName   *uint16
	ClassName  *uint16
	IconSm     hicon
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type rgbQuad struct {
	Blue     byte
	Green    byte
	Red      byte
	Reserved byte
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]rgbQuad
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  hbitmap
	HbmColor hbitmap
}

type point struct {
	X, Y int32
}

type minMaxInfo struct {
	Reserved     point
	MaxSize      point
	MaxPosition  point
	MinTrackSize point
	MaxTrackSize point
}

type candidateForm struct {
	Index        uint32
	Style        uint32
	CurrentPos   point
	ExcludedArea rect
}

type msg struct {
	Hwnd    hwnd
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type rect struct {
	Left, Top, Right, Bottom int32
}

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

var (
	user32DLL = syscall.NewLazyDLL("user32.dll")

	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	imm32    = syscall.NewLazyDLL("imm32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	peekMessageProc      = user32DLL.NewProc("PeekMessageW")
	translateMessageProc = user32DLL.NewProc("TranslateMessage")
	dispatchMessageProc  = user32DLL.NewProc("DispatchMessageW")

	getModuleHandleWProc            = kernel32.NewProc("GetModuleHandleW")
	registerClassExWProc            = user32DLL.NewProc("RegisterClassExW")
	createWindowExWProc             = user32DLL.NewProc("CreateWindowExW")
	showWindowProc                  = user32DLL.NewProc("ShowWindow")
	defWindowProcWProc              = user32DLL.NewProc("DefWindowProcW")
	destroyWindowProc               = user32DLL.NewProc("DestroyWindow")
	waitMessageProc                 = user32DLL.NewProc("WaitMessage")
	postMessageWProc                = user32DLL.NewProc("PostMessageW")
	msgWaitForMultipleObjectsExProc = user32DLL.NewProc("MsgWaitForMultipleObjectsEx")
	getClientRectProc               = user32DLL.NewProc("GetClientRect")
	setWindowTextWProc              = user32DLL.NewProc("SetWindowTextW")
	sendMessageWProc                = user32DLL.NewProc("SendMessageW")
	setWindowPosProc                = user32DLL.NewProc("SetWindowPos")
	getSystemMetricsProc            = user32DLL.NewProc("GetSystemMetrics")
	setCaptureProc                  = user32DLL.NewProc("SetCapture")
	getCursorPosProc                = user32DLL.NewProc("GetCursorPos")
	monitorFromPointProc            = user32DLL.NewProc("MonitorFromPoint")
	monitorFromWindowProc           = user32DLL.NewProc("MonitorFromWindow")
	getMonitorInfoWProc             = user32DLL.NewProc("GetMonitorInfoW")
	loadCursorWProc                 = user32DLL.NewProc("LoadCursorW")
	immGetContextProc               = imm32.NewProc("ImmGetContext")
	immAssociateContextExProc       = imm32.NewProc("ImmAssociateContextEx")
	immGetCompositionStringWProc    = imm32.NewProc("ImmGetCompositionStringW")
	immNotifyIMEProc                = imm32.NewProc("ImmNotifyIME")
	immSetCandidateWindowProc       = imm32.NewProc("ImmSetCandidateWindow")
	immReleaseContextProc           = imm32.NewProc("ImmReleaseContext")
	createBitmapProc                = gdi32.NewProc("CreateBitmap")
	createDIBSectionProc            = gdi32.NewProc("CreateDIBSection")
	deleteObjectProc                = gdi32.NewProc("DeleteObject")
	createIconIndirectProc          = user32DLL.NewProc("CreateIconIndirect")
	destroyIconProc                 = user32DLL.NewProc("DestroyIcon")
	openClipboardProc               = user32DLL.NewProc("OpenClipboard")
	closeClipboardProc              = user32DLL.NewProc("CloseClipboard")
	emptyClipboardProc              = user32DLL.NewProc("EmptyClipboard")
	setClipboardDataProc            = user32DLL.NewProc("SetClipboardData")
	getClipboardDataProc            = user32DLL.NewProc("GetClipboardData")
	globalAllocProc                 = kernel32.NewProc("GlobalAlloc")
	globalLockProc                  = kernel32.NewProc("GlobalLock")
	globalUnlockProc                = kernel32.NewProc("GlobalUnlock")
	globalSizeProc                  = kernel32.NewProc("GlobalSize")
	globalFreeProc                  = kernel32.NewProc("GlobalFree")
	dragAcceptFilesProc             = shell32.NewProc("DragAcceptFiles")
	dragQueryFileWProc              = shell32.NewProc("DragQueryFileW")
	dragQueryPointProc              = shell32.NewProc("DragQueryPoint")
	dragFinishProc                  = shell32.NewProc("DragFinish")

	creatingContext *Context
	windowContexts  = make(map[hwnd]*Context)
)

func winBool(value bool) uintptr {
	if value {
		return 1
	}
	return 0
}

func getModuleHandleW(moduleName *uint16) hinst {
	result, _, _ := syscall.SyscallN(getModuleHandleWProc.Addr(), uintptr(unsafe.Pointer(moduleName)))
	return hinst(result)
}

func registerClassExW(class *wndClassEx) atom {
	result, _, _ := syscall.SyscallN(registerClassExWProc.Addr(), uintptr(unsafe.Pointer(class)))
	return atom(result)
}

func createWindowExW(exStyle uint32, className, windowName *uint16, style uint32, x, y, width, height int32, parent hwnd, menu hmenu, instance hinst, param unsafe.Pointer) hwnd {
	result, _, _ := syscall.SyscallN(createWindowExWProc.Addr(),
		uintptr(exStyle), uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowName)),
		uintptr(style), uintptr(x), uintptr(y),
		uintptr(width), uintptr(height), uintptr(parent),
		uintptr(menu), uintptr(instance), uintptr(param))
	return hwnd(result)
}

var showWindow = func(window hwnd, cmdShow int32) bool {
	result, _, _ := syscall.SyscallN(showWindowProc.Addr(), uintptr(window), uintptr(cmdShow))
	return int32(result) != 0
}

var defWindowProcW = func(window hwnd, msg uint32, wParam, lParam uintptr) uintptr {
	result, _, _ := syscall.SyscallN(defWindowProcWProc.Addr(), uintptr(window), uintptr(msg), wParam, lParam)
	return result
}

func destroyWindow(window hwnd) bool {
	result, _, _ := syscall.SyscallN(destroyWindowProc.Addr(), uintptr(window))
	return int32(result) != 0
}

var waitMessage = func() bool {
	result, _, _ := syscall.SyscallN(waitMessageProc.Addr())
	return int32(result) != 0
}

func postMessageW(window uintptr, message uint32, wParam uintptr, lParam uintptr) bool {
	result, _, _ := syscall.SyscallN(postMessageWProc.Addr(), window, uintptr(message), wParam, lParam)
	return int32(result) != 0
}

func msgWaitForMultipleObjectsEx(count uint32, handles uintptr, timeout uint32, mask uint32, flags uint32) uint32 {
	result, _, _ := syscall.SyscallN(msgWaitForMultipleObjectsExProc.Addr(), uintptr(count), handles, uintptr(timeout), uintptr(mask), uintptr(flags))
	return uint32(result)
}

func getClientRect(window hwnd, r *rect) bool {
	result, _, _ := syscall.SyscallN(getClientRectProc.Addr(), uintptr(window), uintptr(unsafe.Pointer(r)))
	return int32(result) != 0
}

func setWindowTextW(window hwnd, text *uint16) bool {
	result, _, _ := syscall.SyscallN(setWindowTextWProc.Addr(), uintptr(window), uintptr(unsafe.Pointer(text)))
	return int32(result) != 0
}

func sendMessageW(window hwnd, msg uint32, wParam, lParam uintptr) uintptr {
	result, _, _ := syscall.SyscallN(sendMessageWProc.Addr(), uintptr(window), uintptr(msg), wParam, lParam)
	return result
}

var setWindowPos = func(window hwnd, insertAfter hwnd, x, y, width, height int32, flags uint32) bool {
	result, _, _ := syscall.SyscallN(setWindowPosProc.Addr(),
		uintptr(window), uintptr(insertAfter), uintptr(x),
		uintptr(y), uintptr(width), uintptr(height),
		uintptr(flags))
	return int32(result) != 0
}

func getSystemMetrics(index int32) int32 {
	result, _, _ := syscall.SyscallN(getSystemMetricsProc.Addr(), uintptr(index))
	return int32(result)
}

var setCapture = func(window hwnd) hwnd {
	result, _, _ := syscall.SyscallN(setCaptureProc.Addr(), uintptr(window))
	return hwnd(result)
}

func getCursorPos(point *point) bool {
	result, _, _ := syscall.SyscallN(getCursorPosProc.Addr(), uintptr(unsafe.Pointer(point)))
	return int32(result) != 0
}

func monitorFromPoint(point uint64, flags uint32) hmonitor {
	result, _, _ := syscall.SyscallN(monitorFromPointProc.Addr(), uintptr(point), uintptr(flags))
	return hmonitor(result)
}

func monitorFromWindow(window hwnd, flags uint32) hmonitor {
	result, _, _ := syscall.SyscallN(monitorFromWindowProc.Addr(), uintptr(window), uintptr(flags))
	return hmonitor(result)
}

func getMonitorInfoW(monitor hmonitor, info *monitorInfo) bool {
	result, _, _ := syscall.SyscallN(getMonitorInfoWProc.Addr(), uintptr(monitor), uintptr(unsafe.Pointer(info)))
	return int32(result) != 0
}

func loadCursorW(instance hinst, cursorName uintptr) hcursor {
	result, _, _ := syscall.SyscallN(loadCursorWProc.Addr(), uintptr(instance), cursorName)
	return hcursor(result)
}

func immGetContext(window hwnd) uintptr {
	result, _, _ := syscall.SyscallN(immGetContextProc.Addr(), uintptr(window))
	return result
}

func immAssociateContextEx(window hwnd, imc uintptr, flags uint32) bool {
	result, _, _ := syscall.SyscallN(immAssociateContextExProc.Addr(), uintptr(window), imc, uintptr(flags))
	return int32(result) != 0
}

func immGetCompositionStringW(imc uintptr, index uint32, buf unsafe.Pointer, length uint32) int32 {
	result, _, _ := syscall.SyscallN(immGetCompositionStringWProc.Addr(), imc, uintptr(index), uintptr(buf), uintptr(length))
	return int32(result)
}

func immNotifyIME(imc uintptr, action, index, value uint32) bool {
	result, _, _ := syscall.SyscallN(immNotifyIMEProc.Addr(), imc, uintptr(action), uintptr(index), uintptr(value))
	return int32(result) != 0
}

func immSetCandidateWindow(imc uintptr, form *candidateForm) bool {
	result, _, _ := syscall.SyscallN(immSetCandidateWindowProc.Addr(), imc, uintptr(unsafe.Pointer(form)))
	return int32(result) != 0
}

func immReleaseContext(window hwnd, imc uintptr) bool {
	result, _, _ := syscall.SyscallN(immReleaseContextProc.Addr(), uintptr(window), imc)
	return int32(result) != 0
}

func createBitmap(width, height int32, planes, bitCount uint32, bits unsafe.Pointer) hbitmap {
	result, _, _ := syscall.SyscallN(createBitmapProc.Addr(), uintptr(width), uintptr(height), uintptr(planes), uintptr(bitCount), uintptr(bits))
	return hbitmap(result)
}

func createDIBSection(dc uintptr, info *bitmapInfo, usage uint32, bits *unsafe.Pointer, section uintptr, offset uint32) hbitmap {
	result, _, _ := syscall.SyscallN(createDIBSectionProc.Addr(),
		dc, uintptr(unsafe.Pointer(info)), uintptr(usage),
		uintptr(unsafe.Pointer(bits)), section, uintptr(offset))
	return hbitmap(result)
}

var deleteObject = func(object handle) bool {
	result, _, _ := syscall.SyscallN(deleteObjectProc.Addr(), uintptr(object))
	return int32(result) != 0
}

func createIconIndirect(info *iconInfo) hicon {
	result, _, _ := syscall.SyscallN(createIconIndirectProc.Addr(), uintptr(unsafe.Pointer(info)))
	return hicon(result)
}

func destroyIcon(icon hicon) bool {
	result, _, _ := syscall.SyscallN(destroyIconProc.Addr(), uintptr(icon))
	return int32(result) != 0
}

func openClipboard(window hwnd) bool {
	result, _, _ := syscall.SyscallN(openClipboardProc.Addr(), uintptr(window))
	return int32(result) != 0
}

func closeClipboard() bool {
	result, _, _ := syscall.SyscallN(closeClipboardProc.Addr())
	return int32(result) != 0
}

func emptyClipboard() bool {
	result, _, _ := syscall.SyscallN(emptyClipboardProc.Addr())
	return int32(result) != 0
}

func setClipboardData(format uint32, memory handle) handle {
	result, _, _ := syscall.SyscallN(setClipboardDataProc.Addr(), uintptr(format), uintptr(memory))
	return handle(result)
}

func getClipboardData(format uint32) handle {
	result, _, _ := syscall.SyscallN(getClipboardDataProc.Addr(), uintptr(format))
	return handle(result)
}

func globalAlloc(flags uint32, bytes uintptr) handle {
	result, _, _ := syscall.SyscallN(globalAllocProc.Addr(), uintptr(flags), bytes)
	return handle(result)
}

func globalLock(memory handle) unsafe.Pointer {
	result, _, _ := syscall.SyscallN(globalLockProc.Addr(), uintptr(memory))
	return unsafe.Pointer(result)
}

func globalUnlock(memory handle) bool {
	result, _, _ := syscall.SyscallN(globalUnlockProc.Addr(), uintptr(memory))
	return int32(result) != 0
}

func globalSize(memory handle) uintptr {
	result, _, _ := syscall.SyscallN(globalSizeProc.Addr(), uintptr(memory))
	return result
}

func globalFree(memory handle) handle {
	result, _, _ := syscall.SyscallN(globalFreeProc.Addr(), uintptr(memory))
	return handle(result)
}

func dragAcceptFiles(window hwnd, accept bool) {
	syscall.SyscallN(dragAcceptFilesProc.Addr(), uintptr(window), winBool(accept))
}

func dragQueryFileW(drop uintptr, index uint32, path *uint16, capacity uint32) uint32 {
	result, _, _ := syscall.SyscallN(dragQueryFileWProc.Addr(), drop, uintptr(index), uintptr(unsafe.Pointer(path)), uintptr(capacity))
	return uint32(result)
}

func dragQueryPoint(drop uintptr, point *point) bool {
	result, _, _ := syscall.SyscallN(dragQueryPointProc.Addr(), drop, uintptr(unsafe.Pointer(point)))
	return int32(result) != 0
}

func dragFinish(drop uintptr) {
	syscall.SyscallN(dragFinishProc.Addr(), drop)
}

func (c *Context) writeClipboardText(text string) bool {
	if c == nil || !openClipboard(c.window) {
		return false
	}
	defer closeClipboard()
	if !emptyClipboard() {
		return false
	}
	value, err := syscall.UTF16FromString(text)
	if err != nil {
		return false
	}
	memory := globalAlloc(gmemMoveable, uintptr(len(value)*2))
	if memory == 0 {
		return false
	}
	pointer := globalLock(memory)
	if pointer == nil {
		globalFree(memory)
		return false
	}
	copy(unsafe.Slice((*uint16)(pointer), len(value)), value)
	globalUnlock(memory)
	if setClipboardData(cfUnicodeText, memory) == 0 {
		globalFree(memory)
		return false
	}
	return true
}

func (c *Context) ClipboardText() (string, bool) {
	if c == nil || !openClipboard(c.window) {
		return "", false
	}
	defer closeClipboard()
	memory := getClipboardData(cfUnicodeText)
	if memory == 0 {
		return "", false
	}
	pointer := globalLock(memory)
	if pointer == nil {
		return "", false
	}
	defer globalUnlock(memory)
	capacity := int(globalSize(memory) / 2)
	if capacity == 0 {
		return "", false
	}
	units := unsafe.Slice((*uint16)(pointer), capacity)
	length := 0
	for length < len(units) && units[length] != 0 {
		length++
	}
	return string(utf16.Decode(units[:length])), true
}

type Context struct {
	closeRequestSupport
	fileDragSupport
	renderContext
	iconDecoderSupport
	onKeyup        func(input.KeyCode)
	downKeys       map[input.KeyCode]struct{}
	onMouseWheel   func(xoff, yoff float64)
	downMouse      map[input.MouseButton]struct{}
	onMouseUp      func(x, y float64, button input.MouseButton)
	onMouseDown    func(x, y float64, button input.MouseButton)
	onMouseMove    func(x, y float64)
	onKeydown      func(input.KeyCode)
	onTouchStart   func(x, y float64)
	onTouchMove    func(x, y float64)
	onFilesDropped func(x, y float64, files []string)
	onTouchEnd     func(x, y float64)
	decorations    DecorationMode
	cursorSupport
	loopControl
	inputRegion []InputRegionRect
	framePacer  framePacer
	mouseCaptureSupport
	textInputSupport
	viewport            viewportState
	message             msg
	rawMouse            rawMouseInput
	messageSlots        [5]uintptr
	mouseX              float64
	Height              int
	mouseY              float64
	Width               int
	icon                hicon
	fullscreenStyle     uintptr
	window              hwnd
	devicePixelRatio    float64
	cornerRadius        int
	fullscreenRect      rect
	rawMouseSize        uint32
	highSurrogate       uint16
	transparent         bool
	resizePending       bool
	customCorners       bool
	roundedCorners      bool
	border              bool
	shadow              bool
	resizable           bool
	fullscreen          bool
	shown               bool
	shouldClose         bool
	fullscreenMaximized bool
	minimized           bool
	keyboardFocused     bool
	imeAssociated       bool
}

// NativeHandle returns the host HWND for embedding platform controls.
func (c *Context) NativeHandle() uintptr {
	if c == nil {
		return 0
	}
	return uintptr(c.window)
}

func NewContext(width, height int, title string, options Options) *Context {
	return newContext(width, height, title, options.normalized())
}

func newContext(width, height int, title string, options Options) *Context {
	runtime.LockOSThread()
	enableHighDPIAwareness()

	dpi := currentSystemDPI()
	clientWidth := scaleByDPI(width, dpi)
	clientHeight := scaleByDPI(height, dpi)

	c := &Context{
		Width:            clientWidth,
		Height:           clientHeight,
		devicePixelRatio: devicePixelRatioFromDPI(dpi),
		viewport:         newViewportState(width, height),
		framePacer:       newFramePacer(),
		transparent:      options.Transparent,
		decorations:      options.Decorations,
		cornerRadius:     options.CornerRadius,
		customCorners:    options.Decorations == DecorationNone && !options.Transparent && options.CornerRadius > 8,
		border:           options.Border,
		shadow:           options.Shadow,
		resizable:        options.Resizable,
	}
	c.closeRequestSupport.close = func() {
		c.shouldClose = true
		c.Wake()
	}
	c.applyCursor = c.applyPointerCursor
	c.textInputSupport.applyConfig = c.applyTextInputConfig
	creatingContext = c
	defer func() { creatingContext = nil }()

	className := mustUTF16Ptr("OnixWindowClass")
	instance := getModuleHandleW(nil)
	cursor := loadCursorW(0, uintptr(32512))
	wc := &wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   syscall.NewCallback(wndProc),
		Instance:  instance,
		Cursor:    cursor,
		ClassName: className,
	}
	registerClassExW(wc)

	windowStyle := nativeWindowStyle(options.Decorations, options.Resizable)
	extendedStyle := uint32(0)
	if options.Transparent || c.customCorners {
		// The Vulkan swapchain supplies the alpha-composited surface. A GDI
		// redirection bitmap would add an opaque backing when DWM activates it.
		extendedStyle = wsExNoRedirectionBitmap
	}
	windowRect := &rect{Left: 0, Top: 0, Right: int32(clientWidth), Bottom: int32(clientHeight)}
	adjustWindowRectForDPI(windowRect, windowStyle, dpi)
	c.window = createWindowExW(
		extendedStyle,
		className,
		mustUTF16Ptr(title),
		windowStyle,
		cwUseDefault,
		cwUseDefault,
		windowRect.Right-windowRect.Left,
		windowRect.Bottom-windowRect.Top,
		0,
		0,
		instance,
		nil,
	)
	if c.window == 0 {
		panic(errors.New("CreateWindowExW failed"))
	}
	// Win32 gives each new HWND the thread's default input context.
	immAssociateContextEx(c.window, 0, 0)
	dragAcceptFiles(c.window, true)
	windowWidth := windowRect.Right - windowRect.Left
	windowHeight := windowRect.Bottom - windowRect.Top
	workArea := rect{Right: getSystemMetrics(smCXScreen), Bottom: getSystemMetrics(smCYScreen)}
	cursorPosition := point{}
	if getCursorPos(&cursorPosition) {
		info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		packedCursorPosition := uint64(uint32(cursorPosition.X)) | uint64(uint32(cursorPosition.Y))<<32
		if monitor := monitorFromPoint(packedCursorPosition, monitorDefaultNearest); monitor != 0 && getMonitorInfoW(monitor, &info) {
			workArea = info.Work
		}
	}
	windowX, windowY := centeredWindowPosition(workArea, windowWidth, windowHeight)
	setWindowPos(c.window, 0, windowX, windowY, 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
	c.SetRoundedCorners(options.Decorations == DecorationNone && !options.Transparent)
	c.applyNonClientAppearance()
	c.devicePixelRatio = devicePixelRatioFromDPI(windowDPI(c.window))
	c.updateClientSize()
	if options.Transparent || c.customCorners {
		if err := c.enableSurfaceAlpha(); err != nil {
			panic(err)
		}
	}

	driver, err := newDesktopRenderDriver(render.NativeSurface{
		Kind:        render.NativeSurfaceWin32,
		Window:      uintptr(c.window),
		Width:       c.Width,
		Height:      c.Height,
		Transparent: options.Transparent || c.customCorners,
	})
	if err != nil {
		panic(err)
	}
	if err := c.setRenderDriver(driver); err != nil {
		driver.Destroy()
		panic(err)
	}
	c.applyRoundedCorners()
	c.adjustViewport()
	c.applyMouseCapture = c.captureMouse
	c.wake = func() { postMessageW(uintptr(c.window), 0, 0, 0) }
	return c
}

func centeredWindowPosition(area rect, width, height int32) (int32, int32) {
	return area.Left + (area.Right-area.Left-width)/2, area.Top + (area.Bottom-area.Top-height)/2
}

func (c *Context) updateClientSize() {
	r := &rect{}
	if getClientRect(c.window, r) {
		c.Width = int(r.Right - r.Left)
		c.Height = int(r.Bottom - r.Top)
	}
	if c.window != 0 {
		c.devicePixelRatio = devicePixelRatioFromDPI(windowDPI(c.window))
	}
}

func (c *Context) adjustViewport() {
	if !c.viewport.apply(c.Device.Driver(),
		float64(c.Width),
		float64(c.Height),
		float64(c.Width),
		float64(c.Height),
	) {
		return
	}
	if c.inputRegion != nil {
		c.applyWindowRegion()
	}
}

// OnFilesDropped registers a callback for files dropped onto the window.
// Coordinates are in logical viewport units. The files slice is only valid
// for the duration of the callback and must be copied when retained.
func (c *Context) OnFilesDropped(f func(x, y float64, files []string)) {
	c.onFilesDropped = chainCallback3(c.onFilesDropped, f)
}

func (c *Context) SetTitle(title string) {
	setWindowTextW(c.window, mustUTF16Ptr(title))
}

func (c *Context) SetIcon(data []byte) error {
	if c.window == 0 || len(data) == 0 {
		return nil
	}

	iconImage, err := loadIconRGBA(data, c.decoder)
	if err != nil {
		return err
	}
	iconHandle, err := createWindowIcon(iconImage)
	if err != nil {
		return errutil.Wrap("create Windows icon: ", err)
	}

	sendMessageW(c.window, wmSetIcon, iconSmall, uintptr(iconHandle))
	sendMessageW(c.window, wmSetIcon, iconBig, uintptr(iconHandle))

	if c.icon != 0 {
		destroyIcon(c.icon)
	}
	c.icon = iconHandle
	return nil
}

func (c *Context) SetVsyncEnabled(enable bool) {
	c.Device.SetVSync(enable)
}

func (c *Context) SetTargetFPS(fps int) {
	c.framePacer.setTargetFPS(fps)
}

func (c *Context) LoopGame(frame func() (bool, error)) error {
	var loop EventLoop
	loop.Add(c, frame, nil)
	return loop.Run()
}

func (c *Context) pollFrame() error {
	wasMinimized := c.minimized
	if c.pollEvents() || c.shouldClose || c.minimized {
		return nil
	}
	if wasMinimized || c.resizePending {
		c.framePacer.reset()
	}
	if c.resizePending {
		if err := c.Device.ResizeSurface(c.Width, c.Height); err != nil {
			return err
		}
		if c.inputRegion != nil {
			c.applyWindowRegion()
		}
		c.applyRoundedCorners()
		c.adjustViewport()
		c.resizePending = false
	}
	return nil
}

func (c *Context) frameVisible() bool { return !c.minimized }
func (c *Context) presentFrame() error {
	if err := c.Device.Present(); err != nil {
		return err
	}
	c.show()
	return nil
}

func (c *Context) show() {
	if c.shown || c.window == 0 {
		return
	}
	showWindow(c.window, swShow)
	c.shown = true
}

func (c *Context) waitForEvents() {
	if c.minimized {
		waitMessage()
	}
}

func (c *Context) Destroy() {
	c.wakeMutex.Lock()
	c.wake = nil
	c.wakeMutex.Unlock()
	c.SetMouseCaptured(false)
	// Remove the taskbar button before waiting for renderer teardown.
	if c.shown && c.window != 0 {
		showWindow(c.window, swHide)
		c.shown = false
	}
	c.destroyRenderer()
	if c.icon != 0 {
		destroyIcon(c.icon)
		c.icon = 0
	}
	if c.window != 0 {
		c.unregisterFileDrag()
		destroyWindow(c.window)
		c.window = 0
	}
}

// pollEvents drains the thread queue with a stack argument array. The retained
// message keeps the raw pointer the Win32 calls write through stable.
func (c *Context) pollEvents() bool {
	c.messageSlots[0] = uintptr(unsafe.Pointer(&c.message))
	c.messageSlots[4] = pmRemove
	for {
		if r, _, _ := syscall.SyscallN(peekMessageProc.Addr(), c.messageSlots[:]...); r == 0 {
			return false
		}
		if c.message.Message == wmQuit {
			c.shouldClose = true
			return true
		}
		syscall.SyscallN(translateMessageProc.Addr(), c.messageSlots[:1]...)
		syscall.SyscallN(dispatchMessageProc.Addr(), c.messageSlots[:1]...)
	}
}

func wndProc(window hwnd, message uint32, wParam, lParam uintptr) uintptr {
	c := windowContexts[window]
	if c == nil && creatingContext != nil {
		c = creatingContext
		windowContexts[window] = c
	}
	if c == nil {
		return defWindowProcW(window, message, wParam, lParam)
	}

	switch message {
	case wmInput:
		c.handleRawMouse(lParam)
		return defWindowProcW(window, message, wParam, lParam)
	case 0x0003: // WM_MOVE
		if c.mouseCaptured && !c.confineMouse() {
			c.SetMouseCaptured(false)
		}
	case wmGetMinMaxInfo:
		if c.decorations == DecorationNone && c.resizable {
			info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
			if monitor := monitorFromWindow(window, monitorDefaultNearest); monitor != 0 && getMonitorInfoW(monitor, &info) {
				applyMaximizedWorkArea((*minMaxInfo)(unsafe.Pointer(lParam)), info)
				return 0
			}
		}
	case wmNCCalcSize:
		if c.decorations == DecorationNone && wParam != 0 {
			return 0
		}
	case wmNCHitTest:
		if c.decorations == DecorationNone && c.resizable {
			return c.undecoratedHitTest(lParam)
		}
	case wmClose:
		if !c.acceptCloseRequest() {
			return 0
		}
		c.shouldClose = true
		return 0
	case wmDestroy:
		c.shouldClose = true
		delete(windowContexts, window)
		return 0
	case wmDpiChanged:
		c.RequestFrame()
		c.devicePixelRatio = devicePixelRatioFromDPI(uint32(wParam & 0xffff))
		suggested := (*rect)(unsafe.Pointer(lParam))
		setWindowPos(
			c.window,
			0,
			suggested.Left,
			suggested.Top,
			suggested.Right-suggested.Left,
			suggested.Bottom-suggested.Top,
			swpNoZOrder|swpNoActivate,
		)
		c.updateClientSize()
		c.resizePending = true
		c.adjustViewport()
		return 0
	case wmSize:
		c.RequestFrame()
		c.minimized = wParam == sizeMinimized
		c.updateClientSize()
		if !c.minimized {
			c.resizePending = true
		}
		c.adjustViewport()
		if c.mouseCaptured && (c.minimized || !c.confineMouse()) {
			c.SetMouseCaptured(false)
		}
		return 0
	case wmKeyDown, wmSysKeyDown:
		if key := mapVirtualKey(wParam, lParam); key != 0 {
			if c.TextInputConfig().Active {
				switch key {
				case input.KeyBackspace:
					c.emitTextCommand(input.TextCommandBackspace)
				case input.KeyEnter:
					c.emitTextCommand(input.TextCommandEnter)
				}
			}
			c.pressKey(key)
		}
		return 0
	case wmKeyUp, wmSysKeyUp:
		if key := mapVirtualKey(wParam, lParam); key != 0 {
			c.releaseKey(key)
		}
		return 0
	case wmSetFocus:
		c.keyboardFocused = true
		c.syncIME(false)
	case wmKillFocus:
		c.keyboardFocused = false
		c.syncIME(false)
		c.SetMouseCaptured(false)
		c.releaseKeys()
		c.releaseMouseButtons()
	case wmCancelMode:
		// WM_CANCELMODE also occurs while Windows changes button capture. The
		// explicit relative mouse capture remains valid until WM_CAPTURECHANGED.
		c.releaseMouseButtons()
	case wmCaptureChanged:
		if lParam != uintptr(c.window) {
			c.SetMouseCaptured(false)
		}
		c.releaseMouseButtons()
	case wmImeSetContext:
		if wParam != 0 && !c.wantsIME() {
			lParam = 0
		} else {
			lParam &^= iscShowUICompositionWindow
		}
	case wmImeStartComposition:
		if c.wantsIME() {
			c.emitTextComposition(input.TextComposition{Active: true})
		}
		return 0
	case wmImeComposition:
		if !c.wantsIME() {
			return 0
		}
		if lParam == 0 {
			c.emitTextComposition(input.TextComposition{})
			return 0
		}
		if lParam&gcsResultStr != 0 {
			c.emitIMEString(gcsResultStr, true)
		}
		if lParam&gcsCompStr != 0 {
			c.emitIMEString(gcsCompStr, false)
		}
		return 0
	case wmImeEndComposition:
		c.emitTextComposition(input.TextComposition{})
		return 0
	case wmChar:
		c.emitChar(wParam)
		return 0
	case wmUnichar:
		if wParam == unicodeNoChar {
			return 1
		}
		if r := rune(wParam); r >= 0x20 && r != 0x7f {
			c.emitTextInput(string(r))
		}
		return 0
	case wmSetCursor:
		// Preserve native titlebar and window-edge resize cursors.
		if hwnd(wParam) == c.window && uint16(lParam) == 1 && !c.mouseCaptured {
			c.setPointerCursor()
			return 1
		}
	case wmMouseMove:
		if c.mouseCaptured {
			return 0
		}
		x, y := mouseXY(lParam)
		x1, y1 := c.GetLogicalXY(x, y)
		c.mouseX, c.mouseY = x1, y1
		if c.onMouseMove != nil {
			c.onMouseMove(x1, y1)
		}
		return 0
	case wmMouseActivate:
		return maActivate
	case wmLButtonDown, wmRButtonDown, wmMButtonDown:
		if !c.mouseCaptured {
			setCapture(c.window)
		}
		x, y := mouseXY(lParam)
		x1, y1 := c.GetLogicalXY(x, y)
		c.pressMouse(mouseButton(message), x1, y1)
		return 0
	case wmLButtonUp, wmRButtonUp, wmMButtonUp:
		x, y := mouseXY(lParam)
		x1, y1 := c.GetLogicalXY(x, y)
		c.releaseMouse(mouseButton(message), x1, y1)
		if len(c.downMouse) == 0 && !c.mouseCaptured {
			releaseCapture()
		}
		return 0
	case wmMouseWheel:
		if c.onMouseWheel != nil {
			delta := int16((wParam >> 16) & 0xffff)
			c.onMouseWheel(0, float64(delta)/120.0)
		}
		return 0
	case wmDropFiles:
		c.handleDropFiles(wParam)
		return 0
	}

	return defWindowProcW(window, message, wParam, lParam)
}

func (c *Context) handleDropFiles(drop uintptr) {
	if drop == 0 {
		return
	}
	defer dragFinish(drop)
	position := point{}
	if !dragQueryPoint(drop, &position) {
		position = point{X: int32(c.mouseX), Y: int32(c.mouseY)}
	}
	x, y := c.GetLogicalXY(float64(position.X), float64(position.Y))
	c.emitDroppedFiles(drop, x, y)
}

func (c *Context) emitDroppedFiles(drop uintptr, x, y float64) {
	if c.onFilesDropped == nil {
		return
	}
	count := dragQueryFileW(drop, ^uint32(0), nil, 0)
	if count == 0 {
		return
	}
	files := make([]string, 0, count)
	for index := uint32(0); index < count; index++ {
		length := dragQueryFileW(drop, index, nil, 0)
		if length == 0 || length > 1<<20 {
			continue
		}
		buffer := make([]uint16, length+1)
		if dragQueryFileW(drop, index, &buffer[0], uint32(len(buffer))) == 0 {
			continue
		}
		if path := normalizeDroppedPath(syscall.UTF16ToString(buffer)); path != "" {
			files = append(files, path)
		}
	}
	if len(files) == 0 {
		return
	}
	c.onFilesDropped(x, y, files)
}

func (c *Context) pressKey(key input.KeyCode) {
	if c.downKeys == nil {
		c.downKeys = make(map[input.KeyCode]struct{})
	}
	c.downKeys[key] = struct{}{}
	if c.onKeydown != nil {
		c.onKeydown(key)
	}
}

func (c *Context) releaseKey(key input.KeyCode) {
	delete(c.downKeys, key)
	if c.onKeyup != nil {
		c.onKeyup(key)
	}
}

func (c *Context) releaseKeys() {
	for key := range c.downKeys {
		if c.onKeyup != nil {
			c.onKeyup(key)
		}
	}
	clear(c.downKeys)
}

func (c *Context) pressMouse(button input.MouseButton, x, y float64) {
	if c.downMouse == nil {
		c.downMouse = make(map[input.MouseButton]struct{})
	}
	c.downMouse[button] = struct{}{}
	c.mouseX, c.mouseY = x, y
	if c.onMouseDown != nil {
		c.onMouseDown(x, y, button)
	}
}

func (c *Context) releaseMouse(button input.MouseButton, x, y float64) {
	c.mouseX, c.mouseY = x, y
	if _, held := c.downMouse[button]; !held {
		return
	}
	delete(c.downMouse, button)
	if c.onMouseUp != nil {
		c.onMouseUp(x, y, button)
	}
}

func (c *Context) releaseMouseButtons() {
	for button := range c.downMouse {
		c.releaseMouse(button, c.mouseX, c.mouseY)
	}
}

func applyMaximizedWorkArea(target *minMaxInfo, info monitorInfo) {
	if target == nil {
		return
	}
	target.MaxPosition = point{X: info.Work.Left - info.Monitor.Left, Y: info.Work.Top - info.Monitor.Top}
	target.MaxSize = point{X: info.Work.Right - info.Work.Left, Y: info.Work.Bottom - info.Work.Top}
	target.MaxTrackSize = target.MaxSize
}

func createWindowIcon(img *image.RGBA) (hicon, error) {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	if width <= 0 || height <= 0 {
		return 0, errors.New("empty image")
	}

	var pixels unsafe.Pointer
	info := bitmapInfo{
		Header: bitmapInfoHeader{
			Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			Width:       int32(width),
			Height:      -int32(height),
			Planes:      1,
			BitCount:    32,
			Compression: biRGB,
			SizeImage:   uint32(width * height * 4),
		},
	}
	colorBitmap := createDIBSection(0, &info, 0, &pixels, 0, 0)
	if colorBitmap == 0 || pixels == nil {
		return 0, errors.New("CreateDIBSection failed")
	}
	defer deleteObject(handle(colorBitmap))

	colorBytes := rgbaToBGRA(img)
	copy(unsafe.Slice((*byte)(pixels), len(colorBytes)), colorBytes)

	maskStride := ((width + 31) / 32) * 4
	maskBits := make([]byte, maskStride*height)
	maskBitmap := createBitmap(int32(width), int32(height), 1, 1, unsafe.Pointer(&maskBits[0]))
	if maskBitmap == 0 {
		return 0, errors.New("CreateBitmap failed")
	}
	defer deleteObject(handle(maskBitmap))

	icon := createIconIndirect(&iconInfo{
		FIcon:    1,
		HbmMask:  maskBitmap,
		HbmColor: colorBitmap,
	})
	if icon == 0 {
		return 0, errors.New("CreateIconIndirect failed")
	}
	return icon, nil
}

func mouseXY(lParam uintptr) (float64, float64) {
	x := int16(lParam & 0xffff)
	y := int16((lParam >> 16) & 0xffff)
	return float64(x), float64(y)
}

func mouseButton(message uint32) input.MouseButton {
	switch message {
	case wmLButtonDown, wmLButtonUp:
		return input.MouseLeft
	case wmRButtonDown, wmRButtonUp:
		return input.MouseRight
	case wmMButtonDown, wmMButtonUp:
		return input.MouseMiddle
	default:
		return input.MouseNone
	}
}

func (c *Context) emitIMEString(kind uint32, committed bool) {
	if c.window == 0 {
		return
	}
	imc := immGetContext(c.window)
	if imc == 0 {
		return
	}
	defer immReleaseContext(c.window, imc)
	length := immGetCompositionStringW(imc, kind, nil, 0)
	if length <= 0 {
		if !committed {
			c.emitTextComposition(input.TextComposition{Active: true})
		}
		return
	}
	buffer := make([]uint16, int(length)/2)
	if len(buffer) == 0 {
		return
	}
	if immGetCompositionStringW(imc, kind, unsafe.Pointer(&buffer[0]), uint32(length)) <= 0 {
		return
	}
	text := string(utf16.Decode(buffer))
	if committed {
		c.emitTextInput(text)
		return
	}
	c.emitTextComposition(input.TextComposition{Text: text, Active: true})
}

func (c *Context) emitChar(wParam uintptr) {
	if wParam >= 0xd800 && wParam <= 0xdbff {
		c.highSurrogate = uint16(wParam)
		return
	}
	var r rune
	if wParam >= 0xdc00 && wParam <= 0xdfff {
		if c.highSurrogate != 0 {
			r = utf16.DecodeRune(rune(c.highSurrogate), rune(wParam))
		}
	} else {
		r = rune(wParam) & 0xffff
	}
	c.highSurrogate = 0
	if r >= 0x20 && r != 0x7f {
		c.emitTextInput(string(r))
	}
}

func (c *Context) applyTextInputConfig(previous, current input.TextInputConfig) {
	c.syncIME(previous.Revision != current.Revision)
}

func (c *Context) wantsIME() bool { return c.keyboardFocused && c.config.Active }

func (c *Context) syncIME(newSession bool) {
	active := c.wantsIME()
	if newSession || active != c.imeAssociated {
		c.highSurrogate = 0
		if c.imeAssociated {
			c.cancelComposition()
		}
	}
	if active != c.imeAssociated {
		var flags uint32
		if active {
			flags = iaceDefault
		}
		if !immAssociateContextEx(c.window, 0, flags) {
			return
		}
		c.imeAssociated = active
	}
	if active {
		c.positionIMECandidate(c.config.Caret)
	}
}

func (c *Context) positionIMECandidate(caret input.TextInputRect) {
	if c.window == 0 || caret.Height <= 0 {
		return
	}
	inputRect, ok := c.viewport.InputRect(float64(caret.X), float64(caret.Y), float64(max(caret.Width, 1)), float64(caret.Height))
	if !ok {
		return
	}
	left := int32(math.Round(inputRect.X))
	top := int32(math.Round(inputRect.Y))
	right := int32(math.Round(inputRect.X + inputRect.Width))
	bottom := int32(math.Round(inputRect.Y + inputRect.Height))

	imc := immGetContext(c.window)
	if imc == 0 {
		return
	}
	defer immReleaseContext(c.window, imc)
	immSetCandidateWindow(imc, &candidateForm{
		Style:        cfsExclude,
		CurrentPos:   point{X: left, Y: top},
		ExcludedArea: rect{Left: left, Top: top, Right: right, Bottom: bottom},
	})
}

func (c *Context) cancelComposition() {
	if c.window == 0 {
		return
	}
	imc := immGetContext(c.window)
	if imc != 0 {
		immNotifyIME(imc, niCompositionString, cpsCancel, 0)
		immReleaseContext(c.window, imc)
	}
	c.emitTextComposition(input.TextComposition{})
}

func mapVirtualKey(wParam, lParam uintptr) input.KeyCode {
	switch uint32(wParam) {
	case vkProcessKey:
		return 0
	case vkEscape:
		return input.KeyEscape
	case vkReturn:
		return input.KeyEnter
	case vkTab:
		return input.KeyTab
	case vkBack:
		return input.KeyBackspace
	case vkInsert:
		return input.KeyInsert
	case vkDelete:
		return input.KeyDelete
	case vkRight:
		return input.KeyRight
	case vkLeft:
		return input.KeyLeft
	case vkDown:
		return input.KeyDown
	case vkUp:
		return input.KeyUp
	case vkPrior:
		return input.KeyPageUp
	case vkNext:
		return input.KeyPageDown
	case vkHome:
		return input.KeyHome
	case vkEnd:
		return input.KeyEnd
	case vkCaps:
		return input.KeyCapsLock
	case vkScroll:
		return input.KeyScrollLock
	case vkNumLock:
		return input.KeyNumLock
	case vkPrint:
		return input.KeyPrintScreen
	case vkPause:
		return input.KeyPause
	case vkShift:
		if byte(lParam>>16) == 0x36 {
			return input.KeyRightShift
		}
		return input.KeyLeftShift
	case vkControl:
		if lParam&(1<<24) != 0 {
			return input.KeyRightControl
		}
		return input.KeyLeftControl
	case vkMenu:
		if lParam&(1<<24) != 0 {
			return input.KeyRightAlt
		}
		return input.KeyLeftAlt
	case vkLShift:
		return input.KeyLeftShift
	case vkRShift:
		return input.KeyRightShift
	case vkLControl:
		return input.KeyLeftControl
	case vkRControl:
		return input.KeyRightControl
	case vkLMenu:
		return input.KeyLeftAlt
	case vkRMenu:
		return input.KeyRightAlt
	case vkLWin:
		return input.KeyLeftSuper
	case vkRWin:
		return input.KeyRightSuper
	case vkApps:
		return input.KeyMenu
	}
	vk := uint32(wParam)
	if vk >= 'A' && vk <= 'Z' {
		return input.KeyCode(vk)
	}
	if vk >= '0' && vk <= '9' {
		return input.KeyCode(vk)
	}
	if vk >= 0x70 && vk <= 0x88 {
		return input.KeyCode(int(input.KeyF1) + int(vk-0x70))
	}
	return input.KeyCode(vk)
}

var (
	setProcessDpiAwarenessContext = user32DLL.NewProc("SetProcessDpiAwarenessContext")
	getDpiForSystem               = user32DLL.NewProc("GetDpiForSystem")
	getDpiForWindow               = user32DLL.NewProc("GetDpiForWindow")
	adjustWindowRectExForDpi      = user32DLL.NewProc("AdjustWindowRectExForDpi")
)

func enableHighDPIAwareness() {
	// An embedding host may already have selected the process DPI context.
	setProcessDpiAwarenessContext.Call(dpiPerMonitorV2)
}

func currentSystemDPI() uint32 {
	if dpi, _, _ := getDpiForSystem.Call(); dpi != 0 {
		return uint32(dpi)
	}
	return defaultDPI
}

func windowDPI(window hwnd) uint32 {
	if window != 0 {
		if dpi, _, _ := getDpiForWindow.Call(uintptr(window)); dpi != 0 {
			return uint32(dpi)
		}
	}
	return currentSystemDPI()
}

func adjustWindowRectForDPI(r *rect, style uint32, dpi uint32) {
	adjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(r)), uintptr(style), 0, 0, uintptr(dpi))
}

func scaleByDPI(size int, dpi uint32) int {
	if size <= 0 {
		return size
	}
	return int(math.Round(float64(size) * devicePixelRatioFromDPI(dpi)))
}

func devicePixelRatioFromDPI(dpi uint32) float64 {
	if dpi == 0 {
		return 1
	}
	return float64(dpi) / defaultDPI
}

func mustUTF16Ptr(s string) *uint16 {
	ptr, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return ptr
}

func (c *Context) IsFocused() bool { return c.window != 0 && getForegroundWindow() == c.window }
