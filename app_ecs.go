package onix

import (
	"errors"
	"slices"
	"time"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/scene"
)

type Stage string

const (
	StageStartup               Stage = "startup"
	StageInputPreprocess       Stage = "input_preprocess"
	StageInputGlobal           Stage = "input_global"
	StageInputGUI              Stage = "input_gui"
	StageInputShortcut         Stage = "input_shortcut"
	StageInputUnhandled        Stage = "input_unhandled"
	StagePreUpdate             Stage = "pre_update"
	StageBeforeFixedUpdateLoop Stage = "before_fixed_update_loop"
	StageFixedFirst            Stage = "fixed_first"
	StageModuleEvents          Stage = "module_events"
	StageFixedPreUpdate        Stage = "fixed_pre_update"
	StageFixedUpdate           Stage = "fixed_update"
	StageFixedPostUpdate       Stage = "fixed_post_update"
	StageFixedLast             Stage = "fixed_last"
	StageAfterFixedUpdateLoop  Stage = "after_fixed_update_loop"
	StageUpdate                Stage = "update"
	StagePostUpdate            Stage = "post_update"
	StageFrameStart            Stage = "frame_start"
	StageFrameUpdate           Stage = "frame_update"
	StageFrameEnd              Stage = "frame_end"
	StageRender                Stage = "render"
)

var (
	inputStages = [...]Stage{
		StageInputPreprocess, StageInputGlobal, StageInputGUI, StageInputShortcut, StageInputUnhandled,
		StageFrameStart, StageBeforeFixedUpdateLoop,
	}
	tickStages = [...]Stage{
		StagePreUpdate, StageFixedFirst, StageModuleEvents, StageFixedPreUpdate, StageFixedUpdate,
		StageFixedPostUpdate, StageFixedLast, StageUpdate, StagePostUpdate,
	}
	frameStages = [...]Stage{StageAfterFixedUpdateLoop, StageFrameUpdate, StageFrameEnd}
)

// AddSystem registers a system on the application's single world. Update and
// fixed stages run once per tick. Input and frame stages run once per awake frame.
func (app *App) AddSystem(stage Stage, config ecs.SystemConfig) error {
	if stage != StageStartup && stage != StageRender && !slices.Contains(inputStages[:], stage) &&
		!slices.Contains(tickStages[:], stage) && !slices.Contains(frameStages[:], stage) {
		return errors.New("onix: unknown system stage")
	}
	if err := app.schedule(stage).Add(config); err != nil {
		return err
	}
	app.RequestRender()
	return nil
}

func (app *App) AddSystems(stage Stage, configs ...ecs.SystemConfig) error {
	for _, config := range configs {
		if err := app.AddSystem(stage, config); err != nil {
			return err
		}
	}
	return nil
}

// Schedule exposes a stage for configuration before the first Step.
func (app *App) Schedule(stage Stage) *ecs.Schedule {
	return app.schedule(stage)
}

func (app *App) Run() error {
	if app.Context == nil {
		return errors.New("window context is nil; call SetWindowSize before Run")
	}
	if appRunOwnsLifecycle() {
		defer app.Destroy()
	}
	app.wakeContext.Store(app.Context)
	app.Context.ActivateRender()

	if app.launch == nil {
		app.bindInputEvents()
	}
	app.ensureECSResources()
	app.syncViewportState()
	app.Context.SetIdleDeadline(app.idleDeadline)
	return app.LoopGame(app.Step)
}

func (app *App) Frame() error {
	_, err := app.Step()
	return err
}

func (app *App) Step() (bool, error) {
	if app == nil {
		return false, nil
	}
	var invalidated bool
	if app.Context != nil {
		app.Context.ActivateRender()
		vw, vh := app.Context.GetViewport()
		graphics.BindFrame(app.World, app.Context.Canvas2D(vw, vh))
		invalidated = app.Context.TakeFrameRequest()
		if invalidated {
			app.renderRequested.Store(true)
		}
	}
	if app.launch != nil {
		app.syncViewportState()
		ready, drawn, err := app.launch.advance(app, invalidated)
		if !ready || err != nil {
			return drawn, err
		}
	}
	app.ensureECSResources()
	if err := app.runStartupSchedule(); err != nil {
		return false, err
	}
	app.syncViewportState()
	now := app.currentTime()
	if err := app.trimIdleBuffers(now); err != nil {
		return false, err
	}
	sleep, caretOnly := app.idleWake(now)
	if sleep {
		return false, nil
	}
	if !caretOnly {
		app.discardCaretFrames()
	}
	if app.idleEnabled() {
		app.renderRequested.Store(true)
	}
	app.takeWakeDeadline(now)
	frameStart := beginFrameStats()
	if err := app.runMainFrame(now); err != nil {
		return false, err
	}
	if request, ok := app.World.GetResource[*scene.RenderRequest](); ok && request.Take() {
		app.renderRequested.Store(true)
	}
	defer app.recordIdleFrame()
	defer app.World.Maintain()
	renders, first := app.renderPacer.steps(now)
	if renders == 0 {
		return false, nil
	}
	if app.renderMode == RenderOnDemand && !first && !app.renderRequested.Load() {
		return false, nil
	}
	app.renderRequested.Swap(false)
	if caretOnly && app.presentIdleCaret() {
		return false, nil
	}
	renderStart := beginFrameStats()
	if err := app.renderFrame(); err != nil {
		app.discardCaretFrames()
		app.renderRequested.Store(true)
		return false, err
	}
	app.scheduleIdleBufferTrim(now)
	endFrameStats(frameStart, renderStart)
	return true, nil
}

func (app *App) runMainFrame(now time.Time) error {
	clock, ok := app.World.GetResource[*scene.Time]()
	if !ok || clock == nil {
		return nil
	}
	clock.Advance(now)
	if err := app.runStages(inputStages[:]); err != nil {
		return err
	}
	app.collectTickInput()
	fixed := app.ensureFixedTime()
	steps := app.tickClock.steps(clock.Delta, fixed.Timestep, fixed.Frame == 0 || app.viewportChanged)
	app.viewportChanged = false
	if steps > 0 {
		if err := app.runTicks(clock, fixed, steps); err != nil {
			return err
		}
	}
	// Nearest-tick rounding centers the interpolation interval on zero.
	fixed.Overstep = min(fixed.Timestep, max(0, app.tickClock.balance+fixed.Timestep/2))
	if err := app.runStages(frameStages[:]); err != nil {
		return err
	}
	if state := app.ecsInput(); state != nil {
		scene.SyncPointerCursor2D(app.World)
		if app.Context != nil {
			app.Context.SetTextInputConfig(state.TextInputConfig())
			app.Context.SetCursor(state.Cursor())
		}
		state.EndFrame()
	}
	// A high-refresh display may draw several frames between ticks. Keep
	// messages available until every tick reader has had a chance to run.
	if steps > 0 {
		app.World.AdvanceMessages()
	}
	return nil
}

// Read after all input stages so focused controls can consume keys before
// they reach game logic, even on frames with no tick.
func (app *App) collectTickInput() {
	state, _ := app.World.GetResource[*input.State]()
	for event := range app.tickInputEvents.All(app.World) {
		if app.tickInput == nil {
			app.tickInput = input.NewState()
		}
		if state.EventConsumed(event.Seq) {
			app.tickInput.ConsumeEvent(event.Seq)
			// Focus can change while a button is held. Always release it.
			if event.Kind != input.EventKeyUp && event.Kind != input.EventMouseUp && event.Kind != input.EventTouchEnd {
				continue
			}
		}
		app.tickInput.ApplyEvent(*event)
	}
}

func (app *App) runTicks(clock *scene.Time, fixed *scene.FixedTime, steps int) error {
	frame := *clock
	defer func() { *clock = frame }()
	// The UI observes input once per frame. Logic observes the accumulated
	// edges on its first tick, then just the held buttons during catch-up.
	if app.tickInput != nil {
		slot := app.World.GetResourceMut[*input.State]()
		frameInput := *slot
		*slot = app.tickInput
		defer func() { *slot = frameInput }()
	}
	step := fixed.Timestep
	for range steps {
		fixed.Frame++
		fixed.Delta = step
		fixed.Elapsed += step
		clock.Set(step, fixed.Elapsed, fixed.Frame)
		if err := app.runStages(tickStages[:]); err != nil {
			return err
		}
		if app.tickInput != nil {
			app.tickInput.EndFrame()
		}
	}
	return nil
}

func (app *App) runStages(stages []Stage) error {
	for _, stage := range stages {
		schedule := app.schedule(stage)
		if schedule.Len() == 0 {
			continue
		}
		if app.moduleRuntime != nil {
			app.moduleRuntime.SyncScopes()
		}
		if err := schedule.Run(app.World); err != nil {
			return err
		}
	}
	return nil
}

func (app *App) renderFrame() error {
	if app.moduleRuntime != nil {
		app.moduleRuntime.SyncScopes()
		previous := app.World.SetQueryScope(app.moduleRuntime.RenderScope())
		defer app.World.SetQueryScope(previous)
	}
	graphics.DeviceFor(app.World).ResetStatistics()
	if ctx := graphics.CanvasFor(app.World); ctx != nil {
		ctx.ResetViewMatrix()
		ctx.ResetProjectionMatrix()
	}
	renderErr := app.schedule(StageRender).Run(app.World)
	if ctx := graphics.CanvasFor(app.World); ctx != nil {
		return errors.Join(renderErr, ctx.FinishFrame())
	}
	return renderErr
}

func (app *App) currentTime() time.Time {
	if app == nil || app.now == nil {
		return time.Now()
	}
	return app.now()
}

func (app *App) schedule(stage Stage) *ecs.Schedule {
	if app == nil {
		return ecs.NewSchedule(string(stage))
	}
	if app.schedules == nil {
		app.schedules = newScheduleMap()
	}
	schedule := app.schedules[stage]
	if schedule == nil {
		schedule = ecs.NewSchedule(string(stage))
		app.schedules[stage] = schedule
	}
	return schedule
}

func (app *App) ensureECSResources() {
	if app == nil {
		return
	}
	if app.World == nil {
		app.World = ecs.NewWorld()
	}
	app.ensureInputSystem()
	state, ok := app.World.GetResource[*input.State]()
	if !ok {
		state = input.NewState()
		app.World.InsertResource(state)
	}
	if state != nil && app.Context != nil {
		if app.clipboardContext != app.Context || app.clipboardState != state {
			state.SetClipboard(app.Context.SetClipboardText, app.Context.ClipboardText)
			app.clipboardContext = app.Context
			app.clipboardState = state
		}
	}
	if _, ok := app.World.GetResource[*scene.Time](); !ok {
		app.World.InsertResource(scene.NewTime())
	}
	if _, ok := app.World.GetResource[*scene.RenderRequest](); !ok {
		app.World.InsertResource(scene.NewRenderRequest(app.wakeLoop))
	}
	if fixedTime, ok := app.World.GetResource[*scene.FixedTime](); ok && fixedTime != nil {
		app.fixedTime = fixedTime
		return
	}
	app.World.InsertResource(app.ensureFixedTime())
}

func (app *App) ensureInputSystem() {
	if app == nil || app.inputSystemInstalled {
		return
	}
	if err := app.schedule(StageInputPreprocess).Add(ecs.SystemConfig{
		Name:   "process_input_events",
		System: app.processInputEvents,
	}); err == nil {
		app.inputSystemInstalled = true
	}
}

func processInputEvents(context *ecs.SystemContext) error {
	return processInputEventsWithHandlers(context, nil)
}

func (app *App) processInputEvents(context *ecs.SystemContext) error {
	if app == nil {
		return processInputEvents(context)
	}
	return processInputEventsWithHandlers(context, &app.inputHandlers)
}

func processInputEventsWithHandlers(context *ecs.SystemContext, handlers *[input.PhaseUnhandled + 1][]func(*input.Dispatch)) error {
	if context == nil || context.World == nil {
		return nil
	}
	state, ok := context.World.GetResource[*input.State]()
	if !ok || state == nil {
		return nil
	}
	events := state.DrainEvents()
	if len(events) == 0 {
		return nil
	}
	defer state.ReleaseEvents()
	dispatch := context.Local[input.Dispatch, input.Dispatch]()
	for _, event := range events {
		state.ApplyEvent(event)
		context.World.WriteMessage(event)
		*dispatch = input.Dispatch{Event: event}
		for phase := input.PhaseGlobal; handlers != nil && phase <= input.PhaseUnhandled; phase++ {
			dispatch.Phase = phase
			for _, handler := range handlers[phase] {
				handler(dispatch)
				if dispatch.Handled {
					state.ConsumeEvent(event.Seq)
					break
				}
			}
			if dispatch.Handled {
				break
			}
		}
		if inputEvent, ok := scene.InputEventFromPlatform(event); ok {
			inputEvent.Handled = dispatch.Handled
			context.World.WriteMessage(inputEvent)
		}
	}
	*dispatch = input.Dispatch{}
	return nil
}

func (app *App) ensureFixedTime() *scene.FixedTime {
	if app.fixedTime == nil {
		app.fixedTime = scene.NewFixedTime(time.Second / time.Duration(DefaultTargetTPS))
	}
	return app.fixedTime
}

func (app *App) runStartupSchedule() error {
	if app == nil || app.startupRan {
		return nil
	}
	if err := app.schedule(StageStartup).Run(app.World); err != nil {
		return err
	}
	app.startupRan = true
	return nil
}

func (app *App) syncViewportState() {
	if app == nil || app.Context == nil {
		return
	}
	vw, vh := app.GetViewport()
	if app.contextWidth != app.Context.Width || app.contextHeight != app.Context.Height || app.viewportWidth != vw || app.viewportHeight != vh {
		app.viewportChanged = true
		app.contextWidth = app.Context.Width
		app.contextHeight = app.Context.Height
		app.viewportWidth = vw
		app.viewportHeight = vh
		app.RequestRender()
	}
	canvas := app.Context.Canvas2D(vw, vh)
	graphics.BindFrame(app.World, canvas)
	rasterScale := 1.0
	if vw > 0 && vh > 0 {
		rasterScale = min(float64(app.Context.Width)/float64(vw), float64(app.Context.Height)/float64(vh))
	}
	deviceScale := min(app.Context.DevicePixelRatio(), app.windowOptions.MaxDevicePixelRatio) * app.windowOptions.RenderScale
	if rasterScale < deviceScale {
		rasterScale = deviceScale
	}
	if rasterScale <= 0 {
		rasterScale = 1
	}
	canvas.SetRasterScale(rasterScale)
	viewport := scene.ViewportSize{Width: float32(vw), Height: float32(vh), ScaleFactor: 1}
	if previous, ok := app.World.GetResource[scene.ViewportSize](); !ok || previous != viewport {
		app.World.InsertResource(viewport)
	} else if version, _ := app.World.ComponentRevision[scene.Camera](); version == app.cameraVersion {
		return
	}
	for _, access := range app.World.Query[scene.Camera]().All {
		camera := *access.Ref()
		camera.UpdateViewport(vw, vh)
		if camera != *access.Ref() {
			*access.Mut() = camera
		}
	}
	app.cameraVersion, _ = app.World.ComponentRevision[scene.Camera]()
}

func (app *App) ecsInput() *input.State {
	if app == nil {
		return nil
	}
	app.ensureECSResources()
	state, _ := app.World.GetResource[*input.State]()
	return state
}

func newScheduleMap() map[Stage]*ecs.Schedule {
	schedules := make(map[Stage]*ecs.Schedule, len(inputStages)+len(frameStages)+len(tickStages)+2)
	for _, stages := range [][]Stage{inputStages[:], tickStages[:], frameStages[:]} {
		for _, stage := range stages {
			schedules[stage] = ecs.NewSchedule(string(stage))
		}
	}
	schedules[StageStartup] = ecs.NewSchedule(string(StageStartup))
	schedules[StageRender] = ecs.NewSchedule(string(StageRender))
	return schedules
}
