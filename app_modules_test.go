package onix

import (
	"testing"
	"testing/fstest"
	"time"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/project/compiler"
	"github.com/onix-engine/onix/scene"
)

func appModuleFixture(t *testing.T, mod string) *project.CompiledProject {
	t.Helper()
	compiled, err := compiler.CompileProject(fstest.MapFS{
		"resources/project.json":     &fstest.MapFile{Data: []byte(`{"entry":"main.json","scenes":["main.json"],"clearColor":"#123456"}`)},
		"resources/scenes/main.json": &fstest.MapFile{Data: []byte(`{"modules":[{"id":"a","mod":"mod"}]}`)},
		"mod/mod.json":               &fstest.MapFile{Data: []byte(mod)},
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	return compiled
}

func prepareModule2D(t *testing.T, app *App, pointer bool) {
	t.Helper()
	if err := app.InstallSystems[Render2D](); err != nil {
		t.Fatal(err)
	}
	if pointer {
		if err := app.InstallSystems[Input2D](); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAppModuleFrameUpdateCanIdleAndRunsOncePerWake(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	app.SetRenderMode(RenderOnDemand)
	app.SetIdleEnabled(true)
	app.SetTargetFPS(0)
	now := time.Unix(10, 0)
	app.now = func() time.Time { return now }
	frames := 0
	registry := module.Registry{}
	if err := registry.RegisterMod("mod", func() struct{} { return struct{}{} }, module.Lifecycle[struct{}]{
		FrameUpdate: func(*module.Context, *struct{}, module.Tick) error { frames++; return nil },
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.LoadModules[module.FullContent](appModuleFixture(t, `{}`), registry, module.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if frames != 1 || !app.idleEligible() {
		t.Fatalf("frames=%d idle=%v", frames, app.idleEligible())
	}
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if frames != 1 {
		t.Fatal("idle ran the frame callback")
	}
	// A wake before the next fixed tick still runs application synchronization.
	now = now.Add(time.Millisecond)
	app.RequestRender()
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if frames != 2 {
		t.Fatal("frame callback waited for a fixed tick")
	}
	// Fixed catch-up must not multiply UI/application work.
	now = now.Add(time.Second)
	app.RequestRender()
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if frames != 3 {
		t.Fatal("fixed catch-up repeated the frame callback")
	}
}

func TestAppSceneScopesSeparateSimulationAndOverlayRendering(t *testing.T) {
	canvas := graphics.NewCanvas2D(nil, 320, 240)
	app := NewApp()
	graphics.BindFrame(app.World, canvas)
	defer app.Destroy()
	prepareModule2D(t, app, false)
	compiled := appModuleFixture(t, `{"components":{"size":[10,10],"sprite":{"texture":{"color":"#ffffff"}}}}`)
	game := compiled.Scenes[0]
	game.ID = "game.json"
	compiled.Scenes = append(compiled.Scenes, game)
	main, err := app.LoadModules[module.FullContent](compiled, module.Registry{}, module.Options{})
	if err != nil {
		t.Fatal(err)
	}
	manager := app.Modules().Manager()
	ready, err := manager.Preload(module.ScenePreloadRequest{Scene: "game.json"})
	if err != nil {
		t.Fatal(err)
	}
	updated, rendered := 0, 0
	count := func(world *ecs.World) int {
		n := 0
		for range world.Query[scene.Sprite2D]().All {
			n++
		}
		return n
	}
	if err := app.AddSystem(StageUpdate, ecs.SystemConfig{Name: "observe_running_scenes", System: func(c *ecs.SystemContext) error { updated = count(c.World); return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := app.AddSystem(StageRender, ecs.SystemConfig{Name: "observe_rendered_scenes", System: func(c *ecs.SystemContext) error { rendered = count(c.World); return nil }}); err != nil {
		t.Fatal(err)
	}
	check := func(wantRendered int) {
		t.Helper()
		if err := app.runStages([]Stage{StageUpdate}); err != nil {
			t.Fatal(err)
		}
		if err := app.renderFrame(); err != nil {
			t.Fatal(err)
		}
		if updated != 1 || rendered != wantRendered || count(app.World) != 1 {
			t.Fatalf("update/render/restored scope = %d/%d/%d", updated, rendered, count(app.World))
		}
	}
	check(1)
	if err := manager.Activate(ready, module.SceneActivationOptions{Overlay: true}); err != nil {
		t.Fatal(err)
	}
	if err := app.Modules().Dispatch(); err != nil {
		t.Fatal(err)
	}
	check(2)
	if main.State() != module.SceneSuspended {
		t.Fatal("overlay did not retain the background")
	}
	if err := manager.Activate(main, module.SceneActivationOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Modules().Dispatch(); err != nil {
		t.Fatal(err)
	}
	check(1)
}

func TestAppModuleAuthoredCameraSettingsSurviveSystemInstallation(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	authored := scene.SpawnCamera2D(app.World)
	camera := app.World.GetMut[scene.Camera](authored)
	camera.Order, camera.Clear, camera.ClearColor = 17, false, graphics.ColorFromRGB(3, 4, 5)
	before := *camera
	app.World.InsertResource(scene.RenderSettings2D{ClearColor: graphics.White})
	if err := app.InstallSystems[Render2D](); err != nil {
		t.Fatal(err)
	}
	if _, err := app.LoadModules[module.FullContent](appModuleFixture(t, `{}`), module.Registry{}, module.Options{}); err != nil {
		t.Fatal(err)
	}
	after, _ := app.World.Get[scene.Camera](authored)
	if before.Order != after.Order || before.Clear != after.Clear || before.ClearColor != after.ClearColor || after.Fallback {
		t.Fatal("host installation overwrote the authored camera")
	}
	fallbacks := 0
	for _, camera := range app.World.Query[scene.Camera]().All {
		if camera.Get().Fallback {
			fallbacks++
		}
	}
	if fallbacks != 1 {
		t.Fatal("engine fallback was not prepared", fallbacks)
	}
}

func TestAppModuleClearColorAppliesToFallbackCamera(t *testing.T) {
	for _, preinstall := range []bool{false, true} {
		name := "missing_systems"
		if preinstall {
			name = "preinstalled_systems"
		}
		t.Run(name, func(t *testing.T) {
			app := NewApp()
			defer app.Destroy()
			if preinstall {
				if err := app.InstallSystems[Render2D](); err != nil {
					t.Fatal(err)
				}
			}
			compiled := appModuleFixture(t, `{"components":{"size":[10,10],"sprite":{"texture":{"color":"#ffffff"}}}}`)
			compiled.Spec.ClearColor = "#092a38"
			_, err := app.LoadModules[module.FullContent](compiled, module.Registry{}, module.Options{})
			if !preinstall {
				if err == nil || app.Modules() != nil || app.World.EntityCount() != 0 {
					t.Fatal("missing 2D systems should reject the compiled project and roll back the mount")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := graphics.ColorFromRGB(9, 42, 56)
			settings, ok := app.World.GetResource[scene.RenderSettings2D]()
			if !ok || settings.ClearColor != want {
				t.Fatalf("project clear color resource = %+v, present=%t", settings, ok)
			}
			app.Modules().SyncScopes()
			fallbacks := 0
			for _, camera := range app.World.Query[scene.Camera]().All {
				value := camera.Get()
				if !value.Fallback {
					continue
				}
				fallbacks++
				if !value.Clear || value.ClearColor != want {
					t.Fatalf("fallback camera clear=%t color=%v, want %v", value.Clear, value.ClearColor, want)
				}
			}
			if fallbacks != 1 {
				t.Fatalf("fallback camera count = %d, want 1", fallbacks)
			}
		})
	}
}

func TestAppModulesDispatchPerFixedTickAndDestroy(t *testing.T) {
	canvas := graphics.NewCanvas2D(nil, 320, 240)
	app := NewApp()
	graphics.BindFrame(app.World, canvas)
	defer app.Destroy()
	now := time.Unix(0, 0)
	app.now = func() time.Time { return now }
	app.SetTargetFPS(DefaultTargetTPS * 2)
	compiled := appModuleFixture(t, `{}`)
	entryScene := &compiled.Scenes[compiled.Entry]
	second := entryScene.Instances[0]
	second.ID = "b"
	entryScene.Instances = append(entryScene.Instances, second)
	type state struct{ emit module.Emitter[int64] }
	updates, received, destroyed := 0, 0, 0
	var emitters []module.Emitter[int64]
	registry := module.Registry{}
	err := registry.RegisterMod("mod", func() state { return state{} }, module.Lifecycle[state]{
		Install: func(c *module.Context, s *state) error {
			emit, err := c.BindEmitter[int64]("ping")
			if err != nil {
				return err
			}
			s.emit = emit
			emitters = append(emitters, emit)
			return nil
		},
		OnMessage: func(c *module.Context, s *state, message module.Message) error {
			value, ok := message.Value[int64]()
			if !ok {
				return nil
			}
			received++
			if value > 0 {
				return s.emit.EmitTo(c.Name(), value-1)
			}
			return nil
		},
		Update: func(_ *module.Context, _ *state, tick module.Tick) error {
			if tick.Delta != float32(app.fixedTime.Timestep.Seconds()) {
				t.Fatal("module update used frame delta")
			}
			updates++
			return nil
		}, Destroy: func(*module.Context, *state) error { destroyed++; return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := app.LoadModules[module.FullContent](compiled, registry, module.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if app.Context != nil {
		t.Fatal("loading modules opened a native window")
	}
	if _, err := app.LoadModules[module.FullContent](compiled, registry, module.Options{}); err == nil {
		t.Fatal("second runtime loaded without disposal")
	}
	for _, emit := range emitters {
		if err := emit.EmitTo("a", 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if updates != 2 || received != 2 {
		t.Fatal("first frame did not dispatch and update both modules")
	}
	now = now.Add(app.fixedTime.Timestep / 4)
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if updates != 2 || received != 2 {
		t.Fatal("render frame was treated as a module tick")
	}
	now = now.Add(app.fixedTime.Timestep - app.fixedTime.Timestep/4)
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if updates != 4 || received != 4 {
		t.Fatalf("expected two ticks for both instances, got %d updates", updates)
	}
	now = now.Add(app.fixedTime.Timestep * 2)
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if updates != 8 || received != 6 {
		t.Fatal("fixed catch-up did not update modules once per tick")
	}
	if app.World.EntityCount() == 0 || !entry.Alive() {
		t.Fatal("entry did not mount")
	}
	app.Destroy()
	if entry.Alive() || destroyed != 2 || app.World.EntityCount() != 0 {
		t.Fatal("App destruction leaked module entities/behaviors")
	}
}

func TestAppModuleColorContentInputAndStableFrames(t *testing.T) {
	canvas := graphics.NewCanvas2D(nil, 320, 240)
	app := NewApp()
	graphics.BindFrame(app.World, canvas)
	defer app.Destroy()
	prepareModule2D(t, app, true)
	now := time.Unix(0, 0)
	app.now = func() time.Time { return now }
	compiled := appModuleFixture(t, `{"components":{"size":[160,48],"sprite":{"texture":{"color":"#2f7df6"}},"input":{"pointer":true}}}`)
	registry := module.Registry{}
	clicks := 0
	if err := registry.RegisterScene("main.json", func() module.Signal { return module.Signal{} }, module.Lifecycle[module.Signal]{OnMessage: func(c *module.Context, _ *module.Signal, message module.Message) error {
		if message.Topic == module.InputTopic {
			value, ok := message.Value[module.Input]()
			if !ok || value.Event.Kind != scene.InputEventTap {
				return nil
			}
			return c.Send("a", "clicked", module.Signal{})
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMod("mod", func() module.Signal { return module.Signal{} }, module.Lifecycle[module.Signal]{OnMessage: func(_ *module.Context, _ *module.Signal, m module.Message) error {
		if m.Topic == "clicked" {
			clicks++
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.LoadModules[module.FullContent](compiled, registry, module.Options{}); err != nil {
		t.Fatal(err)
	}
	var root ecs.Entity
	for entity := range app.World.Query[scene.Sprite2D]().All {
		root = entity
	}
	if root == 0 {
		t.Fatal("color sprite was not installed")
	}
	size := app.World.GetRef[scene.Size2D](root)
	sprite := app.World.GetRef[scene.Sprite2D](root)
	target := app.World.GetRef[scene.InputTarget2D](root)
	if size == nil || target == nil || size.Width != 160 || size.Height != 48 || sprite.Width != size.Width || sprite.Height != size.Height || target.Width != size.Width || target.Height != size.Height {
		t.Fatalf("inconsistent dimensions: size=%v sprite=%v target=%v", size, sprite, target)
	}
	if err := app.Modules().HandleInput(scene.InputEvent{Entity: root, Kind: scene.InputEventTap}); err != nil {
		t.Fatal(err)
	}
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatal("first tick did not deliver the input event")
	}
	now = now.Add(app.fixedTime.Timestep)
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
	if clicks != 1 {
		t.Fatal("pointer input was delivered twice")
	}
	for range 64 {
		now = now.Add(app.fixedTime.Timestep)
		if err := app.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	if allocations := testing.AllocsPerRun(100, func() {
		now = now.Add(app.fixedTime.Timestep)
		if err := app.Frame(); err != nil {
			panic(err)
		}
	}); allocations != 0 {
		t.Fatalf("stable module frame allocated %.2f times", allocations)
	}
}

func TestAppModulePendingEventsPreventIdle(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	app.SetRenderMode(RenderOnDemand)
	app.SetIdleEnabled(true)
	compiled := appModuleFixture(t, `{}`)
	registry := module.Registry{}
	var emit module.Emitter[module.Signal]
	if err := registry.RegisterMod("mod", func() module.Signal { return module.Signal{} }, module.Lifecycle[module.Signal]{Install: func(c *module.Context, _ *module.Signal) error {
		var err error
		emit, err = c.BindEmitter[module.Signal]("ping")
		return err
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.LoadModules[module.FullContent](compiled, registry, module.Options{}); err != nil {
		t.Fatal(err)
	}
	if !app.idleEligible() {
		t.Fatal("service-only modules prevented idle")
	}
	if err := emit.Emit(module.Signal{}); err != nil {
		t.Fatal(err)
	}
	if app.idleEligible() {
		t.Fatal("queued module event could sleep before its logic tick")
	}
	if err := app.Modules().Dispatch(); err != nil {
		t.Fatal(err)
	}
	if !app.idleEligible() {
		t.Fatal("empty channel failed to return to idle")
	}
}

func TestAppModulePendingRequestsPreventIdleUntilTimeout(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	app.SetRenderMode(RenderOnDemand)
	app.SetIdleEnabled(true)
	compiled, err := compiler.CompileProject(fstest.MapFS{
		"resources/project.json":     &fstest.MapFile{Data: []byte(`{"entry":"main.json","scenes":["main.json"]}`)},
		"resources/scenes/main.json": &fstest.MapFile{Data: []byte(`{"modules":[{"id":"a","mod":"service"}]}`)},
		"service/mod.json":           &fstest.MapFile{Data: []byte(`{}`)},
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	registry := module.Registry{}
	var failure error
	var requester module.Requester[string, int64]
	if err := registry.RegisterMod("service", func() module.Signal { return module.Signal{} }, module.Lifecycle[module.Signal]{Install: func(c *module.Context, _ *module.Signal) error {
		var err error
		requester, err = c.BindRequester[string, int64]("ask")
		return err
	}, OnMessage: func(_ *module.Context, _ *module.Signal, message module.Message) error {
		if result, ok := message.ResultValue[int64](); ok {
			failure = result.Err
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.LoadModules[module.FullContent](compiled, registry, module.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := requester.SendTo("a", "work", module.RequestOptions{TimeoutTicks: 3}); err != nil {
		t.Fatal(err)
	}
	if err := app.Modules().Dispatch(); err != nil {
		t.Fatal(err)
	}
	if app.Modules().Queued() != 0 || app.Modules().Pending() != 1 || app.idleEligible() {
		t.Fatal("pending request slept before timeout")
	}
	if err := app.Modules().Dispatch(); err != nil {
		t.Fatal(err)
	}
	if err := app.Modules().Dispatch(); err != nil {
		t.Fatal(err)
	}
	if failure != module.ErrTimeout || !app.idleEligible() {
		t.Fatal("timeout failed to allow idle again")
	}
}

func TestAppModuleFailedMountCanRetryWithNewCapabilities(t *testing.T) {
	canvas := graphics.NewCanvas2D(nil, 320, 240)
	app := NewApp()
	graphics.BindFrame(app.World, canvas)
	defer app.Destroy()
	invalid := appModuleFixture(t, `{}`)
	badRegistry := module.Registry{}
	if err := badRegistry.RegisterMod("mod", func() module.Signal { return module.Signal{} }, module.Lifecycle[module.Signal]{Install: func(*module.Context, *module.Signal) error { return module.ErrInvalid }}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.LoadModules[module.FullContent](invalid, badRegistry, module.Options{}); err == nil {
		t.Fatal("failed installation was accepted")
	}
	if app.Modules() != nil || app.World.EntityCount() != 0 {
		t.Fatal("failed entry mount polluted the app")
	}
	valid := appModuleFixture(t, `{"components":{"size":[10,10],"sprite":{"texture":{"color":"#ff0000"}},"input":{"pointer":true}}}`)
	prepareModule2D(t, app, true)
	if _, err := app.LoadModules[module.FullContent](valid, module.Registry{}, module.Options{}); err != nil {
		t.Fatal(err)
	}
	if !app.hasSystemSet(systemSetRender2D) || !app.hasSystemSet(systemSetInput2D) {
		t.Fatal("retry failed to install new capabilities")
	}
	if err := app.Frame(); err != nil {
		t.Fatal(err)
	}
}

func TestModuleSystemRequirementsCheckedBeforeMount(t *testing.T) {
	for _, spec := range []string{`{"components":{"material":{}}}`, `{"components":{"trail":{}}}`, `{"components":{"input":{"pointer":true}}}`} {
		app := NewApp()
		compiled := appModuleFixture(t, spec)
		if _, err := app.LoadModules[module.FullContent](compiled, module.Registry{}, module.Options{}); err == nil || app.Modules() != nil || app.World.EntityCount() != 0 {
			t.Fatalf("missing systems allowed mount: %s, %v", spec, err)
		}
		if err := app.InstallSystems[SpriteTrails2D](); err != nil {
			t.Fatal(err)
		}
		if err := app.InstallSystems[Input2D](); err != nil {
			t.Fatal(err)
		}
		if _, err := app.LoadModules[module.FullContent](compiled, module.Registry{}, module.Options{}); err != nil {
			t.Fatal(err)
		}
		app.Destroy()
	}
}
