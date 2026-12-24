package scene

import (
	"image"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/text/piecetree"
)

func incrementalFrame(t testing.TB, world *ecs.World, canvas *graphics.Canvas2D) {
	t.Helper()
	context := &ecs.SystemContext{World: world}
	if err := extractRender2D(context); err != nil {
		t.Fatal(err)
	}
	if err := renderCameras(context); err != nil {
		t.Fatal(err)
	}
	if err := canvas.FinishFrame(); err != nil {
		t.Fatal(err)
	}
	world.Maintain()
}

func TestRetainedRender2DSparseSnapshotsAndOrder(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	unchanged := state.Items2D[50].snapshot[Sprite2D]()
	world.GetMut[Sprite2D](entities[0]).Shape.Fill = graphics.Black
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 1 || state.Preparation2D.Reused != 99 || state.Preparation2D.Sorted || state.Items2D[50].snapshot[Sprite2D]() != unchanged {
		t.Fatalf("sparse extraction rebuilt unrelated snapshots: %+v", state.Preparation2D)
	}
	if state.Items2D[0].snapshot[Sprite2D]().Shape.Fill != graphics.Black || state.Items2D[50].snapshot[Sprite2D]().Shape.Fill != graphics.White {
		t.Fatal("snapshot contents were overwritten")
	}
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 0 || state.Composite2D.DirtyTiles != 0 {
		t.Fatal("stable frame did work")
	}
	world.GetMut[UIStackIndex](entities[0]) // Even a no-op write is safe.
	world.SetIfChanged(entities[0], UIStackIndex(150))
	incrementalFrame(t, world, canvas)
	if state.Items2D[len(state.Items2D)-1].entity != entities[0] {
		t.Fatal("retained order missed stacking change")
	}
	for range 3 {
		incrementalFrame(t, world, canvas)
	}
	if allocations := testing.AllocsPerRun(20, func() {
		sprite := world.GetMut[Sprite2D](entities[0])
		sprite.Shape.Fill.R = 1 - sprite.Shape.Fill.R
		incrementalFrame(t, world, canvas)
	}); allocations != 0 {
		t.Fatalf("sparse frames allocated %v times", allocations)
	}
}

func TestRetainedRender2DVisibilityStructureAndScopes(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	incrementalFrame(t, world, canvas)
	world.GetMut[Visibility](entities[0]).Visible = false
	incrementalFrame(t, world, canvas)
	if len(RenderWorldFor(world).Items2D) != 99 {
		t.Fatal("hidden primitive retained")
	}
	world.GetMut[Visibility](entities[0]).Visible = true
	incrementalFrame(t, world, canvas)
	if len(RenderWorldFor(world).Items2D) != 100 {
		t.Fatal("visible primitive not restored")
	}
	var scope ecs.QueryScope
	scope.Reset(entities[:1])
	world.SetQueryScope(&scope)
	incrementalFrame(t, world, canvas)
	if len(RenderWorldFor(world).Items2D) != 1 {
		t.Fatal("scope ignored")
	}
	scope.Reset(entities[:2])
	incrementalFrame(t, world, canvas)
	if len(RenderWorldFor(world).Items2D) != 2 {
		t.Fatal("scope revision ignored")
	}
	world.SetQueryScope(nil)
	incrementalFrame(t, world, canvas)
	if len(RenderWorldFor(world).Items2D) != 100 {
		t.Fatal("scope switch lost previous cache")
	}
	world.Despawn(entities[0])
	incrementalFrame(t, world, canvas)
	if len(RenderWorldFor(world).Items2D) != 99 {
		t.Fatal("deleted primitive retained")
	}
}

func TestComposite2DDamageMoveRemovalAndOcclusion(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 1000, false)
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	world.GetMut[Sprite2D](entities[0]).Shape.Fill = graphics.Black
	incrementalFrame(t, world, canvas)
	if state.Composite2D.DirtyTiles != 1 || state.Composite2D.RasterPixels != 128*128 {
		t.Fatalf("local damage=%+v", state.Composite2D)
	}
	world.GetMut[UIGlobalTransform](entities[0]).Matrix[12] = 600
	incrementalFrame(t, world, canvas)
	if state.Composite2D.DirtyTiles != 2 {
		t.Fatalf("move must damage both old and new tiles: %+v", state.Composite2D)
	}
	world.Despawn(entities[0])
	incrementalFrame(t, world, canvas)
	if state.Composite2D.DirtyTiles+state.Composite2D.ReusedTiles != 1 {
		t.Fatalf("removal must restore background: %+v", state.Composite2D)
	}
	coveredWorld, coveredCanvas, driver, covered := incrementalRenderFixture(t, 1000, true)
	incrementalFrame(t, coveredWorld, coveredCanvas)
	driver.shapes, driver.sprites = 0, 0
	coveredWorld.GetMut[Sprite2D](covered[0]).Shape.Fill = graphics.Black
	incrementalFrame(t, coveredWorld, coveredCanvas)
	if stats := RenderWorldFor(coveredWorld).Composite2D; stats.DirtyTiles != 0 || stats.Occluded != 1000 || driver.shapes != 0 || driver.sprites != 1 {
		t.Fatalf("covered mutation repainted: %+v, shapes=%d sprites=%d", stats, driver.shapes, driver.sprites)
	}
}

func TestComposite2DScrollReusesPropertiesAndPixels(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 1000, false)
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	snapshot := state.Items2D[0].snapshot[Sprite2D]()
	for _, entity := range entities {
		world.GetMut[UIGlobalTransform](entity).Matrix[12] += 128
	}
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 0 || state.Preparation2D.PropertiesUpdated != 1000 || state.Items2D[0].snapshot[Sprite2D]() != snapshot {
		t.Fatalf("translation rebuilt content: %+v", state.Preparation2D)
	}
	if state.Composite2D.ReusedTiles == 0 || state.Composite2D.DirtyTiles >= state.Composite2D.Tiles/2 || state.Composite2D.Direct {
		t.Fatalf("scroll did not reuse tiles: %+v", state.Composite2D)
	}
	for range 6 {
		for _, entity := range entities {
			world.GetMut[UIGlobalTransform](entity).Matrix[12] -= 128
		}
		incrementalFrame(t, world, canvas)
		for _, entity := range entities {
			world.GetMut[UIGlobalTransform](entity).Matrix[12] += 128
		}
		incrementalFrame(t, world, canvas)
	}
	tree := world.ScopeValue[renderTree2D, renderTree2D]()
	storage := &tree.dirty[:1][0]
	if allocations := testing.AllocsPerRun(reuse.RetentionFrames*2, func() {
		for _, entity := range entities {
			x := &world.GetMut[UIGlobalTransform](entity).Matrix[12]
			*x += 128
			if *x >= 1280 {
				*x -= 1280
			}
		}
		incrementalFrame(t, world, canvas)
	}); allocations != 0 {
		t.Fatalf("warmed scroll allocated %v times", allocations)
	}
	if &tree.dirty[:1][0] != storage {
		t.Fatal("dense motion discarded an active dirty buffer")
	}
}

func TestComposite2DDenseMotionSkipsPreparationAndRecovers(t *testing.T) {
	world, canvas, driver, entities := incrementalRenderFixture(t, 1000, false)
	canvas.Resize(1280, 128)
	driver.viewport.Height = 128
	state := RenderWorldFor(world)
	incrementalFrame(t, world, canvas)
	move := func(dx float32) {
		for _, entity := range entities {
			world.GetMut[UIGlobalTransform](entity).Matrix[12] += dx
		}
		// Independent movement prevents a shared scroll layer.
		if dx == 1 {
			world.GetMut[UIGlobalTransform](entities[0]).Matrix[12]++
		}
		driver.shapes = 0
		incrementalFrame(t, world, canvas)
	}
	for range 2 {
		move(1)
		if !state.Composite2D.Direct || state.Composite2D.PreparedItems != len(entities) {
			t.Fatalf("expected a failed attempt at reuse: %+v", state.Composite2D)
		}
	}
	move(1)
	if stats := state.Composite2D; !stats.Direct || stats.PreparedItems != 0 || stats.PreparedTiles != 0 || driver.shapes != len(entities) {
		t.Fatalf("bypass prepared tiles or lost geometry: %+v, shapes=%d", stats, driver.shapes)
	}
	begins := driver.targetBegins
	for range 12 {
		move(1)
	}
	if driver.targetBegins != begins {
		t.Fatal("probing sustained motion repainted the entire offscreen target")
	}
	incrementalFrame(t, world, canvas)
	if stats := state.Composite2D; stats.Direct || stats.DirtyTiles != stats.Tiles || stats.PreparedItems != len(entities) {
		t.Fatalf("quiet frame reused stale tiles: %+v", stats)
	}
	incrementalFrame(t, world, canvas)
	if state.Composite2D.DirtyTiles != 0 {
		t.Fatal("quiet frame did not restore pixel reuse")
	}
	// A change to tile-aligned motion must eventually be detected even
	// without an intervening quiet frame.
	move(1)
	move(1)
	for range 16 {
		move(128)
		move(-128)
		if state.Composite2D.ReusedTiles != 0 {
			return
		}
	}
	t.Fatal("dense motion permanently disabled tile reuse")
}

func TestRetainedRender2DClipTextureAndDenseRecovery(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	transform := world.GetMut[UIGlobalTransform](entities[0])
	transform.clip = clipRect2D{valid: true, minX: 0, minY: 0, maxX: 5, maxY: 5}
	incrementalFrame(t, world, canvas)
	if state.Items2D[0].paint.boundsRect(&state.Items2D[0], mgl32.Vec2{1, 1}).Max.X != 5 || state.Composite2D.DirtyTiles != 1 {
		t.Fatal("clip-only damage missed", state.Composite2D)
	}
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 2, 2)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault})
	t.Cleanup(func() { _ = texture.Dispose() })
	sprite := world.GetMut[Sprite2D](entities[0])
	sprite.Shape = Shape2D{}
	sprite.Texture = texture
	sprite.Tint = graphics.White
	incrementalFrame(t, world, canvas)
	texture.UpdateRegions([]graphics.TextureRegionUpdate{{Width: 1, Height: 1, Pixels: []byte{255, 0, 0, 255}}})
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 0 || state.Preparation2D.PaintUpdated != 1 || state.Composite2D.DirtyTiles != 1 {
		t.Fatal("texture mutation missed", state.Preparation2D, state.Composite2D)
	}
	if err := texture.Dispose(); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	if state.Composite2D.DirtyTiles+state.Composite2D.ReusedTiles != 1 {
		t.Fatal("disposed texture retained", state.Composite2D)
	}
	for _, entity := range entities {
		world.GetMut[Sprite2D](entity).Alpha = .5
	}
	incrementalFrame(t, world, canvas)
	if !world.ScopeValue[renderTree2D, renderTree2D]().direct {
		t.Fatal("dense frame retained")
	}
	incrementalFrame(t, world, canvas)
	if world.ScopeValue[renderTree2D, renderTree2D]().direct {
		t.Fatal("quiet frame failed to recover")
	}
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 0 {
		t.Fatal("quiet frame kept extracting")
	}
}

func TestComposite2DConservativeOpaqueBounds(t *testing.T) {
	sprite := Sprite2D{Shape: RoundedRectShape2D(graphics.White, 0), Alpha: 1}
	item := appendSprite2D(nil, 1, &renderEntity2DInfo{}, &sprite, nil, AnchorTopLeft, mgl32.Ident4(), clipRect2D{}, 256, 256, true, 0)[0]
	if got := preparePaintItem2D(&item, nil).opaqueRect(&item, mgl32.Vec2{1, 1}); got != image.Rect(0, 0, 256, 256) {
		t.Fatal("opaque rectangle not recognized", got)
	}
	for _, mutate := range []func(){
		func() { sprite.Shape.Radius = 1 },
		func() { sprite.Alpha = .5 },
		func() { sprite.Shape.Fill.A = .5 },
		func() { sprite.Shape.BorderWidth = 2 },
		func() { item.transform = mgl32.HomogRotate3DZ(.1) },
		func() { item.clip.hasRounded = true },
	} {
		sprite.Shape, sprite.Alpha = RoundedRectShape2D(graphics.White, 0), 1
		item.transform, item.clip = mgl32.Ident4(), clipRect2D{}
		mutate()
		if !preparePaintItem2D(&item, nil).opaqueRect(&item, mgl32.Vec2{1, 1}).Empty() {
			t.Fatal("unsafe occlusion accepted")
		}
	}
	sprite.Shape, sprite.Alpha = RoundedRectShape2D(graphics.White, 0), 1
	item.transform = mgl32.Ident4()
	item.clip = clipRect2D{valid: true, minX: .25, minY: .25, maxX: 127.75, maxY: 127.75}
	paint := preparePaintItem2D(&item, nil)
	if paint.opaqueRect(&item, mgl32.Vec2{1, 1}) != image.Rect(1, 1, 127, 127) {
		t.Fatal("fractional clip expanded opaque coverage", paint.opaqueRect(&item, mgl32.Vec2{1, 1}))
	}
	item.clip.maxX = .75
	if !paint.opaqueRect(&item, mgl32.Vec2{1, 1}).Empty() {
		t.Fatal("subpixel clip claimed complete pixel coverage")
	}
	item.clip.maxX = 127.75
	item.clip.hasRounded = true
	if !paint.opaqueRect(&item, mgl32.Vec2{1, 1}).Empty() {
		t.Fatal("new rounded clip retained opaque coverage")
	}

}

func TestComposite2DReleasesViewportForSingleSmallItem(t *testing.T) {
	world, canvas, driver, entities := incrementalRenderFixture(t, 2, false)
	state := RenderWorldFor(world)
	incrementalFrame(t, world, canvas)
	view := state.compositors2D[compositeViewKey2D{Camera: 1}]
	if view == nil || view.target == nil {
		t.Fatal("expected a cached viewport for the initial scene")
	}
	world.Despawn(entities[1])
	driver.shapes = 0
	incrementalFrame(t, world, canvas)
	if !state.Composite2D.Direct || len(state.compositors2D) != 0 || view.target != nil || driver.shapes != 1 {
		t.Fatalf("expected one direct shape and a released viewport, got %+v, shapes=%d", state.Composite2D, driver.shapes)
	}
	world.GetMut[Sprite2D](entities[0]).Width = 2 * compositeTileSize2D
	incrementalFrame(t, world, canvas)
	if state.Composite2D.Direct || state.Composite2D.CacheBytes == 0 {
		t.Fatal("larger content did not regain the viewport cache")
	}
}

func TestComposite2DScaledViewportUsesPhysicalPixels(t *testing.T) {
	world, canvas, driver, _ := incrementalRenderFixture(t, 2, false)
	state := RenderWorldFor(world)
	native := driver.viewport
	incrementalFrame(t, world, canvas)
	view := state.compositors2D[compositeViewKey2D{Camera: 1}]
	if view == nil || view.target == nil {
		t.Fatal("expected a cached viewport at 1:1")
	}
	for _, viewport := range []render.Rect{
		{Width: 2688, Height: 1512}, // 2.1 physical pixels per logical unit
		{Width: native.Width, Height: native.Height - 1},
		{Width: native.Width + 1, Height: native.Height},
	} {
		driver.SetViewport(viewport)
		driver.shapes, driver.sprites = 0, 0
		incrementalFrame(t, world, canvas)
		width, height := view.target.Size()
		bytes := int64(viewport.Width) * int64(viewport.Height) * 4
		if state.Composite2D.Direct || int32(width) != viewport.Width || int32(height) != viewport.Height || state.Composite2D.CacheBytes != bytes || !view.fixed {
			t.Fatalf("viewport %+v did not cache at its physical size: %+v", viewport, state.Composite2D)
		}
		driver.shapes, driver.sprites = 0, 0
		incrementalFrame(t, world, canvas)
		if driver.shapes != 0 || driver.sprites != 1 || state.Composite2D.RasterPixels != 0 {
			t.Fatal("scaled frame did not reuse pixels")
		}
		world.InsertResource(CompositeSettings2D{MaxCacheBytes: bytes - 1})
		incrementalFrame(t, world, canvas)
		if !state.Composite2D.Direct || view.target != nil || driver.shapes != 2 {
			t.Fatal("scaled cache exceeded the budget")
		}
		world.RemoveResource[CompositeSettings2D]()
	}
	driver.SetViewport(native)
	incrementalFrame(t, world, canvas)
	if state.Composite2D.Direct || state.Composite2D.CacheBytes == 0 {
		t.Fatal("returning to 1:1 did not restore the viewport cache")
	}
	canvas.SetRasterScale(1.1)
	incrementalFrame(t, world, canvas)
	if !view.fixed {
		t.Fatal("fractional glyph phase must prevent slot translation")
	}
}

func TestComposite2DBudgetDenseChangesAndResize(t *testing.T) {
	world, canvas, driver, entities := incrementalRenderFixture(t, 100, false)
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	world.InsertResource(CompositeSettings2D{MaxCacheBytes: -1})
	incrementalFrame(t, world, canvas)
	if state.Composite2D.CacheBytes != 0 {
		t.Fatal("disabled budget retained cache")
	}
	for _, view := range state.compositors2D {
		if view.target != nil || view.tree != nil || view.tiles != nil || view.coverage != nil || view.reuse != nil || view.damageTiles != nil || view.usedSlots != nil {
			t.Fatal("disabled compositor retained CPU workspace")
		}
	}
	world.RemoveResource[CompositeSettings2D]()
	for _, entity := range entities {
		world.GetMut[Sprite2D](entity).Shape.Fill = graphics.Black
	}
	incrementalFrame(t, world, canvas)
	if !world.ScopeValue[renderTree2D, renderTree2D]().direct {
		t.Fatal("dense changes did not use sequential path")
	}
	incrementalFrame(t, world, canvas)
	canvas.Resize(640, 360)
	driver.viewport = render.Rect{Width: 640, Height: 360}
	incrementalFrame(t, world, canvas)
	if state.Composite2D.CacheBytes != 640*360*4 {
		t.Fatalf("resize did not rebuild target: %+v", state.Composite2D)
	}
}

func TestComposite2DIneligibleOutputsAndReleasedText(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	state.Cameras[0].Camera.ClearColor.A = .5
	incrementalFrame(t, world, canvas)
	if state.Composite2D.Direct || state.Composite2D.CacheBytes == 0 || state.compositors2D[compositeViewKey2D{Camera: 1}].layer.end != 100 {
		t.Fatal("transparent output was not isolated")
	}
	state.Cameras[0].Camera.ClearColor.A = 1
	world.Insert(entities[0], Shader[graphics.Material2DShader]{Program: new(graphics.Material2DShader)})
	incrementalFrame(t, world, canvas)
	if view := state.compositors2D[compositeViewKey2D{Camera: 1}]; view.layer.start != 1 || view.layer.end != 100 {
		t.Fatal("custom shader entered the cached layer")
	}
	world.Remove[Shader[graphics.Material2DShader]](entities[0])
	RegisterTextRenderer2D(world)
	font := outputTestFont(t)
	pool := NewRenderOutputPool(1)
	handle, err := pool.TextBox(Text2D{Value: piecetree.FromString("Retained output"), Font: font, FontSize: 18, DPI: 72, Color: graphics.White, Alpha: 1}, Size2D{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := world.Insert(entities[0], RenderOutput2D{Handle: handle}); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	count := len(state.Items2D)
	if err := handle.Release(); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	if !renderOutputsEnabled2D {
		if count != len(entities) || state.Preparation2D.Extracted != 0 || state.Preparation2D.Reused != len(entities) {
			t.Fatalf("omitted output invalidated sprites: %d items, %+v", count, state.Preparation2D)
		}
		return
	}
	if len(state.Items2D) >= count || state.Preparation2D.Extracted == 0 {
		t.Fatal("released immutable text retained")
	}
}

func TestComposite2DOnlyFirstCameraOwnsOpaqueBackground(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	state := RenderWorldFor(world)
	second := state.Cameras[0]
	second.Entity = 2
	state.Cameras = append(state.Cameras, second)
	if err := world.Insert(entities[0], UITargetCamera{Entity: 2}); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	view := state.compositors2D[compositeViewKey2D{Camera: 2}]
	if view.target != nil {
		t.Fatal("single small overlay allocated a cache")
	}
	if err := world.Insert(entities[1], UITargetCamera{Entity: 2}); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	if view.layer.end != 2 || view.target == nil || state.Composite2D.CacheBytes != 2*1280*720*4 {
		t.Fatalf("later camera did not use a transparent layer: %+v", state.Composite2D)
	}
	state.Cameras = state.Cameras[:1]
	incrementalFrame(t, world, canvas)
	if view.target != nil || len(state.compositors2D) != 1 {
		t.Fatal("retired overlay retained its target")
	}
}
