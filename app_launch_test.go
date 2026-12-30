package onix

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/resource"
	"github.com/onix-engine/onix/window"
)

type launchDriver struct {
	render.Driver
	view    render.Rect
	frame   int
	sprites int
}

func (d *launchDriver) BeginFrame(render.Color) error  { d.frame++; return nil }
func (d *launchDriver) SetViewport(v render.Rect)      { d.view = v }
func (d *launchDriver) Viewport() render.Rect          { return d.view }
func (*launchDriver) SetBlend(render.BlendState) error { return nil }
func (*launchDriver) CreateTexture(render.TextureDescriptor, []byte) (render.TextureHandle, error) {
	return render.NewHandle[render.TextureResource](1, 1), nil
}
func (*launchDriver) DestroyTexture(render.TextureHandle) error { return nil }
func (d *launchDriver) DrawSprites(b render.SpriteBatch) error {
	d.sprites += len(b.Instances)
	return nil
}
func (*launchDriver) Destroy() {}

func TestLaunchDrawRestoresViewportAndReusesBuffers(t *testing.T) {
	view := render.Rect{X: 11, Y: 13, Width: 99, Height: 200}
	d := &launchDriver{view: view}
	app := NewApp()
	app.Context = &window.Context{Width: 160, Height: 240}
	app.Device = rendertest.Activate(t, d)
	now := time.Unix(1, 0)
	app.now = func() time.Time { return now }
	screen := LaunchScreen{Style: "spinner", Color: graphics.White, Delay: 500 * time.Millisecond}
	l := moduleLaunch{screen: &screen, started: now}
	if err := l.draw(app); err != nil || d.frame != 1 || d.sprites != 0 || d.view != view {
		t.Fatal("incorrect initial submission", err, d)
	}
	now = now.Add(time.Second)
	for _, style := range []string{"spinner", "bar"} {
		d.sprites = 0
		screen.Style = style
		screen.TrackColor = graphics.White
		if err := l.draw(app); err != nil || d.sprites == 0 || d.view != view {
			t.Fatal("missing loading animation", err, d)
		}
		if n := testing.AllocsPerRun(100, func() {
			if err := l.draw(app); err != nil {
				t.Fatal(err)
			}
		}); n != 0 {
			t.Fatalf("%s warm frame allocated %g times", style, n)
		}
	}
	l.close()
}

func TestLaunchLoadErrorAndCancellation(t *testing.T) {
	app := NewApp()
	failure := errors.New("mount failed")
	l := moduleLaunch{load: func(context.Context) (launchProject, error) { return launchProject{}, failure }}
	if ready, drawn, err := l.advance(app, false); ready || drawn || err != nil {
		t.Fatal("unexpected first step", ready, drawn, err)
	}
	if err := l.open.WaitCPU(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ready, drawn, err := l.advance(app, false); ready || drawn || !errors.Is(err, failure) {
		t.Fatal("mount failure did not reach the host", ready, drawn, err)
	}
	l.close()

	l = moduleLaunch{load: func(ctx context.Context) (launchProject, error) {
		<-ctx.Done()
		return launchProject{}, ctx.Err()
	}}
	if _, _, err := l.advance(app, false); err != nil {
		t.Fatal(err)
	}
	l.close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := l.open.WaitCPU(ctx); err != nil || l.open.State() != resource.PreparationCancelled {
		t.Fatal("closing the window did not cancel preparation", err)
	}
}
