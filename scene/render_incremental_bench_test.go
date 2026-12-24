package scene

import (
	"fmt"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

// This driver measures engine CPU submission work, not GPU execution time.
type incrementalTestDriver struct {
	canvasTestDriver
	targetBegins int
	targetClears int
}

func (d *incrementalTestDriver) CreateRenderTarget(render.RenderTargetDescriptor) (render.RenderTargetHandle, render.TextureHandle, error) {
	d.nextID += 2
	return render.NewHandle[render.RenderTargetResource](d.nextID-1, 1), render.NewHandle[render.TextureResource](d.nextID, 1), nil
}
func (d *incrementalTestDriver) ResizeRenderTarget(_ render.RenderTargetHandle, _ render.RenderTargetDescriptor) (render.TextureHandle, error) {
	d.nextID++
	return render.NewHandle[render.TextureResource](d.nextID, 1), nil
}
func (*incrementalTestDriver) DestroyRenderTarget(render.RenderTargetHandle) error { return nil }
func (d *incrementalTestDriver) BeginRenderTarget(_ render.RenderTargetHandle, clear render.RenderTargetClear) error {
	d.targetBegins++
	if clear.ClearColor {
		d.targetClears++
	}
	return nil
}
func (*incrementalTestDriver) EndRenderTarget() error { return nil }

func incrementalRenderFixture(tb testing.TB, count int, covered bool) (*ecs.World, *graphics.Canvas2D, *incrementalTestDriver, []ecs.Entity) {
	tb.Helper()
	driver := &incrementalTestDriver{canvasTestDriver: canvasTestDriver{viewport: render.Rect{Width: 1280, Height: 720}}}
	device, err := render.NewDevice(driver)
	if err != nil {
		tb.Fatal(err)
	}
	device.Activate()
	canvas := graphics.NewCanvas2D(device, 1280, 720)
	tb.Cleanup(func() { _ = canvas.FinishFrame(); device.Destroy() })
	world := ecs.NewWorld()
	graphics.BindFrame(world, canvas)
	RegisterSpriteRenderer2D(world)
	RegisterCameraRenderer2D(world)
	state := RenderWorldFor(world)
	tb.Cleanup(func() { _ = state.Dispose() })
	state.Cameras = []ExtractedCamera{{Entity: 1, defaultUI: 1, Camera: Camera{Clear: true, ClearColor: graphics.Black}, Pipeline: CameraPipeline2D}}
	entities := make([]ecs.Entity, count)
	for i := range entities {
		bundle := ecs.NewBundle(5)
		bundle.Put(Sprite2D{Shape: RoundedRectShape2D(graphics.White, 0), Width: 10, Height: 5, Alpha: 1})
		bundle.Put(UIGlobalTransform{Matrix: mgl32.Translate3D(float32(i%100)*12, float32(i/100%120)*6, 0)})
		bundle.Put(Visibility{Visible: true})
		bundle.Put(AnchorTopLeft)
		bundle.Put(UIStackIndex(i))
		entities[i] = world.Spawn(bundle)
	}
	if covered {
		bundle := ecs.NewBundle(5)
		bundle.Put(Sprite2D{Shape: RoundedRectShape2D(graphics.Black, 0), Width: 1280, Height: 720, Alpha: 1})
		bundle.Put(UIGlobalTransform{Matrix: mgl32.Ident4()})
		bundle.Put(Visibility{Visible: true})
		bundle.Put(AnchorTopLeft)
		bundle.Put(UIStackIndex(count))
		world.Spawn(bundle)
	}
	return world, canvas, driver, entities
}

func BenchmarkIncrementalRender2D(b *testing.B) {
	for _, count := range []int{1000, 10000} {
		for _, mode := range []string{"stable", "color", "move", "fractional", "scroll", "scrollPixel", "scrollHalf", "all", "allMixed", "covered"} {
			b.Run(fmt.Sprintf("%d/%s", count, mode), func(b *testing.B) {
				world, canvas, driver, entities := incrementalRenderFixture(b, count, mode == "covered")
				stride := float32(128)
				switch mode {
				case "allMixed":
					// Painter order differs from ECS iteration but stays stable.
					for i, entity := range entities {
						*world.GetMut[UIStackIndex](entity) = UIStackIndex(i * 7919 % count)
					}
				case "scrollPixel":
					stride = 1
				case "scrollHalf":
					stride = .5
				}
				context := &ecs.SystemContext{World: world}
				frame := func() {
					if err := extractRender2D(context); err != nil {
						b.Fatal(err)
					}
					if err := renderCameras(context); err != nil {
						b.Fatal(err)
					}
					if err := canvas.FinishFrame(); err != nil {
						b.Fatal(err)
					}
				}
				step := func(i int) {
					switch mode {
					case "color", "covered":
						world.GetMut[Sprite2D](entities[0]).Shape.Fill.R = float32(i & 1)
					case "move":
						world.GetMut[UIGlobalTransform](entities[0]).Matrix[12] = float32(i&1) * 600
					case "fractional":
						world.GetMut[UIGlobalTransform](entities[0]).Matrix[12] = float32(i&1) * .5
					case "all", "allMixed":
						for _, entity := range entities {
							world.GetMut[Sprite2D](entity).Shape.Fill.R = float32(i & 1)
						}
					case "scroll", "scrollPixel", "scrollHalf":
						for j, entity := range entities {
							world.GetMut[UIGlobalTransform](entity).Matrix[12] = float32(j%100)*12 + float32(i&1)*stride
						}
					}
					frame()
				}
				for i := range 8 {
					step(i)
				}
				driver.sprites, driver.shapes = 0, 0
				b.ReportAllocs()
				b.ResetTimer()
				for i := range b.N {
					step(i)
				}
				b.StopTimer()
				b.ReportMetric(float64(driver.sprites+driver.shapes)/float64(b.N), "instances/op")
			})
		}
	}
}

func BenchmarkCompositeScrollLayer2D(b *testing.B) {
	for _, mode := range []string{"step", "reverse", "half", "overlay", "world"} {
		b.Run(mode, func(b *testing.B) {
			w, c, d, _ := incrementalRenderFixture(b, 0, false)
			fragments := make([]UIShapeFragment2D, 10000)
			for i := range fragments {
				fragments[i] = UIShapeFragment2D{Shape: RoundedRectShape2D(graphics.White, 0), X: float32(i%100) * 12, Y: float32(i/100) * 10, Width: 10, Height: 6}
			}
			spawn := w.NewSpawner2[UIGlobalTransform, Visibility]()
			e := spawn.Spawn(UIGlobalTransform{Matrix: mgl32.Ident4(), clip: clipRect2D{valid: true, minX: 10, minY: 10, maxX: 1210, maxY: 710}}, Visibility{Visible: true})
			SetUIShapeFragments2D(w, e, fragments)
			state := RenderWorldFor(w)
			var bg ecs.Entity
			if mode == "overlay" {
				state.Cameras[0].Camera.Clear = false
			}
			if mode == "world" {
				objects := w.NewSpawner3[GlobalTransform, Visibility, Sprite2D]()
				bg = objects.Spawn(GlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, Sprite2D{Shape: RoundedRectShape2D(graphics.White, 0), Width: 640, Height: 480, Alpha: 1})
			}
			ctx := &ecs.SystemContext{World: w}
			frame := func(i int) {
				switch mode {
				case "step":
					w.GetMut[UIGlobalTransform](e).Matrix[13] = -float32(min(i%512, 512-i%512))
				case "reverse":
					w.GetMut[UIGlobalTransform](e).Matrix[13] = -float32(i & 1)
				case "half":
					w.GetMut[UIGlobalTransform](e).Matrix[13] = -.5 * float32(i&1)
				case "world":
					w.GetMut[GlobalTransform](bg).Matrix[12] = float32(i & 1)
				}
				if err := extractRender2D(ctx); err != nil {
					b.Fatal(err)
				}
				if err := renderCameras(ctx); err != nil {
					b.Fatal(err)
				}
				if err := c.FinishFrame(); err != nil {
					b.Fatal(err)
				}
			}
			for i := range 16 {
				frame(i + 496)
			}
			d.sprites, d.shapes = 0, 0
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				frame(i)
			}
			b.StopTimer()
			b.ReportMetric(float64(d.sprites+d.shapes)/float64(b.N), "instances/op")
		})
	}
}
