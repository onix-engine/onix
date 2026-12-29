// Run with go run ./examples/simulation. Space toggles a 30 ms simulation
// delay. The top marker uses the latest pose and the bottom one interpolates.
package main

import (
	"fmt"
	"math"
	"time"

	"github.com/onix-engine/onix"
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/scene"
)

type motion struct {
	previous, current scene.Transform
	delay             time.Duration
}

func move(ctx *ecs.SystemContext) error {
	state, _ := ctx.World.GetResource[*input.State]()
	clock, _ := ctx.World.GetResource[*scene.Time]()
	m := ctx.World.GetResourceMut[motion]()
	if state.KeyPressed(input.KeySpace) {
		m.delay = 30*time.Millisecond - m.delay
	}
	time.Sleep(m.delay)
	m.previous = m.current
	m.current.Translation[0] = 260 * float32(math.Sin(clock.Elapsed.Seconds()*3))
	return nil
}

func main() {
	app := onix.NewApp()
	app.World.InsertResource(scene.RenderSettings2D{ClearColor: graphics.ColorFromRGB(18, 25, 40)})
	if err := app.InstallSystems[onix.Render2D](); err != nil {
		panic(err)
	}
	app.SetWindowSize(720, 280)
	app.SetWindowTitle("Onix   |   Space toggles the 30 ms delay")

	sprites := app.World.NewSpawner3[scene.Transform, scene.Sprite2D, scene.Visibility]()
	marker := func(y float32, color graphics.ColorRGBA) ecs.Entity {
		sprite := scene.Sprite2D{Shape: scene.RoundedRectShape2D(color, 16), Width: 32, Height: 32, Alpha: 1}
		return sprites.Spawn(scene.TransformFromXYZ(0, y, 0), sprite, scene.Visibility{Visible: true})
	}
	raw := marker(48, graphics.ColorFromRGB(255, 179, 87))
	smooth := marker(-48, graphics.ColorFromRGB(64, 220, 196))

	app.World.InsertResource(motion{previous: scene.NewTransform(), current: scene.NewTransform()})
	if err := app.AddSystem(onix.StageUpdate, ecs.SystemConfig{Name: "move", System: move}); err != nil {
		panic(err)
	}

	start := time.Now()
	var frames, ticks uint64
	if err := app.AddSystem(onix.StageFrameUpdate, ecs.SystemConfig{Name: "show_motion", System: func(ctx *ecs.SystemContext) error {
		m, _ := ctx.World.GetResource[motion]()
		fixed, _ := ctx.World.GetResource[*scene.FixedTime]()
		ctx.World.GetMut[scene.Transform](raw).Translation[0] = m.current.Translation[0]
		ctx.World.GetMut[scene.Transform](smooth).Translation[0] = m.previous.Interpolate(m.current, fixed.OverstepFraction()).Translation[0]
		frames++
		if elapsed := time.Since(start); elapsed >= time.Second {
			app.SetWindowTitle(fmt.Sprintf("%.1f FPS   |   %.1f TPS   |   Delay %s   |   Space to toggle",
				float64(frames)/elapsed.Seconds(), float64(fixed.Frame-ticks)/elapsed.Seconds(), m.delay))
			start, frames, ticks = time.Now(), 0, fixed.Frame
		}
		return nil
	}}); err != nil {
		panic(err)
	}
	if err := app.Run(); err != nil {
		panic(err)
	}
}
