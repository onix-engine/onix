//go:build linux && cgo && !android && !onix_drm

package scene_test

import (
	"bytes"
	"os"
	"runtime"
	"slices"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/scene"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
	"github.com/onix-engine/onix/window"
)

type compositeNativeDriver struct {
	render.Driver
	render.RenderTargetDriver
	created  []render.RenderTargetHandle
	output   []func() error
	inTarget bool
}

func (d *compositeNativeDriver) BeginRenderTarget(handle render.RenderTargetHandle, clear render.RenderTargetClear) error {
	d.inTarget = true
	return d.RenderTargetDriver.BeginRenderTarget(handle, clear)
}

func (d *compositeNativeDriver) EndRenderTarget() error {
	d.inTarget = false
	return d.RenderTargetDriver.EndRenderTarget()
}

func (d *compositeNativeDriver) DrawSprites(batch render.SpriteBatch) error {
	if !d.inTarget {
		batch.Instances, batch.Draws = slices.Clone(batch.Instances), slices.Clone(batch.Draws)
		d.output = append(d.output, func() error { return d.Driver.DrawSprites(batch) })
	}
	return d.Driver.DrawSprites(batch)
}

func (d *compositeNativeDriver) DrawShapes(batch render.ShapeBatch) error {
	if !d.inTarget {
		batch.Instances = slices.Clone(batch.Instances)
		d.output = append(d.output, func() error { return d.Driver.DrawShapes(batch) })
	}
	return d.Driver.DrawShapes(batch)
}

func (d *compositeNativeDriver) CreateRenderTarget(desc render.RenderTargetDescriptor) (render.RenderTargetHandle, render.TextureHandle, error) {
	handle, texture, err := d.RenderTargetDriver.CreateRenderTarget(desc)
	if err == nil {
		d.created = append(d.created, handle)
	}
	return handle, texture, err
}

// Compare raw attachment pixels against a fresh full render. This test never
// launches the editor, captures screenshots or relies on visual inspection.
func TestNativeComposite2DMatchesFullRender(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("requires Xvfb or an X display")
	}
	context := window.NewContext(768, 512, "incremental attachment regression", window.Options{})
	defer runtime.UnlockOSThread()
	defer context.Destroy()
	native := context.Device.Driver()
	driver := &compositeNativeDriver{Driver: native, RenderTargetDriver: native.(render.RenderTargetDriver)}
	device, err := render.NewDevice(driver)
	if err != nil {
		t.Fatal(err)
	}
	device.Activate()
	canvas := graphics.NewCanvas2D(device, 768, 512)
	defer context.Device.Activate()
	world := ecs.NewWorld()
	graphics.BindFrame(world, canvas)
	scene.RegisterSpriteRenderer2D(world)
	scene.RegisterTextRenderer2D(world)
	scene.RegisterCameraRenderer2D(world)
	camera := scene.SpawnCamera2D(world)
	spawn := world.NewSpawner5[scene.Sprite2D, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex]()
	background := spawn.Spawn(scene.Sprite2D{Shape: scene.RoundedRectShape2D(graphics.ColorFromRGB(20, 60, 110), 0), Width: 350, Height: 230, Alpha: 1}, scene.UIGlobalTransform{Matrix: mgl32.Translate3D(7, 5, 0)}, scene.Visibility{Visible: true}, scene.AnchorTopLeft, 0)
	foreground := spawn.Spawn(scene.Sprite2D{Shape: scene.RoundedRectShape2D(graphics.ColorFromRGBA(240, 70, 20, 150), 17), Width: 180, Height: 100, Alpha: .8}, scene.UIGlobalTransform{Matrix: mgl32.Translate3D(95, 65, 0)}, scene.Visibility{Visible: true}, scene.AnchorTopLeft, 1)
	underClip := spawn.Spawn(scene.Sprite2D{Shape: scene.RoundedRectShape2D(graphics.ColorFromRGB(210, 10, 90), 0), Width: 128, Height: 128, Alpha: 1}, scene.UIGlobalTransform{Matrix: mgl32.Translate3D(384, 256, 0)}, scene.Visibility{Visible: true}, scene.AnchorTopLeft, 3)
	clipped := spawn.Spawn(scene.Sprite2D{Shape: scene.RoundedRectShape2D(graphics.White, 0), Width: 256, Height: 256, Alpha: 1}, scene.UIGlobalTransform{Matrix: mgl32.Translate3D(384, 256, 0)}, scene.Visibility{Visible: true}, scene.AnchorTopLeft, 4)
	if err := world.Insert(clipped, scene.UITransformFromXY(384, 256)); err != nil {
		t.Fatal(err)
	}
	if err := world.Insert(clipped, scene.ClipRect2D{X: .25, Y: .25, Width: 127.5, Height: 127.5}); err != nil {
		t.Fatal(err)
	}
	text := scene.NewText2D("Tile boundary: Aa界\nTransparent overlap")
	text.Font, text.FontSize, text.LCD = notosanssc.NotoSansSCRegular, 20, true
	text.Color = graphics.ColorFromRGB(240, 230, 180)
	text.ShadowX, text.ShadowY, text.ShadowColor = 3, 2, graphics.ColorFromRGBA(0, 0, 0, 160)
	textSpawn := world.NewSpawner5[scene.Text2D, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex]()
	label := textSpawn.Spawn(text, scene.UIGlobalTransform{Matrix: mgl32.Translate3D(105, 120, 0)}, scene.Visibility{Visible: true}, scene.AnchorTopLeft, 2)
	scene.SetUIShapeFragments2D(world, clipped, []scene.UIShapeFragment2D{{
		Shape: scene.RoundedRectShape2D(graphics.ColorFromRGB(60, 90, 180), 0), StackOffset: 1,
		X: 6, Y: 17, Width: 120, Height: 2,
	}})
	state, _ := world.GetResource[*scene.RenderWorld]()
	defer state.Dispose()
	var reference, capture *render.RenderTarget
	defer func() {
		if reference != nil {
			_ = reference.Dispose()
		}
		if capture != nil {
			_ = capture.Dispose()
		}
	}()
	var referenceHandle render.RenderTargetHandle
	var captureHandle render.RenderTargetHandle
	pixels, expected := make([]byte, 768*512*4), make([]byte, 768*512*4)
	expectDirect := false
	check := func(name string) {
		t.Helper()
		driver.output = driver.output[:0]
		if err := scene.SyncUIGlobalTransformSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		context := &ecs.SystemContext{World: world}
		if err := scene.ExtractCameras(context); err != nil {
			t.Fatal(err)
		}
		if err := scene.ExtractRender2DSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		if err := scene.RenderCamerasSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		if err := canvas.FinishFrame(); err != nil {
			t.Fatal(err)
		}
		if err := device.Present(); err != nil {
			t.Fatal(err)
		}
		if state.Composite2D.Direct != expectDirect || !expectDirect && state.Composite2D.CacheBytes == 0 {
			t.Fatalf("%s selected the wrong path: %+v", name, state.Composite2D)
		}
		read := native.(render.RenderTargetReadbackDriver)
		if reference == nil {
			reference, err = render.NewRenderTarget(render.RenderTargetDescriptor{Width: 768, Height: 512})
			if err != nil {
				t.Fatal(err)
			}
			_, err = reference.ColorTextureFor(device)
			if err != nil {
				t.Fatal(err)
			}
			referenceHandle = driver.created[len(driver.created)-1]
			capture, err = render.NewRenderTarget(render.RenderTargetDescriptor{Width: 768, Height: 512})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = capture.ColorTextureFor(device); err != nil {
				t.Fatal(err)
			}
			captureHandle = driver.created[len(driver.created)-1]
		}
		clear := world.GetRef[scene.Camera](camera).ClearColor
		if err := canvas.DrawTo(capture, render.RenderTargetClear{Color: render.Color(clear), ClearColor: true}, func() error {
			for _, draw := range driver.output {
				if err := draw(); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		width, height := canvas.Size()
		if err := canvas.DrawToSize(reference, render.RenderTargetClear{Color: render.Color(clear), ClearColor: true}, width, height, func() error {
			scene.Draw2D(canvas, world, scene.DrawViews2D{World: mgl32.Ident4(), UI: mgl32.Ident4()})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := canvas.FinishFrame(); err != nil {
			t.Fatal(err)
		}
		if err := device.Present(); err != nil {
			t.Fatal(err)
		}
		if err := read.ReadRenderTarget(captureHandle, render.TextureRegion{Width: 768, Height: 512}, pixels); err != nil {
			t.Fatal(err)
		}
		if err := read.ReadRenderTarget(referenceHandle, render.TextureRegion{Width: 768, Height: 512}, expected); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(pixels, expected) {
			count, first := 0, -1
			for i := range pixels {
				if pixels[i] != expected[i] {
					// Reused pixels retain the original shader interpolation. A full
					// raster at the translated position can round an antialiased edge
					// to the adjacent 8-bit value, even for an integer tile offset.
					delta := int(pixels[i]) - int(expected[i])
					// Intermediate RGBA8 alpha layers can also round once before
					// the final blend with the changing background.
					if !expectDirect && (state.Composite2D.ReusedTiles > 0 || state.Composite2D.Tiles == 0) && delta >= -1 && delta <= 1 {
						continue
					}
					count++
					if first < 0 {
						first = i
					}
				}
			}
			if count != 0 {
				t.Fatalf("%s: %d differing channels; first pixel=(%d,%d), channel=%d cached=%d full=%d", name, count, first/4%768, first/4/768, first%4, pixels[first], expected[first])
			}
		}
		world.Maintain()
	}
	check("initial")
	check("stable")
	for _, x := range []float32{95.5, 95.25, 95} {
		// The reference Draw2D takes mutable text access. Consume that
		// revision before exercising a geometry-only incremental update.
		if err := scene.ExtractRender2DSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		world.GetMut[scene.UIGlobalTransform](foreground).Matrix[12] = x
		check("fractional shape motion")
		if stats := state.Preparation2D; stats.Extracted != 0 || stats.PropertiesUpdated != 1 {
			t.Fatalf("expected only a shape translation: %+v", stats)
		}
	}
	for _, entity := range []ecs.Entity{background, foreground, label} {
		world.GetMut[scene.UIGlobalTransform](entity).Matrix[12] += 128
	}
	check("tile scroll")
	if state.Composite2D.ReusedTiles == 0 {
		t.Fatal("scroll did not reuse pixels")
	}
	for _, entity := range []ecs.Entity{background, foreground, label} {
		world.GetMut[scene.UIGlobalTransform](entity).Matrix[12] -= 128
	}
	check("reverse tile scroll")
	world.GetMut[scene.ClipRect2D](clipped).Width = 95.5
	check("fractional clip update")
	scene.SetUIShapeFragmentFill2D(world, clipped, 0, graphics.ColorFromRGB(200, 90, 180))
	check("fragment color")
	world.GetMut[scene.Sprite2D](foreground).Shape.Fill = graphics.ColorFromRGBA(0, 220, 30, 90)
	check("alpha color")
	world.GetMut[scene.UIGlobalTransform](foreground).Matrix = mgl32.Translate3D(205.25, 30.5, 0).Mul4(mgl32.HomogRotate3DZ(.17))
	check("rotated move")
	world.GetMut[scene.Text2D](label).SetValue("Updated text 界\nOverlap")
	check("text")
	world.GetMut[scene.Visibility](foreground).Visible = false
	check("hide")
	world.SetIfChanged(background, scene.UIStackIndex(5))
	check("reorder")
	world.Despawn(background)
	check("remove")
	canvas.SetRasterScale(1.25)
	check("fractional raster density")
	world.GetMut[scene.UIGlobalTransform](label).Matrix[12] += 128
	check("fractional raster density scroll")

	canvas.Resize(384, 256)
	canvas.SetRasterScale(2)
	world.GetMut[scene.UIGlobalTransform](label).Matrix = mgl32.Translate3D(6.25, 30, 0)
	world.GetMut[scene.Visibility](foreground).Visible = true
	world.GetMut[scene.Sprite2D](foreground).Width = 48
	world.GetMut[scene.Sprite2D](foreground).Height = 37
	check("2x physical viewport with LCD text")
	world.GetMut[scene.UIGlobalTransform](foreground).Matrix = mgl32.Translate3D(72.5, 66.25, 0)
	check("2x sparse damage")
	canvas.Resize(510, 341)
	canvas.SetRasterScale(1.5)
	check("uneven physical viewport")
	world.GetMut[scene.UIGlobalTransform](foreground).Matrix = mgl32.Translate3D(147.5, 140, 0)
	check("uneven sparse damage")
	world.GetMut[scene.Text2D](label).LCD = false
	cam := world.GetMut[scene.Camera](camera)
	cam.Clear = false
	cam.ClearColor = graphics.ColorFromRGB(40, 70, 110)
	check("transparent UI")
	world.GetMut[scene.Camera](camera).ClearColor = graphics.ColorFromRGB(220, 135, 58)
	check("changed background")
	world.GetMut[scene.Visibility](foreground).Visible = false
	check("transparent removal")

	for _, entity := range []ecs.Entity{foreground, underClip, clipped, label} {
		world.Despawn(entity)
	}
	canvas.Resize(384, 256)
	canvas.SetRasterScale(2)
	areas := world.NewSpawner3[scene.UITransform, scene.ClipRect2D, scene.UIScroll]()
	area := areas.Spawn(scene.UITransformFromXY(11, 7), scene.ClipRect2D{Width: 310, Height: 200}, scene.UIScroll{Vertical: true, ContentSize: mgl32.Vec2{310, 420}})
	contents := world.NewSpawner3[scene.UITransform, scene.Parent, scene.Visibility]()
	content := contents.Spawn(scene.UITransformFromXY(0, 0), scene.Parent{Entity: area}, scene.Visibility{Visible: true})
	fragments := make([]scene.UIShapeFragment2D, 120)
	for i := range fragments {
		fragments[i] = scene.UIShapeFragment2D{X: float32(i%6)*55 - 10, Y: float32(i/6) * 21, Width: 52, Height: 16, Shape: scene.RoundedRectShape2D(graphics.ColorFromRGBA(uint8(10+i), 100, uint8(i*2), 160), 3)}
	}
	scene.SetUIShapeFragments2D(world, content, fragments)
	check("clipped surface")
	for _, i := range []int{1, 2, 32, 64, 65, 66, 68, 67} {
		world.GetMut[scene.UIScroll](area).Position[1] = -float32(i)
		world.GetMut[scene.UITransform](content).Translation.Y.Value = -float32(i)
		check("scroll and refill")
		if i == 2 && (state.Composite2D.RasterPixels != 0 || state.Preparation2D.PropertiesUpdated != 0) {
			t.Fatalf("scroll did not reuse the retained list and pixels: %+v %+v", state.Preparation2D, state.Composite2D)
		}
	}
	scene.SetUIShapeFragmentFill2D(world, content, 30, graphics.White)
	check("scroll paint invalidation")
	canvas.Resize(768, 512)
	canvas.SetRasterScale(1)
	check("normal density")
	for _, i := range []int{68, 69, 70} {
		world.GetMut[scene.UITransform](content).Translation.Y.Value = -float32(i)
		check("1x scroll")
	}
	for _, i := range []int{1, 2, 3} {
		world.GetMut[scene.UITransform](content).Translation.X.Value = -float32(i)
		check("horizontal scroll")
	}
	expectDirect = true
	for _, x := range []float32{-3.5, -4.25, -4.5} {
		world.GetMut[scene.UITransform](content).Translation.X.Value = x
		check("fractional scroll")
	}
	expectDirect = false
	check("fractional scroll stopped")
	check("idle after fractional scroll")
}
