package onix

import (
	"sync"
	"time"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/scene"
)

type appIdleState struct {
	caretFrames    idleCaretPresenter
	deadline       time.Time
	caretDeadline  time.Time
	bufferDeadline time.Time
	version        uint64
	sync.Mutex
	enabled bool
	started bool
}

// An on-demand renderer can keep both caret phases in the window compositor.
// PrepareCaretFrame requests a regular render until the requested phase exists.
type idleCaretPresenter interface {
	PrepareCaretFrame(visible bool) bool
	DiscardCaretFrames()
}

// SetIdleEnabled allows an on-demand app to suspend its schedules between
// events. Custom time-driven systems must schedule WakeAt or disable idle.
func (app *App) SetIdleEnabled(enabled bool) {
	app.idle.Lock()
	app.idle.enabled = enabled
	app.idle.Unlock()
	app.RequestRender()
}

// WakeAt schedules one update at the earliest requested deadline. It can be
// called from another goroutine; ECS writes must stay on the app's loop thread.
func (app *App) WakeAt(deadline time.Time) {
	if deadline.IsZero() {
		app.RequestRender()
		return
	}
	app.idle.Lock()
	if app.idle.deadline.IsZero() || deadline.Before(app.idle.deadline) {
		app.idle.deadline = deadline
	}
	app.idle.Unlock()
	app.wakeLoop()
}

func (app *App) wakeLoop() {
	if context := app.wakeContext.Load(); context != nil {
		context.Wake()
	}
}

func (app *App) idleEligible() bool {
	if !app.idleEnabled() {
		return false
	}
	if app.moduleRuntime != nil {
		app.moduleRuntime.SyncScopes()
	}
	for _, count := range app.idleTaskCounts {
		if count == nil {
			break
		}
		if count(app.World) != 0 {
			return false
		}
	}
	return (app.moduleRuntime == nil || !app.moduleRuntime.NeedsTick()) &&
		(app.uiLayoutPending == nil || !app.uiLayoutPending(app.World)) &&
		(app.htmlNeedsFrame == nil || !app.htmlNeedsFrame(app.World))
}

// Each optional system installs its own task counter once, keeping unused
// solvers and effects out of the app loop's static call graph.
func (app *App) addIdleTaskCounter(count func(*ecs.World) int) {
	for i := range app.idleTaskCounts {
		if app.idleTaskCounts[i] == nil {
			app.idleTaskCounts[i] = count
			return
		}
	}
	panic("onix: idle task counter capacity exceeded")
}

func (app *App) idleEnabled() bool {
	app.idle.Lock()
	enabled := app.idle.enabled
	app.idle.Unlock()
	return enabled && app.renderMode == RenderOnDemand
}

func (app *App) pendingFrame() bool {
	request, _ := app.World.GetResource[*scene.RenderRequest]()
	state, _ := app.World.GetResource[*input.State]()
	return app.renderRequested.Load() || request.Pending() || state.HasPendingEvents() ||
		(app.Context != nil && app.Context.FrameRequested()) || app.World.MutationVersion() != app.idle.version
}

func (app *App) idleWake(now time.Time) (sleep, caretOnly bool) {
	if !app.idleEligible() || !app.idle.started || app.pendingFrame() {
		return false, false
	}
	app.idle.Lock()
	defer app.idle.Unlock()
	if deadline := app.nextIdleDeadline(); deadline.IsZero() || now.Before(deadline) {
		return true, false
	}
	caretDue := !app.idle.caretDeadline.IsZero() && !now.Before(app.idle.caretDeadline)
	return false, caretDue && (app.idle.deadline.IsZero() || now.Before(app.idle.deadline))
}

func (app *App) discardCaretFrames() {
	if presenter := app.idle.caretFrames; presenter != nil {
		presenter.DiscardCaretFrames()
		app.idle.caretFrames = nil
	}
}

func (app *App) presentIdleCaret() bool {
	presenter, ok := graphics.DeviceFor(app.World).Driver().(idleCaretPresenter)
	if ok && app.idleEligible() {
		// An update may move focus or start an animation on the blink deadline.
		if _, blinking := app.uiCaretBlinkDelay(app.World); blinking {
			app.idle.caretFrames = presenter
			return presenter.PrepareCaretFrame(app.uiCaretVisible(app.World))
		}
	}
	app.discardCaretFrames()
	return false
}

func (app *App) takeWakeDeadline(now time.Time) {
	app.idle.Lock()
	if !app.idle.deadline.IsZero() && !now.Before(app.idle.deadline) {
		app.idle.deadline = time.Time{}
		app.renderRequested.Store(true)
	}
	app.idle.Unlock()
}

func (app *App) recordIdleFrame() {
	if app.idleEnabled() && app.uiCaretBlinkDelay != nil {
		deadline := time.Time{}
		if delay, blinking := app.uiCaretBlinkDelay(app.World); blinking {
			deadline = app.currentTime().Add(delay)
		}
		app.idle.Lock()
		app.idle.caretDeadline = deadline
		app.idle.Unlock()
	}
	app.idle.started = true
	app.idle.version = app.World.MutationVersion()
}

func (app *App) idleDeadline() (time.Time, bool) {
	if !app.idleEligible() || !app.idle.started || app.pendingFrame() {
		return time.Time{}, false
	}
	app.idle.Lock()
	deadline := app.nextIdleDeadline()
	app.idle.Unlock()
	return deadline, true
}

// Caller holds the idle mutex; caret deadlines belong to the loop thread.
func (app *App) nextIdleDeadline() time.Time {
	deadline := app.idle.deadline
	if buffers := app.idle.bufferDeadline; !buffers.IsZero() && (deadline.IsZero() || buffers.Before(deadline)) {
		deadline = buffers
	}
	if caret := app.idle.caretDeadline; !caret.IsZero() && (deadline.IsZero() || caret.Before(deadline)) {
		deadline = caret
	}
	return deadline
}

const idleBufferTrimDelay = 2 * time.Second

func (app *App) scheduleIdleBufferTrim(now time.Time) {
	if !app.idleEnabled() {
		return
	}
	device := graphics.DeviceFor(app.World)
	if !device.SupportsIdleBufferTrim() {
		return
	}
	// A single Metal frame retains its in-flight resources until the next
	// submission or trim. A second frame restores the normal reuse window.
	metal := device.RendererInfo().Backend == "Metal"
	app.idle.Lock()
	delay := idleBufferTrimDelay
	if metal && app.idle.bufferDeadline.IsZero() {
		delay = 500 * time.Millisecond
	}
	app.idle.bufferDeadline = now.Add(delay)
	app.idle.Unlock()
}
func (app *App) trimIdleBuffers(now time.Time) error {
	app.idle.Lock()
	deadline := app.idle.bufferDeadline
	if deadline.IsZero() || now.Before(deadline) {
		app.idle.Unlock()
		return nil
	}
	app.idle.bufferDeadline = time.Time{}
	app.idle.Unlock()
	return graphics.DeviceFor(app.World).TrimIdleBuffers()
}
