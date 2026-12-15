package module

import (
	"time"

	"github.com/onix-engine/onix/window"
)

// Host provides platform capabilities without exposing the application world.
type Host struct {
	Context              *window.Context
	RequestRender        func()
	WakeAt               func(time.Time)
	RequestClose         func()
	Minimize             func()
	ToggleMaximize       func()
	ToggleFullscreen     func()
	SetWindowTitle       func(string)
	SetViewport          func(int, int)
	GetViewport          func() (int, int)
	SetWindowDragRegion  func(func(float64, float64) bool)
	SetWindowInputRegion func([]window.InputRegionRect)
	OnCloseRequested     func(func() bool)
	SetClipboardText     func(string, func(bool))
	SetMouseCaptured     func(bool) bool
	MouseCaptured        func() bool
	TakeMouseDelta       func() (float64, float64)
}

func (c *Context) Host() *Host { return c.runtime.options.Host }

// Keep optional dialogs off the module startup path so only callers link them.
func (h *Host) OpenFolder(options window.FileDialogOptions) (string, error) {
	if h == nil || h.Context == nil {
		return "", window.ErrFileDialogUnavailable
	}
	return h.Context.OpenFolder(options)
}

func (h *Host) OpenFile(options window.FileDialogOptions) (string, error) {
	if h == nil || h.Context == nil {
		return "", window.ErrFileDialogUnavailable
	}
	return h.Context.OpenFile(options)
}

func (h *Host) OpenFiles(options window.FileDialogOptions) ([]string, error) {
	if h == nil || h.Context == nil {
		return nil, window.ErrFileDialogUnavailable
	}
	return h.Context.OpenFiles(options)
}
