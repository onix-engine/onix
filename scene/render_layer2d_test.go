package scene

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

func TestComposite2DScrollSurfaceReuseAndFallback(t *testing.T) {
	world, canvas, driver, fixed := incrementalRenderFixture(t, 2, false)
	world.SetIfChanged(fixed[1], UIStackIndex(100))
	content := world.NewSpawner3[UIGlobalTransform, Visibility, UIStackIndex]()
	clip := clipRect2D{valid: true, minX: 5, minY: 3, maxX: 360, maxY: 259}
	entity := content.Spawn(UIGlobalTransform{Matrix: mgl32.Ident4(), clip: clip}, Visibility{Visible: true}, 1)
	fragments := make([]UIShapeFragment2D, 512)
	for i := range fragments {
		fragments[i] = UIShapeFragment2D{Y: float32(i), Width: 32, Height: 1, Shape: RoundedRectShape2D(graphics.White, 0)}
	}
	SetUIShapeFragments2D(world, entity, fragments)
	state := RenderWorldFor(world)
	incrementalFrame(t, world, canvas)
	view := state.compositors2D[compositeViewKey2D{Camera: 1}]
	move := func(y float32) {
		world.GetMut[UIGlobalTransform](entity).Matrix[13] = y
		driver.shapes, driver.sprites = 0, 0
		incrementalFrame(t, world, canvas)
	}
	move(-1)
	if view.scroll != (renderBatch2D{1, 513}) || state.Composite2D.RasterPixels == 0 {
		t.Fatalf("incorrect scrolling range: %+v / %+v", view.scroll, state.Composite2D)
	}
	move(-2)
	if driver.shapes != 2 || driver.sprites != 1 || state.Composite2D.PreparedItems != 0 || state.Composite2D.RasterPixels != 0 || state.Preparation2D.PropertiesUpdated != 0 {
		t.Fatalf("expected fixed siblings around a retained surface: %+v / %+v", state.Preparation2D, state.Composite2D)
	}
	begins := driver.targetBegins
	y := float32(-2)
	if allocs := testing.AllocsPerRun(260, func() {
		y--
		move(y)
	}); allocs != 0 || driver.targetBegins != begins+2 {
		t.Fatalf("guard band refills: %d, allocations %g", driver.targetBegins-begins, allocs)
	}
	incrementalFrame(t, world, canvas)
	if state.Composite2D.RasterPixels != 0 {
		t.Fatal("idle scroll repainted")
	}
	world.InsertResource(CompositeSettings2D{MaxCacheBytes: -1})
	move(y - 1)
	if !state.Composite2D.Direct || view.target != nil || state.Items2D[1].transform[13] != y-1 {
		t.Fatal("direct fallback lost the pending offset or retained the target")
	}
	world.RemoveResource[CompositeSettings2D]()
	move(y - 2)
	world.GetMut[UIGlobalTransform](entity).clip.minY++
	move(y - 3)
	if view.scroll.end != 0 || state.Items2D[1].clip.minY != 4 || state.Items2D[1].transform[13] != y-3 {
		t.Fatal("moving clip reused stale scroll pixels")
	}
}

func TestComposite2DUniformTranslationRequiresWholePixelsAndOrder(t *testing.T) {
	w, c, d, entities := incrementalRenderFixture(t, 128, false)
	state := RenderWorldFor(w)
	incrementalFrame(t, w, c)
	view := state.compositors2D[compositeViewKey2D{Camera: 1}]
	move := func(dx float32) {
		for _, e := range entities {
			w.GetMut[UIGlobalTransform](e).Matrix[12] += dx
		}
		incrementalFrame(t, w, c)
	}
	move(1)
	move(1)
	if view.scroll.end != len(entities) || state.Composite2D.RasterPixels != 0 {
		t.Fatal("common move was not reused")
	}
	move(.5)
	if view.scroll.end != 0 {
		t.Fatal("fractional pixel translation reused a scroll layer")
	}
	d.viewport = render.Rect{Width: 2560, Height: 1440}
	c.SetRasterScale(2)
	incrementalFrame(t, w, c)
	move(.5)
	move(.5)
	if view.scroll.end != len(entities) || state.Composite2D.RasterPixels != 0 {
		t.Fatal("one physical pixel at 2x was not reused")
	}
	w.GetMut[UIGlobalTransform](entities[19]).Matrix[13]++
	move(.5)
	if view.scroll.end != 0 {
		t.Fatal("nonuniform translation shifted the entire layer")
	}
}

func TestComposite2DStaticLayerOverDynamicContent(t *testing.T) {
	w, c, d, entities := incrementalRenderFixture(t, 100, false)
	state := RenderWorldFor(w)
	state.Cameras[0].Pipeline = CameraPipeline3D
	draws := 0
	state.cameraRenderers[CameraPipeline3D] = func(*graphics.Canvas2D, *ecs.World, ExtractedCamera) error { draws++; return nil }
	incrementalFrame(t, w, c)
	view := state.compositors2D[compositeViewKey2D{Camera: 1}]
	d.shapes, d.sprites = 0, 0
	incrementalFrame(t, w, c)
	if draws != 2 || view.layer.end != 100 || d.shapes != 0 || d.sprites != 1 || state.Composite2D.RasterPixels != 0 {
		t.Fatal("3D pipeline did not preserve a separate HUD")
	}
	// An external image on either side must be drawn every frame.
	target, err := render.NewRenderTarget(render.RenderTargetDescriptor{Width: 8, Height: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer target.Dispose()
	texture, err := graphics.CreateTextureFromRenderTarget(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 99} {
		*w.GetMut[Sprite2D](entities[i]) = Sprite2DFromTexture(texture)
	}
	incrementalFrame(t, w, c)
	if view.layer != (renderBatch2D{1, 99}) {
		t.Fatalf("dynamic content folded into the UI: %+v", view.layer)
	}
	d.shapes, d.sprites = 0, 0
	w.GetMut[UIGlobalTransform](entities[0]).Matrix[12]++
	incrementalFrame(t, w, c)
	if state.Composite2D.RasterPixels != 0 || d.shapes != 0 || d.sprites != 3 {
		t.Fatalf("dynamic sibling invalidated the HUD: %+v, sprites %d", state.Composite2D, d.sprites)
	}
	clears := d.targetClears
	w.GetMut[Sprite2D](entities[50]).Alpha = .5
	incrementalFrame(t, w, c)
	if d.targetClears != clears+1 || state.Composite2D.RasterPixels != 1280*720 {
		t.Fatal("dirty translucent content did not erase stale ink")
	}
	RegisterTextRenderer2D(w)
	label := NewText2D("A")
	label.Font, label.LCD = outputTestFont(t), true
	spawn := w.NewSpawner4[Text2D, UIGlobalTransform, Visibility, UIStackIndex]()
	spawn.Spawn(label, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, 50)
	incrementalFrame(t, w, c)
	if view.layer.start != 1 || view.layer.end != 51 {
		t.Fatalf("layer crossed an LCD text run: %+v", view.layer)
	}
}

func TestComposite2DDenseWorldMotionKeepsHUD(t *testing.T) {
	w, c, d, ui := incrementalRenderFixture(t, 100, false)
	spawn := w.NewSpawner3[GlobalTransform, Visibility, Sprite2D]()
	var actors [100]ecs.Entity
	for i := range actors {
		actors[i] = spawn.Spawn(GlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, Sprite2D{Shape: RoundedRectShape2D(graphics.White, 0), Width: 10, Height: 10, Alpha: 1})
	}
	incrementalFrame(t, w, c)
	for frame := range 2 {
		for _, e := range actors {
			w.GetMut[GlobalTransform](e).Matrix[12]++
		}
		if frame == 1 {
			w.GetMut[UIGlobalTransform](ui[0]).Matrix[13]++
		}
		begins := d.targetBegins
		incrementalFrame(t, w, c)
		if d.targetBegins-begins != frame {
			t.Fatalf("frame %d: HUD invalidation mismatched world motion", frame)
		}
	}
}

func TestComposite2DRedrawAfterRepeatedExtraction(t *testing.T) {
	for _, opaque := range []bool{true, false} {
		w, c, _, entities := incrementalRenderFixture(t, 100, false)
		state := RenderWorldFor(w)
		state.Cameras[0].Camera.Clear = opaque
		incrementalFrame(t, w, c)
		w.GetMut[Sprite2D](entities[0]).Shape.Fill = graphics.Black
		if err := extractRender2D(&ecs.SystemContext{World: w}); err != nil {
			t.Fatal(err)
		}
		incrementalFrame(t, w, c)
		if state.Composite2D.RasterPixels == 0 {
			t.Errorf("opaque=%t: clean extraction hid an unrendered edit", opaque)
		}
	}
}

func TestComposite2DFractionalScrollAndInterruptedRun(t *testing.T) {
	w, c, d, entities := incrementalRenderFixture(t, 128, false)
	incrementalFrame(t, w, c)
	state := RenderWorldFor(w)
	for _, dx := range []float32{.25, .75, 1.25, 1.5} {
		for i, e := range entities {
			w.GetMut[UIGlobalTransform](e).Matrix[12] = float32(i%100)*12 + dx
		}
		d.shapes = 0
		incrementalFrame(t, w, c)
		if state.Preparation2D.Extracted != 0 || state.Preparation2D.PropertiesUpdated != 0 || !state.Composite2D.Direct || d.shapes != len(entities) {
			t.Fatalf("fractional frame re-extracted or reused stale pixels: %+v %+v", state.Preparation2D, state.Composite2D)
		}
	}
	w.GetMut[UIGlobalTransform](entities[7]).Matrix[13] = 4
	incrementalFrame(t, w, c)
	for i := range entities {
		item := &state.Items2D[i]
		if item.transform != w.GetRef[UIGlobalTransform](item.entity).Matrix || *item.paint != preparePaintItem2D(item, c.Device()) {
			t.Fatalf("interruption lost the pending move at %d", i)
		}
	}
}

func TestComposite2DFractionalScrollRestoresStaticCache(t *testing.T) {
	w, c, d, entities := incrementalRenderFixture(t, 128, false)
	state := RenderWorldFor(w)
	incrementalFrame(t, w, c)
	for _, e := range entities {
		w.GetMut[UIGlobalTransform](e).Matrix[12]++
	}
	incrementalFrame(t, w, c)
	const budget = 1280 * 720 * 4
	if state.Composite2D.CacheBytes <= budget {
		t.Fatal("expected a scroll layer larger than the viewport")
	}
	w.InsertResource(CompositeSettings2D{MaxCacheBytes: budget})
	for _, e := range entities {
		w.GetMut[UIGlobalTransform](e).Matrix[12] += .5
	}
	incrementalFrame(t, w, c)
	if !state.Composite2D.Direct || state.Composite2D.CacheBytes != 0 {
		t.Fatalf("fractional replay retained an oversized target: %+v", state.Composite2D)
	}
	incrementalFrame(t, w, c)
	if state.Composite2D.Direct || state.Items2D[0].transform[12] != 1.5 || state.Composite2D.CacheBytes != budget {
		t.Fatalf("stopped scroll did not rebuild at the new position: %+v", state.Composite2D)
	}
	d.shapes, d.sprites = 0, 0
	incrementalFrame(t, w, c)
	if d.shapes != 0 || d.sprites != 1 || state.Composite2D.RasterPixels != 0 {
		t.Fatalf("idle frame resubmitted the list: %+v", state.Composite2D)
	}
}

func TestComposite2DGuardBandFitsBudget(t *testing.T) {
	w, c, d, entities := incrementalRenderFixture(t, 128, false)
	d.viewport = render.Rect{Width: 3840, Height: 2160}
	c.Resize(3840, 2160)
	incrementalFrame(t, w, c)
	for step := range 2 {
		for _, e := range entities {
			w.GetMut[UIGlobalTransform](e).Matrix[12]++
		}
		incrementalFrame(t, w, c)
		stats := RenderWorldFor(w).Composite2D
		if stats.CacheBytes > defaultCompositeBudget2D || stats.CacheBytes < 3840*2160*8 || stats.Direct || (step == 1 && stats.RasterPixels != 0) {
			t.Fatalf("4K step %d failed to fit both phases: %+v", step, stats)
		}
	}
}

func TestComposite2DPlainSpriteScrollUsesOnePhase(t *testing.T) {
	w, c, _, entities := incrementalRenderFixture(t, 128, false)
	texture := graphics.CreateTextureByColor(graphics.White)
	for _, e := range entities {
		*w.GetMut[Sprite2D](e) = Sprite2DFromTexture(texture)
	}
	incrementalFrame(t, w, c)
	for _, e := range entities {
		w.GetMut[UIGlobalTransform](e).Matrix[12]++
	}
	incrementalFrame(t, w, c)
	if stats := RenderWorldFor(w).Composite2D; stats.CacheBytes != (1280+2*compositeTileSize2D)*720*4 || stats.Direct {
		t.Fatalf("plain sprite scrolling stored extra phases: %+v", stats)
	}
}
