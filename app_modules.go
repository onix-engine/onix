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
	icon, err := readModuleIcon(spec.Window.Icon, source)
	if err != nil {
		return err
	}
	if err := app.OpenProjectWindow(spec); err != nil {
		return err
	}
	return app.setModuleIcon(icon, decoder)
}

func readModuleIcon(name string, source fs.FS) ([]byte, error) {
	if name == "" {
		return nil, nil
	}
	if !fs.ValidPath(name) || source == nil {
		return nil, errutil.Quoted("invalid project window icon ", name)
	}
	return fs.ReadFile(source, path.Join("resources", name))
}

func (app *App) setModuleIcon(icon []byte, decoder window.IconDecoder) error {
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
func (app *App) LoadModules[P module.ContentProfile](compiled *project.CompiledProject, registry module.Registry, options module.Options) (*module.Scene, error) {
	runtime, err := app.newModuleRuntime[P](compiled, registry, options)
	if err != nil {
		return nil, err
	}
	entry, err := runtime.Manager().StartEntry()
	if err == nil {
		err = app.attachModules(runtime, compiled)
	}
	if err != nil {
		_ = runtime.Close()
		return nil, err
	}
	return entry, nil
}

func (app *App) newModuleRuntime[P module.ContentProfile](compiled *project.CompiledProject, registry module.Registry, options module.Options) (*module.Runtime, error) {
	if app == nil || compiled == nil {
		return nil, module.ErrInvalid
	}
	if app.moduleRuntime != nil {
		return nil, errors.New("module runtime is already loaded")
	}
	if err := app.checkModuleSystems(compiled.Systems); err != nil {
		return nil, err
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
					return compiled.Spec.Viewport.Width, compiled.Spec.Viewport.Height
				}
				return app.GetViewport()
			},
			SetWindowDragRegion: app.SetWindowDragRegion, SetWindowInputRegion: app.SetWindowInputRegion,
			OnCloseRequested: func(f func() bool) {
				if app.Context != nil {
					app.OnCloseRequested(f)
				}
			},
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
	return module.New[P](app.World, compiled, registry, options)
}

func (app *App) attachModules(runtime *module.Runtime, compiled *project.CompiledProject) error {
	if err := app.installModuleSystems(); err != nil {
		return err
	}
	if compiled.Spec.ClearColor != "" {
		color, err := project.ParseColor(compiled.Spec.ClearColor, 1)
		if err != nil {
			return err
		}
		app.World.InsertResource(scene.RenderSettings2D{ClearColor: color})
		if app.hasSystemSet(systemSetRenderText2D) {
			app.configureCamera2D(false)
		}
	}
	app.moduleRuntime = runtime
	return nil
}

func (app *App) Modules() *module.Runtime {
	runtime, _ := app.moduleRuntime.(*module.Runtime)
	return runtime
}

// Only the generated entry or the host selects system implementations.
// Checking IDs here keeps unused installers out of the linked application.
func (app *App) checkModuleSystems(features []project.RuntimeFeatureID) error {
	for _, feature := range features {
		var set uint32
		switch feature {
		case project.FeatureRender2D:
			set = systemSetRender2D
		case project.FeatureRender3D:
			set = systemSetRender3D
		case project.FeatureInput2D:
			set = systemSetInput2D
		case project.FeatureAnimations2D:
			set = systemSetAnimations2D
		case project.FeatureSpriteTrails2D:
			set = systemSetSpriteTrails2D
		case project.FeatureParticles2D:
			set = systemSetParticles2D
		case project.FeatureTilemaps2D:
			set = systemSetTilemaps2D
		case project.FeatureRigby2D:
			set = systemSetRigby2D
		case project.FeaturePhysics2D:
			set = systemSetPhysics2D
		case project.FeaturePhysics3D:
			set = systemSetPhysics3D
		case project.FeatureUIControls:
			set = systemSetUIControls
		case project.FeatureUIWidgets:
			set = systemSetUIWidgets
		case project.FeatureUITextInput:
			set = systemSetUITextInput
		case project.FeatureUIMarkdown:
			set = systemSetUIMarkdown
		case project.FeatureUIHTML:
			set = systemSetUIHTML
		case project.FeatureWebView:
			set = systemSetWebView
		case project.FeatureFileDialogs:
			continue // registered by the window backend
		}
		if !app.hasSystemSet(set) {
			return errutil.Quoted("module requires uninstalled system ", string(feature))
		}
	}
	return nil
}

func (app *App) installModuleSystems() error {
	if app.moduleSystemsInstalled {
		return nil
	}
	if err := app.InstallSystems[Transforms](); err != nil {
		return err
	}
	ui := scene.SyncUIGlobalTransformSystem("sync_module_ui_transform")
	if app.hasSystemSet(systemSetInput2D) {
		ui.Before = []string{"dispatch_pointer_events_2d"}
	}
	if err := app.AddSystem(StageFrameStart, ui); err != nil {
		return err
	}
	if err := app.ensureRenderUITransform(); err != nil {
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
	if err := app.AddSystem(StageFrameUpdate, ecs.SystemConfig{Name: "update_module_frame", System: func(context *ecs.SystemContext) error {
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
