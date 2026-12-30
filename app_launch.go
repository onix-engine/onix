package onix

import (
	"context"
	"io/fs"
	"math"
	"time"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/startup"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/resource"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/window"
)

// Keep the module preloader and launch renderer out of programs that only
// call App.Run. The loop is installed by RunModules and dropped after present.
type launchLoop interface {
	advance(*App, bool) (ready, drawn bool, err error)
	close()
}

// ModuleLaunch is generated from the project's window and launch settings.
// The window can open before mounting even the base package.
type ModuleLaunch struct {
	Registry  func() (module.Registry, error)
	Install   func(*App) error
	Options   func(fs.FS) module.Options
	applyIcon func(*App, []byte) error
	// FirstGameFrame runs once on the host thread after the first game presentation.
	FirstGameFrame func()
	Screen         *LaunchScreen
	Viewport       project.SizeConfig
	Window         project.WindowConfig
}

// SetIconDecoder opts into native window icon conversion. Projects without a
// window icon need neither the platform icon setter nor its image converters.
func (config *ModuleLaunch) SetIconDecoder(decoder window.IconDecoder) {
	config.applyIcon = func(app *App, icon []byte) error {
		return app.setModuleIcon(icon, decoder)
	}
}

// LaunchScreen contains only the resources needed to draw a launch frame.
// Hosts with a native overlay own these images instead of the render device.
type LaunchScreen struct {
	Logo            func() (*graphics.Texture, error)
	BackgroundImage func() (*graphics.Texture, error)
	Fit             string
	Style           string
	Delay           time.Duration
	Background      graphics.ColorRGBA
	Color           graphics.ColorRGBA
	TrackColor      graphics.ColorRGBA
	LogoScale       float32
}

// SetProjectLogo selects the generated project's logo at compile time. Keep
// the unused source decoder unreachable when the build provides packed pixels.
func (s *LaunchScreen) SetProjectLogo(decode func() (*graphics.Texture, error)) {
	if packedLaunchLogo != "" {
		s.Logo = decodeLaunchLogo
	} else {
		s.Logo = decode
	}
}

type launchProject struct {
	source   fs.FS
	compiled *project.CompiledProject
	icon     []byte
}

type moduleLaunch struct {
	open          *resource.Preparation[launchProject]
	backdrop      *resource.Preparation[*graphics.Texture]
	white         *graphics.Texture
	load          func(context.Context) (launchProject, error)
	begin         func(launchProject) (*module.ScenePreloader, error)
	entry         *module.ScenePreloader
	screen        *LaunchScreen
	logo          *graphics.Texture
	background    *graphics.Texture
	started       time.Time
	lastDraw      time.Time
	width, height int
	activated     bool
	submitted     bool
}

// RunModules opens the project window, then prepares the entry while pumping
// the normal host loop. Run retains its callback on externally driven hosts.
func (app *App) RunModules[P module.ContentProfile](config ModuleLaunch) error {
	if app == nil || app.launch != nil || app.moduleRuntime != nil || config.Install == nil || config.Registry == nil || config.Options == nil {
		return module.ErrInvalid
	}
	if err := app.OpenProjectWindow(project.ProjectSpec{Window: config.Window, Viewport: config.Viewport}); err != nil {
		return err
	}
	l := &moduleLaunch{screen: config.Screen, started: app.currentTime(), load: openLaunchProject}
	app.launch = l
	presented := config.FirstGameFrame
	app.Context.BeginLaunch(func() {
		l.close()
		app.launch = nil
		app.bindInputEvents()
		if presented != nil {
			presented()
		}
	})
	// Avoid an unusually low game frame limit throttling the loading queue.
	app.Context.SetTargetFPS(60)
	l.begin = func(data launchProject) (*module.ScenePreloader, error) {
		if config.applyIcon != nil {
			if err := config.applyIcon(app, data.icon); err != nil {
				return nil, err
			}
		}
		registry, err := config.Registry()
		if err != nil {
			return nil, err
		}
		if err := config.Install(app); err != nil {
			return nil, err
		}
		r, err := app.newModuleRuntime[P](data.compiled, registry, config.Options(data.source))
		if err != nil {
			return nil, err
		}
		if err := app.attachModules(r, data.compiled); err != nil {
			_ = r.Close()
			return nil, err
		}
		return r.Manager().BeginEntry()
	}
	return app.Run()
}

func openLaunchProject(ctx context.Context) (launchProject, error) {
	compiled, source, err := OpenModuleProject()
	if err != nil {
		return launchProject{}, err
	}
	if err := ctx.Err(); err != nil {
		return launchProject{}, err
	}
	data := launchProject{compiled: compiled, source: source}
	data.icon, err = readModuleIcon(compiled.Spec.Window.Icon, source)
	return data, err
}

func (l *moduleLaunch) close() {
	if l.open != nil {
		l.open.Cancel()
	}
	if !HostLaunchScreen {
		if l.backdrop != nil {
			l.backdrop.Cancel()
		}
		_ = l.logo.Dispose()
		_ = l.background.Dispose()
	}
}

// No startup systems, simulation time or game input until activation. The
// normal first Step still runs its mandatory first tick and renders immediately.
func (l *moduleLaunch) advance(app *App, invalidated bool) (ready, drawn bool, err error) {
	if l.activated {
		return true, false, nil
	}
	if l.open == nil && l.entry == nil {
		if !HostLaunchScreen && l.screen != nil && !l.submitted {
			if l.screen.Logo != nil {
				l.logo, err = l.screen.Logo()
				if err != nil {
					return false, false, err
				}
			}
			// Submit the small logo before reading packages or decoding a backdrop.
			if err = l.draw(app); err != nil {
				return false, false, err
			}
			return false, true, nil
		}
		if !HostLaunchScreen && l.screen != nil && l.screen.BackgroundImage != nil {
			decode := l.screen.BackgroundImage
			l.backdrop = resource.BeginPreparation(func(context.Context) (*graphics.Texture, error) { return decode() },
				func(t *graphics.Texture) { _ = t.Dispose() }, app.RequestRender)
		}
		l.open = resource.BeginPreparation(l.load, nil, app.RequestRender)
		if !HostLaunchScreen && l.screen != nil && invalidated {
			return false, true, l.draw(app)
		}
		return false, false, nil
	}
	if l.open != nil {
		data, ok, err := l.open.Take()
		if err != nil {
			return false, false, err
		}
		if ok {
			startup.Mark("project ready")
			l.entry, err = l.begin(data)
			l.open.Finish(err)
			l.open, l.begin = nil, nil
			if err != nil {
				return false, false, err
			}
		}
	}
	if l.entry != nil {
		ready, err = l.entry.AdvanceFor(graphics.DeviceFor(app.World), graphics.UploadBudget{Time: 4 * time.Millisecond, Bytes: 4 << 20, Resources: 16})
		if err != nil {
			return false, false, err
		}
		if ready {
			startup.Mark("entry active")
			l.entry = nil
			l.activated = true
			// A logic-only project has no camera to replace the cover.
			if !app.hasSystemSet(systemSetRenderCore) {
				settings, _ := app.World.GetResource[scene.RenderSettings2D]()
				graphics.CanvasFor(app.World).ClearColor(settings.ClearColor)
			}
			app.Context.EndLaunch()
			app.configureLoopRate()
			app.RequestRender()
			return true, false, nil
		}
	}
	if HostLaunchScreen || l.screen == nil {
		return false, false, nil
	}
	now := app.currentTime()
	resized := l.width != app.Width || l.height != app.Height
	if l.backdrop != nil {
		t, ok, err := l.backdrop.Take()
		if err != nil {
			return false, false, err
		}
		if ok {
			l.backdrop.Finish(nil)
			l.backdrop, l.background = nil, t
			return false, true, l.draw(app)
		}
	}
	if !resized && !invalidated && (!l.animating(now) || now.Sub(l.lastDraw) < time.Second/30) {
		return false, false, nil
	}
	return false, true, l.draw(app)
}

func (l *moduleLaunch) animating(now time.Time) bool {
	return l.screen.Style != "none" && now.Sub(l.started) >= l.screen.Delay
}

func (l *moduleLaunch) draw(app *App) error {
	l.submitted = true
	l.lastDraw = app.currentTime()
	l.width, l.height = app.Width, app.Height
	driver := app.Device.Driver()
	prev := driver.Viewport()
	driver.SetViewport(render.Rect{Width: int32(l.width), Height: int32(l.height)})
	canvas := app.Context.Canvas2D(l.width, l.height)
	canvas.ClearColor(l.screen.Background)
	w, h := canvas.Size()
	if l.background != nil {
		bw, bh := w, h
		if l.screen.Fit != "stretch" {
			sx, sy := w/float32(l.background.Width), h/float32(l.background.Height)
			s := max(sx, sy)
			if l.screen.Fit == "contain" {
				s = min(sx, sy)
			}
			bw, bh = float32(l.background.Width)*s, float32(l.background.Height)*s
		}
		launchSprite(canvas, l.background, (w-bw)/2, (h-bh)/2, bw, bh, graphics.White)
	}
	side := min(w, h) * l.screen.LogoScale
	if l.logo != nil {
		scale := side / float32(max(l.logo.Width, l.logo.Height))
		lw, lh := float32(l.logo.Width)*scale, float32(l.logo.Height)*scale
		launchSprite(canvas, l.logo, (w-lw)/2, (h-lh)/2, lw, lh, graphics.White)
	}
	if l.animating(l.lastDraw) {
		l.indicator(canvas, w, h, side)
	}
	canvas.BindTexture(nil)
	err := canvas.FinishFrame()
	driver.SetViewport(prev)
	return err
}

func launchSprite(c *graphics.Canvas2D, t *graphics.Texture, x, y, w, h float32, color graphics.ColorRGBA) {
	c.BindTexture(t)
	c.DrawTintedAffine([6]float32{w, 0, x, 0, h, y}, [6]float32{1, 0, 0, 0, 1, 0}, color, 1, [4][4]float32{})
}

// Both indicators are indeterminate. Elapsed time never represents completed work.
func (l *moduleLaunch) indicator(c *graphics.Canvas2D, w, h, side float32) {
	if l.white == nil {
		l.white = graphics.CreateTextureByColor(graphics.White)
	}
	size := min(w, h)
	t := l.lastDraw.Sub(l.started).Seconds() * 2 * math.Pi
	x, y := w/2, min(h*.92, h/2+side*.5+size*.075)
	if l.logo == nil {
		y = h / 2
	}
	if l.screen.Style == "bar" {
		width, height := size*.32, max(2, size*.006)
		launchSprite(c, l.white, x-width/2, y, width, height, l.screen.TrackColor)
		launchSprite(c, l.white, x-width/8+width*.375*float32(math.Sin(t)), y, width/4, height, l.screen.Color)
		return
	}
	d := max(2, size*.006)
	for i := range 10 {
		a := t - float64(i)*math.Pi/5
		color := l.screen.Color
		color.A *= 1 - float32(i)*.09
		launchSprite(c, l.white, x+size*.024*float32(math.Cos(a))-d/2, y+size*.024*float32(math.Sin(a))-d/2, d, d, color)
	}
}
