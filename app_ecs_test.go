package onix

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/scene"
)

func TestRouteMouseDownKeepsWindowDragOutOfInputState(t *testing.T) {
	state := input.NewState()
	if !routeMouseDown(state, input.MouseLeft, 120, 16, func(x, y float64) bool { return true }) {
		t.Fatal("expected window drag to start")
	}
	if pointer := state.Pointer(); pointer.Down || pointer.Pressed {
		t.Fatalf("window drag leaked into pointer state: %+v", pointer)
	}

	if routeMouseDown(state, input.MouseLeft, 40, 80, func(x, y float64) bool { return false }) {
		t.Fatal("unexpected window drag")
	}
	if pointer := state.Pointer(); !pointer.Down || !pointer.Pressed {
		t.Fatalf("client click did not reach pointer state: %+v", pointer)
	}
}

func TestProcessInputEventsDerivesStateAndWritesMessages(t *testing.T) {
	world := ecs.NewWorld()
	state := input.NewState()
	world.InsertResource(state)
	state.Enqueue(input.Event{Kind: input.EventKeyDown, Key: input.KeyA})
	state.Enqueue(input.Event{Kind: input.EventTextInput, Text: "hello"})

	if err := processInputEvents(&ecs.SystemContext{World: world}); err != nil {
		t.Fatalf("process input events: %v", err)
	}
	edits := state.TextEdits()
	if !state.KeyPressed(input.KeyA) || len(edits) != 1 || edits[0].Text != "hello" {
		t.Fatalf("input state was not derived: key=%v edits=%+v", state.KeyPressed(input.KeyA), edits)
	}
	events := (&ecs.MessageReader[input.Event]{}).ReadInto(world, nil)
	if len(events) != 2 || events[0].Kind != input.EventKeyDown || events[1].Kind != input.EventTextInput {
		t.Fatalf("unexpected input messages: %#v", events)
	}
	unified := (&ecs.MessageReader[scene.InputEvent]{}).ReadInto(world, nil)
	if len(unified) != 2 || unified[0].Kind != scene.InputEventKeyDown || unified[0].Key != input.KeyA ||
		unified[1].Kind != scene.InputEventTextInput || unified[1].Text != "hello" {
		t.Fatalf("unexpected unified input messages: %#v", unified)
	}
}

func TestProcessInputEventsPublishesFileDrops(t *testing.T) {
	world := ecs.NewWorld()
	state := input.NewState()
	world.InsertResource(state)
	state.Enqueue(input.Event{Kind: input.EventFilesDropped, X: 8, Y: 12, File: "/tmp/example.txt"})

	if err := processInputEvents(&ecs.SystemContext{World: world}); err != nil {
		t.Fatalf("process input events: %v", err)
	}
	events := (&ecs.MessageReader[input.Event]{}).ReadInto(world, nil)
	if len(events) != 1 || events[0].Kind != input.EventFilesDropped || events[0].File != "/tmp/example.txt" || events[0].X != 8 || events[0].Y != 12 {
		t.Fatalf("unexpected file drop message: %#v", events)
	}
}

func TestInputHandlerConsumesLaterPhases(t *testing.T) {
	app := NewApp()
	state := input.NewState()
	app.World.InsertResource(state)
	phases := []input.Phase{}
	app.AddInputHandler(input.PhaseGlobal, func(dispatch *input.Dispatch) {
		phases = append(phases, dispatch.Phase)
		dispatch.Consume()
	})
	app.AddInputHandler(input.PhaseGUI, func(dispatch *input.Dispatch) {
		phases = append(phases, dispatch.Phase)
	})
	state.Enqueue(input.Event{Kind: input.EventKeyDown, Key: input.KeyEscape})
	app.ensureInputSystem()
	if err := app.schedule(StageInputPreprocess).Run(app.World); err != nil {
		t.Fatalf("process input handlers: %v", err)
	}
	if len(phases) != 1 || phases[0] != input.PhaseGlobal {
		t.Fatalf("unexpected input phases: %#v", phases)
	}
	event := (&ecs.MessageReader[input.Event]{}).ReadInto(app.World, nil)[0]
	if !state.EventConsumed(event.Seq) {
		t.Fatal("handled input event was not recorded")
	}
}

func TestAppFrameDoesNotAllocateAfterWarmup(t *testing.T) {
	app := NewApp()
	app.SetTargetFPS(DefaultTargetTPS)
	if err := app.InstallSystems[UITextInput](); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(0, 0)
	app.now = func() time.Time { return now }
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}

	if allocations := testing.AllocsPerRun(100, func() {
		now = now.Add(time.Second / DefaultTargetTPS)
		if err := app.Frame(); err != nil {
			t.Fatal(err)
		}
	}); allocations != 0 {
		t.Fatalf("app frame allocated %.0f objects, want 0", allocations)
	}
}

func TestAppTickInputDoesNotAllocateDuringCatchUp(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	now := time.Unix(0, 0)
	app.now = func() time.Time { return now }
	var ticks int
	if err := app.AddSystem(StageUpdate, ecs.SystemConfig{Name: "move", System: func(ctx *ecs.SystemContext) error {
		ticks++
		state, _ := ctx.World.GetResource[*input.State]()
		if state.Pointer().X != 42 {
			t.Fatal("missing mouse position")
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	frame := func() {
		app.enqueueInput(input.Event{Kind: input.EventMouseMove, X: 42})
		now = now.Add(2 * app.fixedTime.Timestep)
		if err := app.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	for range 4 {
		frame()
	}
	ticks = 0
	if allocations := testing.AllocsPerRun(100, frame); allocations != 0 {
		t.Fatalf("input and catch-up allocated %v objects per frame", allocations)
	}
	if ticks != 202 { // Two ticks per frame, including the AllocsPerRun warm-up.
		t.Fatalf("got %d ticks", ticks)
	}
}

func TestUIHTMLInstallsTextInputRuntime(t *testing.T) {
	app := NewApp()
	if err := app.InstallSystems[UIHTML](); err != nil {
		t.Fatal(err)
	}
	if !app.hasSystemSet(systemSetUIHTML) || !app.hasSystemSet(systemSetUITextInput) {
		t.Fatal("UI HTML did not install its text-input dependency")
	}
	if app.hasSystemSet(systemSetUIWidgets) {
		t.Fatal("UI HTML installed native widgets")
	}
	if err := app.InstallSystems[UITextInput](); err != nil {
		t.Fatal(err)
	}
	if !app.hasSystemSet(systemSetUIWidgets) {
		t.Fatal("explicit native text input did not install its widgets")
	}
}

func TestUIMarkdownInstallsHTMLRuntime(t *testing.T) {
	app := NewApp()
	if err := app.InstallSystems[UIMarkdown[testMarkdownRuntime]](); err != nil {
		t.Fatal(err)
	}
	if !app.hasSystemSet(systemSetUIMarkdown) || !app.hasSystemSet(systemSetUIHTML) || !app.hasSystemSet(systemSetUITextInput) {
		t.Fatal("UI Markdown did not install its HTML runtime dependency")
	}
	if app.hasSystemSet(systemSetUIWidgets) {
		t.Fatal("UI Markdown installed native widgets")
	}
}

type testMarkdownRuntime struct{}

func (testMarkdownRuntime) InstallMarkdown(app *App) error {
	return app.InstallSystems[UIHTML]()
}

func TestWebViewInstallDefersBackendUntilWindowContext(t *testing.T) {
	app := NewApp()
	if err := app.InstallSystems[WebView](); err != nil {
		t.Fatal(err)
	}
	if !app.hasSystemSet(systemSetWebView) || app.webViewBeforeResize == nil || app.webViewAfterResize == nil {
		t.Fatal("WebView system did not register its optional lifecycle hooks")
	}
	if _, ok := app.World.GetResource[*scene.WebViewRuntime](); ok {
		t.Fatal("WebView backend was initialized before the window context")
	}
	if err := app.InstallSystems[WebView](); err != nil {
		t.Fatal(err)
	}
}

func TestAppLoopRateUsesRenderRate(t *testing.T) {
	app := NewApp()
	if got := app.loopRate(); got != 0 {
		t.Fatalf("expected platform pacing, got %d FPS", got)
	}
	app.SetRenderMode(RenderOnDemand)
	if got := app.loopRate(); got != 60 {
		t.Fatalf("expected on-demand pacing at 60 TPS, got %d", got)
	}
	app.SetTargetTPS(50)
	if got := app.loopRate(); got != 50 {
		t.Fatalf("expected on-demand pacing at 50 TPS, got %d", got)
	}
	app.SetTargetFPS(30)
	app.SetTargetTPS(60)
	if got := app.loopRate(); got != 30 {
		t.Fatalf("expected loop rate 30, got %d", got)
	}

	app.SetTargetFPS(120)
	app.SetTargetTPS(20)
	if got := app.loopRate(); got != 120 {
		t.Fatalf("expected loop rate 120, got %d", got)
	}
	app.SetTargetFPS(0)
	app.SetRenderMode(RenderAlways)
	if got := app.loopRate(); got != 0 {
		t.Fatalf("expected platform pacing after removing cap, got %d", got)
	}
}

func TestAppSerialTickAndFrameOrder(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	now := time.Unix(100, 0)
	app.now = func() time.Time { return now }
	var got []Stage
	before := []Stage{StageInputPreprocess, StageInputGlobal, StageInputGUI, StageInputShortcut, StageInputUnhandled, StageFrameStart, StageBeforeFixedUpdateLoop}
	tick := []Stage{StagePreUpdate, StageFixedFirst, StageModuleEvents, StageFixedPreUpdate, StageFixedUpdate, StageFixedPostUpdate, StageFixedLast, StageUpdate, StagePostUpdate}
	after := []Stage{StageAfterFixedUpdateLoop, StageFrameUpdate, StageFrameEnd, StageRender}
	for _, stages := range [][]Stage{{StageStartup}, before, tick, after} {
		for _, stage := range stages {
			if err := app.AddSystem(stage, ecs.SystemConfig{Name: string(stage), System: func(ctx *ecs.SystemContext) error {
				if ctx.World != app.World {
					t.Fatalf("%s used another world", stage)
				}
				got = append(got, stage)
				return nil
			}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(delta time.Duration, count int, first bool) {
		t.Helper()
		got = got[:0]
		now = now.Add(delta)
		if rendered, err := app.Step(); err != nil || !rendered {
			t.Fatalf("rendered=%v err=%v", rendered, err)
		}
		var want []Stage
		if first {
			want = append(want, StageStartup)
		}
		want = append(want, before...)
		for range count {
			want = append(want, tick...)
		}
		want = append(want, after...)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("delta=%v, got %v, want %v", delta, got, want)
		}
	}
	step := app.fixedTime.Timestep
	check(0, 1, true)
	check(step/4, 0, false)
	check(2*step-step/4, 2, false)
	check(5*time.Second, 5, false)
	check(0, 0, false)
	app.viewportChanged = true
	check(0, 1, false)
	check(0, 0, false)
}

func TestAppTickClockAndFrameClock(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	app.SetTargetTPS(50)
	app.SetTargetFPS(25)
	now := time.Unix(10, 0)
	app.now = func() time.Time { return now }
	var deltas []time.Duration
	var updates uint64
	for _, stage := range []Stage{StageFixedUpdate, StageUpdate, StageFrameUpdate} {
		if err := app.AddSystem(stage, ecs.SystemConfig{Name: string(stage), System: func(c *ecs.SystemContext) error {
			clock, _ := c.World.GetResource[*scene.Time]()
			if stage == StageFrameUpdate {
				deltas = append(deltas, clock.Delta)
				return nil
			}
			if stage == StageFixedUpdate {
				updates++
			}
			if clock.Frame != updates || clock.Delta != 20*time.Millisecond || clock.Elapsed != time.Duration(updates)*clock.Delta {
				t.Fatalf("unexpected %s clock: %+v", stage, clock)
			}
			return nil
		}}); err != nil {
			t.Fatal(err)
		}
	}
	for i, delta := range []time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond} {
		now = now.Add(delta)
		if drawn, err := app.Step(); err != nil || drawn != (i != 1) {
			t.Fatalf("frame=%d drawn=%v err=%v", i, drawn, err)
		}
	}
	if updates != 4 || !reflect.DeepEqual(deltas, []time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond}) {
		t.Fatalf("ticks=%d frame deltas=%v", updates, deltas)
	}
}

func TestAppTickInputSurvivesFramesAndIsConsumedOnce(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	app.SetTargetTPS(20)
	now := time.Unix(10, 0)
	app.now = func() time.Time { return now }
	app.AddInputHandler(input.PhaseGUI, func(d *input.Dispatch) {
		if d.Event.Key == input.KeyEscape || d.Event.Kind == input.EventKeyUp {
			d.Consume()
		}
	})
	if err := app.ensureFocusedInput(); err != nil {
		t.Fatal(err)
	}
	fields := app.World.NewSpawner1[scene.FocusedInputHandler]()
	focus := fields.Spawn(scene.FocusedInputHandler{
		Handle: func(c *scene.FocusedInputContext) { c.Handled = c.Event.Key == input.KeyB },
	})
	app.World.InsertResource(&scene.InputFocus{Keyboard: focus})
	var reader ecs.MessageReader[input.Event]
	var edges, frameEdges, held, messages int
	if err := app.AddSystem(StageUpdate, ecs.SystemConfig{Name: "logic", System: func(c *ecs.SystemContext) error {
		state, _ := c.World.GetResource[*input.State]()
		if state.KeyPressed(input.KeyEscape) || state.KeyHeld(input.KeyB) {
			t.Fatal("consumed key reached logic")
		}
		if state.KeyPressed(input.KeyA) {
			edges++
		}
		if state.KeyHeld(input.KeyA) {
			held++
		}
		for event := range reader.All(c.World) {
			if event.Key == input.KeyA && event.Kind == input.EventKeyDown {
				messages++
			}
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.AddSystem(StageFrameUpdate, ecs.SystemConfig{Name: "ui", System: func(c *ecs.SystemContext) error {
		state, _ := c.World.GetResource[*input.State]()
		if state.KeyPressed(input.KeyA) {
			frameEdges++
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	step := func(d time.Duration) {
		t.Helper()
		now = now.Add(d)
		if err := app.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	step(0)
	app.enqueueInput(input.Event{Kind: input.EventKeyDown, Key: input.KeyEscape})
	app.enqueueInput(input.Event{Kind: input.EventKeyDown, Key: input.KeyB})
	app.enqueueInput(input.Event{Kind: input.EventKeyDown, Key: input.KeyA})
	for range 3 {
		step(5 * time.Millisecond)
	}
	if edges != 0 || frameEdges != 1 {
		t.Fatalf("early ticks=%d frame=%d", edges, frameEdges)
	}
	step(135 * time.Millisecond)
	app.enqueueInput(input.Event{Kind: input.EventKeyUp, Key: input.KeyA})
	step(50 * time.Millisecond)
	if edges != 1 || frameEdges != 1 || held != 3 || messages != 1 {
		t.Fatalf("tick edges=%d frame edges=%d held=%d messages=%d", edges, frameEdges, held, messages)
	}
}

func TestAppTickErrorStopsDrawAndRestoresFrame(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	fail := errors.New("tick failed")
	app.enqueueInput(input.Event{Kind: input.EventKeyDown, Key: input.KeyA})
	original := app.ecsInput()
	if err := app.AddSystem(StageUpdate, ecs.SystemConfig{Name: "error", System: func(*ecs.SystemContext) error { return fail }}); err != nil {
		t.Fatal(err)
	}
	if err := app.AddSystem(StageRender, ecs.SystemConfig{Name: "draw", System: func(*ecs.SystemContext) error {
		t.Error("rendered after failed update")
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if drawn, err := app.Step(); drawn || !errors.Is(err, fail) {
		t.Fatalf("drawn=%v err=%v", drawn, err)
	}
	clock, _ := app.World.GetResource[*scene.Time]()
	if clock.Delta != 0 || app.ecsInput() != original {
		t.Fatal("frame resources were not restored")
	}
}
