//go:build windows && cgo && onix_window_integration

package window

import (
	"runtime"
	"syscall"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/render"
)

func TestClosedWindowReleasesHandle(t *testing.T) {
	var isWindow func(hwnd) int32
	purego.RegisterLibFunc(&isWindow, user32DLL.Handle(), "IsWindow")
	for range 2 {
		c := NewContext(96, 96, "Window close regression", DefaultOptions())
		c.show()
		handle := c.window
		sendMessageW(handle, wmClose, 0, 0)
		c.Destroy()
		runtime.UnlockOSThread()
		if !c.shouldClose || c.shown || c.window != 0 || c.Device != nil || windowContexts[handle] != nil || isWindow(handle) != 0 {
			t.Fatal("closed window still owns a native window or rendering device")
		}
	}
}

func TestWindowIMEFollowsTextFocus(t *testing.T) {
	c := NewContext(96, 96, "IME focus regression", DefaultOptions())
	defer runtime.UnlockOSThread()
	defer c.Destroy()
	var setFocus func(hwnd) hwnd
	purego.RegisterLibFunc(&setFocus, user32DLL.Handle(), "SetFocus")
	checkIME := func(stage string, want bool) {
		t.Helper()
		imc := immGetContext(c.window)
		if imc != 0 {
			immReleaseContext(c.window, imc)
		}
		if got := imc != 0; got != want {
			t.Fatalf("%s: IME associated = %t, want %t", stage, got, want)
		}
	}

	checkIME("new window", false)
	c.show()
	setFocus(c.window)
	checkIME("focused window without an editor", false)
	config := input.TextInputConfig{Active: true, Revision: 1, Caret: input.TextInputRect{X: 12, Y: 20, Width: 1, Height: 16}}
	c.SetTextInputConfig(config)
	checkIME("focused text field", true)
	composition := input.TextComposition{}
	c.OnTextComposition(func(event input.TextComposition) { composition = event })
	sendMessageW(c.window, wmImeStartComposition, 0, 0)
	config.Caret.X++
	c.SetTextInputConfig(config)
	if !composition.Active {
		t.Fatal("moving the caret interrupted composition")
	}
	config.Revision++
	c.SetTextInputConfig(config)
	checkIME("switching text fields", true)
	if composition.Active {
		t.Fatal("new text field inherited the previous composition")
	}

	setFocus(0)
	checkIME("window lost focus", false)
	config.Revision++
	c.SetTextInputConfig(config)
	checkIME("switching fields in the background", false)
	setFocus(c.window)
	checkIME("window regained focus", true)

	c.SetTextInputConfig(input.TextInputConfig{Revision: config.Revision + 1})
	checkIME("leaving text field", false)
	setFocus(0)
	setFocus(c.window)
	checkIME("returning to a non-editable control", false)
}

// This opt-in test briefly displays two small test windows. It verifies real
// desktop composition after activation, rather than just alpha capability bits.
func TestRoundedWindowAlphaAfterActivation(t *testing.T) {
	var getDC func(hwnd) uintptr
	var releaseDC func(hwnd, uintptr) int32
	var getPixel func(uintptr, int32, int32) uint32
	var flushComposition func() int32
	var getActiveWindow func() hwnd
	purego.RegisterLibFunc(&getDC, user32DLL.Handle(), "GetDC")
	purego.RegisterLibFunc(&releaseDC, user32DLL.Handle(), "ReleaseDC")
	purego.RegisterLibFunc(&getPixel, gdi32.Handle(), "GetPixel")
	purego.RegisterLibFunc(&getActiveWindow, user32DLL.Handle(), "GetActiveWindow")
	purego.RegisterLibFunc(&flushComposition, syscall.NewLazyDLL("dwmapi.dll").Handle(), "DwmFlush")
	options := DefaultOptions()
	options.Decorations, options.CornerRadius = DecorationNone, 12
	context := NewContext(96, 96, "Window alpha regression", options)
	defer func() {
		context.Destroy()
		runtime.UnlockOSThread() // NewContext owns this thread until destruction.
	}()
	context.SetDecorations(DecorationNone)
	context.SetBorderVisible(false)
	context.SetResizable(true)

	// SS_BLACKRECT supplies a solid, system-colored backdrop behind all four
	// corners. Read its actual color instead of depending on the desktop theme.
	backdrop := createWindowExW(0x08000000|wsExToolWindow, mustUTF16Ptr("STATIC"), mustUTF16Ptr("Alpha test backdrop"),
		wsPopup|wsVisible|4, 30, 30, int32(context.Width+160), int32(context.Height+160), 0, 0, 0, nil)
	if backdrop == 0 {
		t.Fatal("create composition test backdrop")
	}
	defer destroyWindow(backdrop)
	setWindowPos(backdrop, hwndTopmost, 30, 30, 0, 0, swpNoSize|swpNoActivate)
	setWindowPos(context.window, hwndTopmost, 80, 80, 0, 0, swpNoSize|swpNoActivate)
	frames := 0
	if err := context.LoopGame(func() (bool, error) {
		if frames == 5 {
			flushComposition()
			if getActiveWindow() != context.window {
				t.Fatal("composition test window was not activated")
			}
			origin := point{}
			if !clientToScreen(context.window, &origin) {
				t.Fatal("locate composition test surface")
			}
			dc := getDC(0)
			if dc == 0 {
				t.Fatal("read composition test pixels")
			}
			defer releaseDC(0, dc)
			background := getPixel(dc, 40, 40)
			if background == 0xffffffff {
				t.Fatal("read composition test backdrop")
			}
			for _, corner := range [...]point{
				{}, {X: int32(context.Width - 1)}, {Y: int32(context.Height - 1)},
				{X: int32(context.Width - 1), Y: int32(context.Height - 1)},
			} {
				if color := getPixel(dc, origin.X+corner.X, origin.Y+corner.Y); color != background {
					t.Errorf("activated corner %+v = %#06x, want backdrop %#06x", corner, color, background)
				}
			}
			// Desktop color transforms can change channel intensity. Green must
			// remain visible and distinct from the neutral system backdrop.
			if body := getPixel(dc, origin.X+int32(context.Width/2), origin.Y+int32(context.Height/2)); body&0xff00ff != 0 || body&0xff00 == 0 {
				t.Errorf("surface body = %#06x, want opaque green", body)
			}
			context.shouldClose = true
			return false, nil
		}
		frames++
		return true, context.Device.Driver().BeginFrame(render.Color{G: 1, A: 1})
	}); err != nil {
		t.Fatal(err)
	}
}
