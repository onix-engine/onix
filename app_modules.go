package onix

import (
	"errors"
	"io/fs"
	"path"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/window"
)

// The frame loop only needs these hooks when a module project has been loaded.
type moduleLoop interface {
	SyncScopes()
	RenderScope() *ecs.QueryScope
	NeedsTick() bool
	Close() error
}

// OpenModuleWindow applies project window metadata. LoadModules stays usable
// without a native window for simulation, build validation and server hosts.
func (app *App) OpenModuleWindow(spec project.ProjectSpec, source fs.FS, decoder window.IconDecoder) error {
	if app == nil {
		return module.ErrInvalid
	}
	var icon []byte
	if spec.Window.Icon != "" {
		if !fs.ValidPath(spec.Window.Icon) || source == nil {
			return errutil.Quoted("invalid project window icon ", spec.Window.Icon)
		}
		var err error
		icon, err = fs.ReadFile(source, path.Join("resources", spec.Window.Icon))
		if err != nil {
			return err
		}
	}
	if err := app.OpenProjectWindow(spec); err != nil {
		return err
	}
	if decoder != nil {
		app.Context.SetIconDecoder(decoder)
	}
	if len(icon) != 0 {
		if err := app.SetWindowIcon(icon); err != nil {
			return errutil.Wrap("set window icon: ", err)
		}
	}
	return nil
}

// LoadModules mounts the entry of the new module format. It does not open a
// native window, so loading and logic tests work independently of rendering.
func (app *App) LoadModules[P module.ContentProfile](plan *project.ProjectPlan, registry module.Registry, options module.Options) (*module.Scene, error) {
	if app == nil || plan == nil {
		return nil, module.ErrInvalid
	}
	if app.moduleRuntime != nil {
		return nil, errors.New("module runtime is already loaded")
	}
	app.ensureECSResources()
	if options.Wake == nil {
		options.Wake = app.RequestRender
	}
	if options.Host == nil {
		options.Host = &module.Host{
			Context: app.Context, RequestRender: app.RequestRender, WakeAt: app.WakeAt,
			RequestClose: func() {
				if app.Context != nil {
					app.RequestClose()
				}
			},
			Minimize: func() {
				if app.Context != nil {
					app.Minimize()
				}
			},
			ToggleMaximize: func() {
				if app.Context != nil {
					app.ToggleMaximize()
				}
			},
			ToggleFullscreen: func() {
				if app.Context != nil {
					app.ToggleFullscreen()
				}
			},
			SetWindowTitle: app.SetWindowTitle,
			SetViewport: func(w, h int) {
				if app.Context != nil {
					app.SetViewport(w, h)
				}
			},
			GetViewport: func() (int, int) {
				if app.Context == nil {
					return plan.Spec.Viewport.Width, plan.Spec.Viewport.Height
				}
				return app.GetViewport()
			},
			SetWindowDragRegion: app.SetWindowDragRegion, SetWindowInputRegion: app.SetWindowInputRegion,
			OnCloseRequested: func(f func() bool) {
				if app.Context != nil {
					app.OnCloseRequested(f)
				}
			},
			OpenFolder: app.OpenFolder, OpenFile: app.OpenFile, OpenFiles: app.OpenFiles,
			SetClipboardText: func(text string, done func(bool)) { app.Context.SetClipboardText(text, done) },
			SetMouseCaptured: func(v bool) bool { return app.Context != nil && app.SetMouseCaptured(v) },
			MouseCaptured:    func() bool { return app.Context != nil && app.MouseCaptured() },
			TakeMouseDelta: func() (float64, float64) {
				if app.Context == nil {
					return 0, 0
				}
				return app.TakeMouseDelta()
			},
		}
	}
	runtime, err := module.New[P](app.World, plan, registry, options)
	if err != nil {
		return nil, err
	}
	entry, err := runtime.Manager().StartEntry()
	if err != nil {
		_ = runtime.Close()
		return nil, err
	}
	if err = app.installModuleSystems(plan); err != nil {
		_ = runtime.Close()
		return nil, err
	}
	app.moduleRuntime = runtime
	if plan.Spec.ClearColor != "" {
		color, err := project.ParseColor(plan.Spec.ClearColor, 1)
		if err != nil {
			_ = runtime.Close()
			app.moduleRuntime = nil
			return nil, err
		}
		app.World.InsertResource(scene.RenderSettings2D{ClearColor: color})
		if app.hasSystemSet(systemSetRenderText2D) {
			// Include fallback cameras created after the entry scene established its query scope.
			runtime.SyncScopes()
			app.configureCamera2D(false)
		}
	}
	return entry, nil
}

func (app *App) Modules() *module.Runtime {
	runtime, _ := app.moduleRuntime.(*module.Runtime)
	return runtime
}

func (app *App) installModuleSystems(plan *project.ProjectPlan) error {
	if app.moduleSystemsInstalled {
		return nil
	}
	if err := app.InstallSystems[Transforms](); err != nil {
		return err
	}
	var renders, inputs bool
	used := make([]bool, len(plan.Mods))
	for _, s := range plan.Scenes {
		for _, i := range s.Instances {
			if int(i.Mod) >= len(used) {
				return module.ErrInvalid
			}
			used[i.Mod] = true
		}
	}
	for index, mod := range plan.Mods {
		if !used[index] {
			continue
		}
		check := func(c project.ModComponents) {
			renders = renders || c.Sprite != nil || c.Text != nil || c.HTML != nil || c.Emitter != nil || c.Tilemap != nil || c.Camera2D != nil
			inputs = inputs || c.Input != nil && c.Input.Pointer
		}
		check(mod.Spec.Components)
		for _, element := range mod.Elements {
			check(element.Spec.Components)
		}
		for _, slot := range mod.Slots {
			renders = renders || slot.Type == project.VisualValue
		}
	}
	if renders {
		if err := app.InstallSystems[Render2D](); err != nil {
			return err
		}
	}
	if inputs {
		if err := app.InstallSystems[Input2D](); err != nil {
			return err
		}
	}
	ui := scene.SyncUIGlobalTransformSystem("sync_module_ui_transform")
	if app.hasSystemSet(systemSetInput2D) {
		ui.Before = []string{"dispatch_pointer_events_2d"}
	}
	if err := app.AddSystem(StagePreUpdate, ui); err != nil {
		return err
	}
	uiRender := scene.SyncUIGlobalTransformSystem("sync_module_render_ui_transform")
	uiRender.After = []string{"sync_render_transform"}
	if app.hasSystemSet(systemSetRenderCore) {
		uiRender.Before = []string{"extract_cameras"}
	}
	if err := app.AddSystem(StageRender, uiRender); err != nil {
		return err
	}
	if err := app.AddSystem(StageModuleEvents, ecs.SystemConfig{Name: "dispatch_module_events", System: func(*ecs.SystemContext) error {
		runtime := app.Modules()
		if runtime == nil {
			return nil
		}
		return runtime.Dispatch()
	}}); err != nil {
		return err
	}
	if err := app.AddSystem(StageFixedUpdate, ecs.SystemConfig{Name: "update_modules", System: func(context *ecs.SystemContext) error {
		runtime := app.Modules()
		if runtime == nil {
			return nil
		}
		clock, ok := context.World.GetResource[*scene.Time]()
		if !ok {
			return nil
		}
		return runtime.Update(clock.DeltaSeconds())
	}}); err != nil {
		return err
	}
	if err := app.AddSystem(StageBeforeFixedUpdateLoop, ecs.SystemConfig{Name: "dispatch_module_input", System: app.dispatchModuleInput}); err != nil {
		return err
	}
	if err := app.AddSystem(StageAfterFixedUpdateLoop, ecs.SystemConfig{Name: "update_module_frame", System: func(context *ecs.SystemContext) error {
		runtime := app.Modules()
		if runtime == nil {
			return nil
		}
		clock, _ := context.World.GetResource[*scene.Time]()
		return runtime.UpdateFrame(clock.DeltaSeconds())
	}}); err != nil {
		return err
	}
	if err := app.AddSystem(StageFixedPostUpdate, ecs.SystemConfig{Name: "publish_module_collisions", System: func(*ecs.SystemContext) error {
		runtime := app.Modules()
		if runtime == nil {
			return nil
		}
		return runtime.PublishCollisions()
	}}); err != nil {
		return err
	}
	app.moduleSystemsInstalled = true
	return nil
}

func (app *App) dispatchModuleInput(context *ecs.SystemContext) error {
	runtime := app.Modules()
	if runtime == nil {
		app.moduleInputEvents.Discard(context.World)
		if app.moduleHTMLInput != nil {
			return app.moduleHTMLInput(context)
		}
		return nil
	}
	for event := range app.moduleInputEvents.All(context.World) {
		if err := runtime.HandleInput(*event); err != nil {
			return err
		}
	}
	if app.moduleHTMLInput != nil {
		return app.moduleHTMLInput(context)
	}
	return nil
}

func (app *App) dispatchModuleHTMLInput(context *ecs.SystemContext) error {
	runtime := app.Modules()
	if runtime == nil {
		app.moduleHTMLEvents.Discard(context.World)
		return nil
	}
	for event := range app.moduleHTMLEvents.All(context.World) {
		if err := runtime.HandleHTMLEvent(*event); err != nil {
			return err
		}
	}
	return nil
}
