// Run with go run ./examples/rigby2d from the Onix repository root.
package main

import (
	_ "embed"
	"fmt"

	"github.com/onix-engine/onix"
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/png"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/rigby2d"
	"github.com/onix-engine/onix/scene"
)

const (
	width, height    = 1080, 720
	originX, originY = width / 2, 395
)

//go:embed resources/pip.skel
var skeleton []byte

//go:embed resources/pip.atlas
var atlas []byte

//go:embed resources/pip.png
var sheet []byte

//go:embed resources/stage.png
var background []byte

//go:embed resources/controls.png
var controls []byte

type demo struct {
	player           *rigby2d.Player
	stage, ui, parts *graphics.Texture
	paused, bones    bool
}

func (d *demo) load() error {
	options := graphics.TextureOptions{Usage: graphics.ResourceUsageGPU, PremultiplyAlpha: true}
	var err error
	if d.parts, err = png.Decode(sheet, options); err != nil {
		return err
	}
	data, err := rigby2d.Load(skeleton, atlas, map[string]*graphics.Texture{"pip.png": d.parts})
	if err != nil {
		return err
	}
	d.player = rigby2d.NewPlayer(data)
	// Track 1 only animates the eyes. Changing the body animation keeps its clock running.
	if _, err = d.player.Play(1, "blink", true, 0); err != nil {
		return err
	}
	if err = d.play("wave"); err != nil {
		return err
	}
	if d.stage, err = png.Decode(background, options); err != nil {
		return err
	}
	d.ui, err = png.Decode(controls, options)
	return err
}

func (d *demo) dispose() {
	_ = d.parts.Dispose()
	_ = d.stage.Dispose()
	_ = d.ui.Dispose()
}

func (d *demo) play(name string) error {
	d.paused = false
	loop := name == "hover"
	if _, err := d.player.Play(0, name, loop, .2); err != nil {
		return err
	}
	if !loop {
		// Begin fading back to hover 250 ms before the one-shot ends.
		_, err := d.player.Queue(0, "hover", true, .25, -1)
		return err
	}
	return nil
}

func (d *demo) update(s *input.State, dt float32) error {
	pointer := s.Pointer()
	for i, b := range buttons {
		if !s.KeyPressed(b.key) && !(pointer.Pressed && b.contains(pointer.PressX, pointer.PressY)) {
			continue
		}
		switch i {
		case skinButton:
			skin := "nova"
			if d.player.Skin() == skin {
				skin = "default"
			}
			if err := d.player.SetSkin(skin); err != nil {
				return err
			}
		case bonesButton:
			d.bones = !d.bones
		case pauseButton:
			d.paused = !d.paused
		default:
			if err := d.play(b.clip); err != nil {
				return err
			}
		}
	}
	if !d.paused {
		d.player.Update(dt)
	} else if s.KeyPressed(input.KeyPeriod) {
		d.player.Update(1.0 / 60)
	}
	return nil
}

func (d *demo) draw(canvas *graphics.Canvas2D) error {
	canvas.ClearColor(graphics.Black)
	canvas.BindTexture(d.stage)
	canvas.DrawTintedAffine([6]float32{width, 0, 0, 0, height, 0}, [6]float32{1, 0, 0, 0, 1, 0}, graphics.White, 1, [4][4]float32{})
	if err := d.player.Draw(canvas, mgl32.Translate3D(originX, originY, 0)); err != nil {
		return err
	}
	d.drawOverlay(canvas)
	return nil
}

func run() error {
	var d demo
	defer d.dispose()
	if err := d.load(); err != nil {
		return fmt.Errorf("load PIP-01: %w", err)
	}

	app := onix.NewApp()
	if err := app.AddSystem(onix.StageFrameUpdate, ecs.SystemConfig{
		Name: "animate", System: func(ctx *ecs.SystemContext) error {
			s, _ := ctx.World.GetResource[*input.State]()
			clock, _ := ctx.World.GetResource[*scene.Time]()
			return d.update(s, clock.DeltaSeconds())
		},
	}); err != nil {
		return err
	}
	if err := app.AddSystem(onix.StageRender, ecs.SystemConfig{
		Name: "draw", System: func(ctx *ecs.SystemContext) error {
			return d.draw(graphics.CanvasFor(ctx.World))
		},
	}); err != nil {
		return err
	}
	app.SetWindowSize(width, height)
	app.SetWindowTitle("Rigby2D · PIP-01")
	return app.Run()
}

func main() {
	if err := run(); err != nil {
		panic(err)
	}
}
