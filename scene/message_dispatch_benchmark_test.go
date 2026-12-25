package scene

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
)

// Both readers process the same payloads; setup is outside the timed region.
func BenchmarkMessageReaderInputEvents(b *testing.B) {
	for _, borrow := range []bool{false, true} {
		name := "ReadInto"
		if borrow {
			name = "All"
		}
		b.Run(name, func(b *testing.B) {
			world := ecs.NewWorld()
			for i := range 100 {
				world.WriteMessage(InputEvent{X: float32(i), Kind: InputEventMove})
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				var reader ecs.MessageReader[InputEvent]
				if borrow {
					for event := range reader.All(world) {
						benchmarkTotal += event.X
					}
				} else {
					for _, event := range reader.ReadInto(world, nil) {
						benchmarkTotal += event.X
					}
				}
			}
		})
	}
}

func BenchmarkDispatchInputSamePosition1000(b *testing.B) {
	world := ecs.NewWorld()
	state := input.NewState()
	world.InsertResource(state)
	camera := SpawnCamera2D(world)
	component := world.GetMut[Camera](camera)
	component.UpdateViewport(200, 100)
	if err := SyncGlobalTransformSystem("").Run(world); err != nil {
		b.Fatal(err)
	}
	spawner := world.NewSpawner3[InputTarget2D, UIGlobalTransform, Visibility]()
	for range 1000 {
		spawner.Spawn(InputTarget2D{Width: 10, Height: 10}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true})
	}
	context := &ecs.SystemContext{World: world}
	step := func() {
		state.ReleaseMouse(input.MouseLeft, 100, 50)
		state.EndFrame()
		state.PressMouse(input.MouseLeft, 100, 50)
		if err := dispatchInputEvents2D(context); err != nil {
			b.Fatal(err)
		}
		world.AdvanceMessages()
	}
	step()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		step()
	}
}

func BenchmarkDispatchPointerGrid(b *testing.B) {
	for _, mode := range []string{"move", "repaint", "resize"} {
		b.Run(mode, func(b *testing.B) {
			world := ecs.NewWorld()
			state := input.NewState()
			world.InsertResource(state)
			spawnInputCameraForTest(b, world, 1440, 900)
			spawner := world.NewSpawner5[InputTarget2D, UIGlobalTransform, Visibility, Anchor, Sprite2D]()
			var button ecs.Entity
			for i := range 1000 {
				x, y := float32(i%20)*70, float32(i/20)*18
				button = spawner.Spawn(InputTarget2D{Width: 65, Height: 16}, UIGlobalTransform{Matrix: mgl32.Translate3D(x, y, 0)}, Visibility{Visible: true}, AnchorTopLeft, Sprite2D{Alpha: 1})
			}
			ctx := &ecs.SystemContext{World: world}
			frame := 0
			step := func() {
				state.EndFrame()
				frame++
				state.MoveMouse(float64(20+frame%1400), float64(5+frame%890))
				switch mode {
				case "repaint":
					world.GetMut[Sprite2D](button).Alpha = float32(frame % 2)
				case "resize":
					world.GetMut[InputTarget2D](button).Width = 64 + float32(frame%2)
				}
				if err := dispatchInputEvents2D(ctx); err != nil {
					b.Fatal(err)
				}
				world.AdvanceMessages()
			}
			step()
			if len(world.ScopeValue[inputPickCache2D, inputPickCache2D]().targets) != 1000 {
				b.Fatal("missing hit targets")
			}
			b.ReportAllocs()
			for b.Loop() {
				step()
			}
		})
	}
}

func BenchmarkDispatchInputDrag1000(b *testing.B) {
	world := ecs.NewWorld()
	state := input.NewState()
	world.InsertResource(state)
	camera := SpawnCamera2D(world)
	component := world.GetMut[Camera](camera)
	component.UpdateViewport(200, 100)
	if err := SyncGlobalTransformSystem("").Run(world); err != nil {
		b.Fatal(err)
	}
	spawner := world.NewSpawner3[InputTarget2D, UIGlobalTransform, Visibility]()
	for range 1000 {
		spawner.Spawn(InputTarget2D{Width: 20, Height: 20}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true})
	}
	context := &ecs.SystemContext{World: world}
	state.PressMouse(input.MouseLeft, 1, 1)
	if err := dispatchInputEvents2D(context); err != nil {
		b.Fatal(err)
	}
	tracker, _ := world.GetResource[*inputTracker2D]()
	if !tracker.hasActive {
		b.Fatal("pointer was not captured")
	}
	x := 1.0
	step := func() {
		state.EndFrame()
		x = 3 - x
		state.MoveMouse(x, 1)
		if err := dispatchInputEvents2D(context); err != nil {
			b.Fatal(err)
		}
		world.AdvanceMessages()
	}
	step()
	step()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		step()
	}
}

// A normal function lets the compiler optimize iteration as in a system body.
func BenchmarkMessageReaderInputEventsSystem(b *testing.B) {
	world := ecs.NewWorld()
	for i := range 100 {
		world.WriteMessage(InputEvent{X: float32(i), Kind: InputEventMove})
	}
	b.ReportAllocs()
	for b.Loop() {
		benchmarkTotal += sumBenchmarkInputMessages(world)
	}
}

func sumBenchmarkInputMessages(world *ecs.World) float32 {
	var reader ecs.MessageReader[InputEvent]
	var total float32
	for event := range reader.All(world) {
		total += event.X
	}
	return total
}
