//go:build cgo && (windows || (darwin && !ios) || (linux && !android && !openharmony && !onix_drm))

package onix

import (
	"errors"

	"github.com/onix-engine/onix/window"
)

// Application owns multiple native windows in one desktop application instance.
// Add and BetweenFrames run on the UI thread, outside individual window frames.
type Application struct {
	BetweenFrames func() error
	// OnReopen runs on the UI thread when macOS reopens a windowless
	// application in RunWithTray. Use Add to create the main window.
	// Existing windows are restored by AppKit without calling OnReopen.
	OnReopen func()
	loop     window.EventLoop
}

func (a *Application) Add(app *App, closed func()) error {
	if app == nil || app.Context == nil {
		return errors.New("window context is nil")
	}
	app.wakeContext.Store(app.Context)
	app.Context.ActivateRender()
	app.bindInputEvents()
	app.ensureECSResources()
	app.syncViewportState()
	app.Context.SetIdleDeadline(app.idleDeadline)
	a.loop.Add(app.Context, app.Step, func() {
		app.Destroy()
		if closed != nil {
			closed()
		}
	})
	return nil
}

func (a *Application) Run() error {
	a.loop.BetweenFrames = a.BetweenFrames
	return a.loop.Run()
}

// RunWithTray runs all windows and a shared system tray on the UI thread.
func (a *Application) RunWithTray(tray window.SystemTray) error {
	a.loop.BetweenFrames = a.BetweenFrames
	a.loop.OnReopen = a.OnReopen
	return a.loop.RunWithTray(tray)
}

// RunWithTray runs this window with a system tray. With no window it runs
// the tray alone. Tray.Quit also closes any remaining windows.
func (app *App) RunWithTray(tray window.SystemTray) error {
	var application Application
	if app.Context != nil {
		if err := application.Add(app, nil); err != nil {
			return err
		}
	}
	return application.RunWithTray(tray)
}

func (a *Application) Close() { a.loop.Close() }
