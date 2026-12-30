//go:build linux && cgo && !android && !openharmony && !onix_drm

package onix

import (
	"context"
	"image"
	"io/fs"
	"os"
	"os/exec"
	"testing"
	"testing/fstest"
	"time"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/resource"
	"github.com/onix-engine/onix/scene"
)

// Exercise the real window loop with delayed package I/O, without screenshots.
func TestLaunchGameHandoff(t *testing.T) {
	if os.Getenv("ONIX_TEST_LAUNCH") != "1" {
		tool, err := exec.LookPath("xvfb-run")
		if err != nil {
			t.Skip("launch integration requires xvfb-run")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tool, "-a", os.Args[0], "-test.run=^TestLaunchGameHandoff$", "-test.timeout=15s")
		cmd.Env = append(os.Environ(), "ONIX_TEST_LAUNCH=1", "ONIX_LINUX_BACKEND=x11")
		cmd.WaitDelay = time.Second
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("launch: %v\n%s", err, output)
		}
		return
	}
	compiled := appModuleFixture(t, `{}`)
	data, err := project.MarshalCompiledProject(compiled)
	if err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	app.SetIdleEnabled(true)
	app.SetRenderMode(RenderOnDemand)
	gate := make(chan struct{})
	resource.RegisterDefaultLoader(func() error {
		<-gate
		return resource.SetDefault(fstest.MapFS{project.CompiledProjectFile: &fstest.MapFile{Data: data}})
	})
	var draws, starts, ticks, presents int
	logo := graphics.TextureFromOwnedImage(image.NewNRGBA(image.Rect(0, 0, 4, 2)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault})
	now := time.Unix(10, 0)
	app.now = func() time.Time {
		now = now.Add(40 * time.Millisecond)
		if l, ok := app.launch.(*moduleLaunch); ok && l.open != nil {
			if app.inputBound || app.startupRan || app.fixedTime.Frame != 0 {
				t.Fatal("startup advanced the game")
			}
			draws++
			if draws == 5 {
				app.SetViewport(135, 90)
				close(gate)
			}
		}
		return now
	}
	if err := app.AddSystem(StageStartup, ecs.SystemConfig{Name: "entry", System: func(*ecs.SystemContext) error {
		starts++
		if app.Modules().Manager().Active() == nil || !logo.Valid() || app.inputBound {
			t.Fatal("early handoff")
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.AddSystem(StageFixedUpdate, ecs.SystemConfig{Name: "tick", System: func(*ecs.SystemContext) error { ticks++; return nil }}); err != nil {
		t.Fatal(err)
	}
	config := ModuleLaunch{
		Window:   project.WindowConfig{Width: 180, Height: 120},
		Viewport: project.SizeConfig{Width: 120, Height: 120},
		Install:  func(app *App) error { return app.InstallSystems[Render2D]() },
		Registry: func() (module.Registry, error) { return module.Registry{}, nil },
		Options:  func(source fs.FS) module.Options { return module.Options{Source: source} },
		Screen:   &LaunchScreen{Logo: func() (*graphics.Texture, error) { return logo, nil }, LogoScale: .3, Style: "bar", Color: graphics.White},
		FirstGameFrame: func() {
			presents++
			clock, _ := app.World.GetResource[*scene.Time]()
			if clock.Elapsed != 0 || app.launch != nil || !app.inputBound || logo.Valid() {
				t.Fatal("handoff did not reset resources and game clock")
			}
			app.RequestClose()
		},
	}
	if err := app.RunModules[module.FullContent](config); err != nil {
		t.Fatal(err)
	}
	if draws < 5 || starts != 1 || ticks != 1 || presents != 1 {
		t.Fatal(draws, starts, ticks, presents)
	}
}
