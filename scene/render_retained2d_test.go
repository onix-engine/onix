package scene

import (
	"image"
	"testing"
	"unsafe"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/mgl32"
)

func TestRetainedRender2DUnusedDynamicInputs(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	RenderWorldFor(world).RegisterMaterial2D[customMaterial2DTest]()
	RegisterParticleRenderer2D(world)
	RegisterTilemapRenderer2D(world)
	RegisterSpineRenderer2D(world)
	RegisterSpriteLayersRenderer2D(world)
	RegisterSpriteTrailRenderer2D(world)
	bundle := ecs.NewBundle(7)
	bundle.Put(ParticleEmitter2D{})
	bundle.Put(Tilemap2D{})
	bundle.Put(Spine2D{})
	bundle.Put(SpriteLayers2D{})
	bundle.Put(SpriteTrail2D{})
	bundle.Put(UIGlobalTransform{Matrix: mgl32.Ident4()})
	bundle.Put(Visibility{Visible: true})
	empty := world.Spawn(bundle)
	if err := world.Insert(entities[0], ParticleEmitter2D{}); err != nil {
		t.Fatal(err)
	}
	for _, remove := range []bool{false, true} {
		if remove {
			world.Despawn(empty)
		}
		incrementalFrame(t, world, canvas)
		incrementalFrame(t, world, canvas)
		state := RenderWorldFor(world)
		if state.Preparation2D.Extracted != 0 || state.Preparation2D.Reused != 100 || state.Composite2D.Direct {
			t.Fatalf("unused dynamic inputs disabled caching: %+v / %+v", state.Preparation2D, state.Composite2D)
		}
	}
	material := customMaterial2DTest{value: .25}
	if err := world.Insert(entities[0], MeshMaterial2D[customMaterial2DTest]{Material: &material}); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	unchanged := RenderWorldFor(world).Items2D[50].snapshot[Sprite2D]()
	material.value = .75 // Edits through the material pointer still update.
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	if state.Preparation2D.Extracted != 1 || state.Items2D[0].materialData().Custom[0][0] != .75 || state.Items2D[50].snapshot[Sprite2D]() != unchanged {
		t.Fatalf("material edit rebuilt unrelated content: %+v", state.Preparation2D)
	}
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 0 {
		t.Fatal("unchanged material kept extracting")
	}
	world.Remove[MeshMaterial2D[customMaterial2DTest]](entities[0])
	incrementalFrame(t, world, canvas)
	if state.Items2D[0].materialData() != (graphics.Material2DData{}) {
		t.Fatal("removed material retained")
	}
}

func TestRetainedRender2DFractionalQuadMotion(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 1000, false)
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 7, 5)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault})
	t.Cleanup(func() { _ = texture.Dispose() })
	*world.GetMut[Sprite2D](entities[1]) = Sprite2DFromTexture(texture)
	*world.GetMut[Anchor](entities[1]) = AnchorCenter
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	for _, x := range []float32{127.5, 128.125, 600.3, .1, -.25} {
		for _, entity := range entities[:2] {
			world.GetMut[UIGlobalTransform](entity).Matrix[12] = x
		}
		incrementalFrame(t, world, canvas)
		if stats := state.Preparation2D; stats.Extracted != 0 || stats.PropertiesUpdated != 2 || stats.Sorted {
			t.Fatalf("fractional translation rebuilt geometry: %+v", stats)
		}
		if stats := state.Composite2D; stats.PreparedTiles == 0 || stats.PreparedTiles == stats.Tiles {
			t.Fatalf("expected local tile damage: %+v", stats)
		}
		for i := range 2 {
			item := &state.Items2D[i]
			if item.transform[12] != x || *item.paint != preparePaintItem2D(item, canvas.Device()) {
				t.Fatalf("item %d drifted at x=%v", i, x)
			}
		}
	}
}

func TestRetainedRender2DLocalGeometryFallback(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	// Successful updates on both sides of the rotated node must survive.
	world.GetMut[UIGlobalTransform](entities[0]).Matrix[12] = 300.5
	rotation := mgl32.Translate3D(500, 10, 0).Mul4(mgl32.HomogRotate3DZ(.3))
	world.GetMut[UIGlobalTransform](entities[1]).Matrix = rotation
	world.GetMut[UIGlobalTransform](entities[2]).Matrix[12] = 700
	incrementalFrame(t, world, canvas)
	if stats := state.Preparation2D; stats.Extracted != 1 || stats.PropertiesUpdated != 2 || stats.Reused != 99 || stats.Sorted {
		t.Fatalf("one rotation rebuilt unrelated items: %+v", stats)
	}
	if state.Items2D[0].transform[12] != 300.5 || state.Items2D[1].transform != rotation || state.Items2D[2].transform[12] != 700 {
		t.Fatal("lost a transform during sparse extraction")
	}
	if stats := state.Composite2D; stats.PreparedTiles != 4 || stats.DirtyTiles != 4 {
		t.Fatalf("incorrect old and new damage: %+v", stats)
	}
	world.GetMut[UIGlobalTransform](entities[1]).Matrix[14] = 1
	incrementalFrame(t, world, canvas)
	if !state.Preparation2D.Sorted {
		t.Fatal("depth changed without refreshing sort keys")
	}
}

func TestRetainedRender2DFractionalTextReextractsOnlyGlyphs(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	RegisterTextRenderer2D(world)
	text := NewText2D("A")
	text.Font = outputTestFont(t)
	labels := world.NewSpawner4[Text2D, UIGlobalTransform, Visibility, Anchor]()
	label := labels.Spawn(
		text, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, AnchorTopLeft)
	incrementalFrame(t, world, canvas)
	world.GetMut[UIGlobalTransform](label).Matrix[12] = .25
	world.GetMut[UIGlobalTransform](entities[0]).Matrix[12] = .5
	incrementalFrame(t, world, canvas)
	if stats := RenderWorldFor(world).Preparation2D; stats.Extracted != 1 || stats.PropertiesUpdated != 1 || stats.Sorted {
		t.Fatalf("fractional text invalidated other nodes: %+v", stats)
	}
}

func TestRetainedRender2DMixedInputChanges(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	state := RenderWorldFor(world)
	incrementalFrame(t, world, canvas)
	world.InsertResource(42)
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Reused != len(entities) || state.Preparation2D.Sorted {
		t.Fatal("unrelated resource write invalidated the render tree")
	}
	world.GetMut[Sprite2D](entities[0]).Shape.Fill = graphics.Black
	world.GetMut[UIGlobalTransform](entities[1]).Matrix[12] = 123
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 2 || state.Items2D[0].snapshot[Sprite2D]().Shape.Fill != graphics.Black || state.Items2D[1].transform[12] != 123 {
		t.Fatalf("mixed content and geometry changes were lost: %+v", state.Preparation2D)
	}
	world.Remove[Visibility](entities[0])
	if err := world.Insert(entities[1], RenderOrder2D(1)); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	if len(state.Items2D) != len(entities)-1 || state.Items2D[0].entity != entities[1] {
		t.Fatal("simultaneous component addition and removal retained a stale item")
	}
}

func TestRetainedRender2DLateTilemapRegistration(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 10, false)
	state := RenderWorldFor(world)
	incrementalFrame(t, world, canvas)
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 2, 2)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault})
	t.Cleanup(func() { _ = texture.Dispose() })
	tilemap := Tilemap2D{Texture: texture, Tiles: []int{0}, Width: 1, Height: 1, TileWidth: 2, TileHeight: 2, Columns: 1, Alpha: 1}
	if err := world.Insert(entities[0], tilemap); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 0 || len(state.Items2D) != len(entities) {
		t.Fatalf("unregistered tilemap invalidated sprites: %+v", state.Preparation2D)
	}
	RegisterTilemapRenderer2D(world)
	incrementalFrame(t, world, canvas)
	if len(state.Items2D) != len(entities)+1 {
		t.Fatalf("expected existing tilemap to appear after registration, got %d items", len(state.Items2D))
	}
	revision := state.registry2D
	RegisterTilemapRenderer2D(world)
	if state.registry2D != revision {
		t.Fatal("registering the tilemap renderer twice invalidated the render cache")
	}
}

func TestRetainedRender2DMixedTilemapSnapshots(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	RegisterTilemapRenderer2D(world)
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 4, 2)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault})
	t.Cleanup(func() { _ = texture.Dispose() })
	tilemap := Tilemap2D{Texture: texture, Tiles: []int{0, 1}, Width: 2, Height: 1, TileWidth: 2, TileHeight: 2, Columns: 2, Alpha: 1}
	if err := world.Insert(entities[0], tilemap); err != nil {
		t.Fatal(err)
	}
	incrementalFrame(t, world, canvas)
	state := RenderWorldFor(world)
	unchanged := state.Items2D[50].snapshot[Sprite2D]()
	tilemap.Tiles[0] = 1 // Revision zero allows direct tile edits.
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 2 || state.Items2D[50].snapshot[Sprite2D]() != unchanged {
		t.Fatalf("dynamic entity invalidated scene: %+v", state.Preparation2D)
	}
	var snapshot *Tilemap2D
	for i := range state.Items2D {
		if state.Items2D[i].snapshot[Tilemap2D]() != nil {
			snapshot = state.Items2D[i].snapshot[Tilemap2D]()
		}
	}
	if snapshot == nil || snapshot.Tiles[0] != 1 {
		t.Fatal("tile edit missed")
	}
	tilemap.Tiles[0] = 0
	if snapshot.Tiles[0] != 1 {
		t.Fatal("retained snapshot aliases source tiles")
	}
	incrementalFrame(t, world, canvas)
	if snapshot.Tiles[0] != 0 {
		t.Fatal("reused tile snapshot did not update")
	}
	if allocations := testing.AllocsPerRun(20, func() { incrementalFrame(t, world, canvas) }); allocations != 0 {
		t.Fatalf("mixed dynamic frames allocated %v times", allocations)
	}
}

func TestRetainedRender2DNonRenderingDynamicCandidates(t *testing.T) {
	world, canvas, _, _ := incrementalRenderFixture(t, 100, false)
	RegisterSpriteLayersRenderer2D(world)
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 2, 2)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault})
	t.Cleanup(func() { _ = texture.Dispose() })
	spawner := world.NewSpawner3[SpriteLayers2D, UIGlobalTransform, Visibility]()
	RegisterTilemapRenderer2D(world)
	tiles := world.NewSpawner3[Tilemap2D, UIGlobalTransform, Visibility]()
	tiles.Spawn(Tilemap2D{Texture: texture, Tiles: []int{0}, Width: 1, Height: 1, TileWidth: 2, TileHeight: 2, Columns: 1, Alpha: 1}, UIGlobalTransform{Matrix: mgl32.Ident4(), clip: clipRect2D{valid: true}}, Visibility{Visible: true})
	layer := SpriteLayer2D{Sprite: Sprite2D{Texture: texture, Width: 2, Height: 2, Alpha: 1, Tint: graphics.White}}
	var entity ecs.Entity
	for range 100 {
		entity = spawner.Spawn(SpriteLayers2D{Layers: []SpriteLayer2D{layer}}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true})
	}
	incrementalFrame(t, world, canvas)
	cache := world.ScopeValue[renderTree2D, renderTree2D]()
	generation := cache.generation
	for range 3 {
		incrementalFrame(t, world, canvas)
		if cache.stats.Extracted != 0 || cache.stats.Reused != 100 || cache.generation != generation {
			t.Fatalf("hidden layers invalidated static content: %+v", cache.stats)
		}
	}
	if allocations := testing.AllocsPerRun(20, func() { incrementalFrame(t, world, canvas) }); allocations != 0 {
		t.Fatalf("non-rendering candidates allocated %v times", allocations)
	}
	// The empty snapshot must still notice when a layer becomes drawable.
	world.GetRef[SpriteLayers2D](entity).Layers[0].Visible = true
	incrementalFrame(t, world, canvas)
	if len(RenderWorldFor(world).Items2D) != 101 {
		t.Fatal("newly visible layer missed")
	}
	world.GetRef[SpriteLayers2D](entity).Layers[0].Visible = false
	incrementalFrame(t, world, canvas)
	incrementalFrame(t, world, canvas)
	if cache.stats.Extracted != 0 || cache.stats.Reused != 100 {
		t.Fatal("hidden layer retained output or kept invalidating content")
	}
}

func TestRetainedRender2DDenseDynamicReturnsToStatic(t *testing.T) {
	t.Run("small", func(t *testing.T) { checkDenseDynamicReturnsToStatic(t, 3) })
	t.Run("large", func(t *testing.T) { checkDenseDynamicReturnsToStatic(t, 100) })
}

func checkDenseDynamicReturnsToStatic(t *testing.T, count int) {
	world, canvas, _, entities := incrementalRenderFixture(t, count, false)
	RegisterSpriteLayersRenderer2D(world)
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 2, 2)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault})
	t.Cleanup(func() { _ = texture.Dispose() })
	for _, entity := range entities {
		layer := SpriteLayer2D{Visible: true, Sprite: Sprite2D{Texture: texture, Width: 2, Height: 2, Alpha: 1, Tint: graphics.White}}
		if err := world.Insert(entity, SpriteLayers2D{Layers: []SpriteLayer2D{layer}}); err != nil {
			t.Fatal(err)
		}
	}
	incrementalFrame(t, world, canvas)
	cache := world.ScopeValue[renderTree2D, renderTree2D]()
	for frame := range reuse.RetentionFrames * 2 {
		incrementalFrame(t, world, canvas)
		if !cache.direct || len(RenderWorldFor(world).Items2D) != 2*count {
			t.Fatalf("dense dynamic content left sequential extraction at frame %d", frame)
		}
		if frame >= reuse.RetentionFrames && (len(cache.nodes) != 0 || len(cache.items) != 0 || len(cache.paints) != 0 || len(cache.nodeBlocks) != 0) {
			t.Fatal("direct frames rebuilt retired storage")
		}
	}
	if allocations := testing.AllocsPerRun(60, func() { incrementalFrame(t, world, canvas) }); allocations != 0 {
		t.Fatalf("sustained dynamic frames allocated %v times", allocations)
	}
	for _, entity := range entities {
		world.GetRef[SpriteLayers2D](entity).Layers[0].Visible = false
	}
	for range 3 {
		incrementalFrame(t, world, canvas)
	}
	if cache.direct || cache.stats.Extracted != 0 || cache.stats.Reused != count {
		t.Fatalf("finished dynamic content did not restore static caching: %+v", cache.stats)
	}
	if allocations := testing.AllocsPerRun(60, func() { incrementalFrame(t, world, canvas) }); allocations != 0 {
		t.Fatalf("restored static frames allocated %v times", allocations)
	}
}

func TestRetainedRender2DReclaimsPeakStorage(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 10000, false)
	incrementalFrame(t, world, canvas)
	cache := world.ScopeValue[renderTree2D, renderTree2D]()
	scratch := world.FrameScratch[renderItems2DScratch, renderItem2D]()
	if cap(scratch.Values) != 0 {
		t.Fatal("full retained collection allocated a second render item array")
	}
	// Warm buffers also used by direct drawing and camera filtering before
	// returning to a small retained scene.
	collectRenderSnapshots2D(canvas, world, false, 0)
	state := RenderWorldFor(world)
	visibleRenderItems2D(world, state.Items2D, state.Cameras[0])
	visible := world.FrameScratch[visibleRenderItems2DScratch, uint32]()
	bufferBytes := func() uintptr {
		return uintptr(cap(cache.items)+cap(scratch.Values))*unsafe.Sizeof(renderItem2D{}) +
			uintptr(cap(cache.paints))*unsafe.Sizeof(paintItem2D{}) +
			uintptr(len(cache.nodeBlocks)*64)*unsafe.Sizeof(retainedEntity2D{}) +
			uintptr(cap(visible.Values))*unsafe.Sizeof(uint32(0))
	}
	peak := bufferBytes()
	owner := cache.nodes[entities[0]]
	for _, entity := range entities[100:] {
		world.Despawn(entity)
	}
	for range reuse.RetentionFrames*2 + 4 {
		incrementalFrame(t, world, canvas)
	}
	if len(cache.items) != 100 || cap(cache.items) > 200 || cap(cache.paints) > 200 || len(cache.nodeBlocks) > 5 || cap(scratch.Values) != 0 || cap(visible.Values) != 0 {
		t.Fatalf("peak storage retained: items=%d/%d paints=%d blocks=%d scratch=%d camera=%d", len(cache.items), cap(cache.items), cap(cache.paints), len(cache.nodeBlocks), cap(scratch.Values), cap(visible.Values))
	}
	if snapshots := world.FrameValue[renderSnapshots2DScratch, renderSnapshots2D](); snapshots.capacity() != 0 {
		t.Fatalf("idle snapshot storage retained %d slots", snapshots.capacity())
	}
	if cache.nodes[entities[0]] != owner || !owner.allocated {
		t.Fatal("reclamation moved a live snapshot owner")
	}
	for i := range cache.items {
		item := &cache.items[i]
		if item.paint != &cache.paints[i] || *item.paint != preparePaintItem2D(item, cache.device) {
			t.Fatalf("item %d retained stale paint data after reclamation", i)
		}
	}
	for _, view := range state.compositors2D {
		if cap(view.coverage) > 200 {
			t.Fatal("compositor retained peak coverage")
		}
		capacity := 0
		for _, tile := range view.tiles {
			capacity += cap(tile.candidates)
		}
		if capacity > len(view.tiles)*32 {
			t.Fatalf("compositor retained %d candidate slots", capacity)
		}
	}
	world.GetMut[Sprite2D](entities[0]).Shape.Fill = graphics.Black
	incrementalFrame(t, world, canvas)
	if state.Preparation2D.Extracted != 1 || state.Composite2D.DirtyTiles == 0 || state.Items2D[0].snapshot[Sprite2D]().Shape.Fill != graphics.Black {
		t.Fatal("reclaimed scene failed to repaint a sparse edit")
	}
	if allocations := testing.AllocsPerRun(60, func() { incrementalFrame(t, world, canvas) }); allocations != 0 {
		t.Fatalf("reclaimed stable scene allocated %v times", allocations)
	}
	t.Logf("primary CPU buffers after 10000 -> 100 entities: %d -> %d bytes (excludes maps, nested snapshots and GPU storage)", peak, bufferBytes())
}

func TestRetainedRender2DDenseWritesReleaseAndRestore(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	incrementalFrame(t, world, canvas)
	cache := world.ScopeValue[renderTree2D, renderTree2D]()
	frame := func() {
		for _, entity := range entities {
			sprite := world.GetMut[Sprite2D](entity)
			sprite.Shape.Fill.R = 1 - sprite.Shape.Fill.R
		}
		incrementalFrame(t, world, canvas)
	}
	for range reuse.RetentionFrames * 2 {
		frame()
	}
	if !cache.direct || cache.nodes != nil || cache.items != nil || cache.paints != nil || cache.nodeBlocks != nil {
		t.Fatal("dense writes retained their obsolete scene")
	}
	if allocations := testing.AllocsPerRun(60, frame); allocations != 0 {
		t.Fatalf("sustained dense writes allocated %v times", allocations)
	}
	for range reuse.RetentionFrames * 2 {
		incrementalFrame(t, world, canvas)
	}
	if cache.direct || cache.stats.Extracted != 0 || cache.stats.Reused != 100 {
		t.Fatal("finished dense writes failed to restore retention")
	}
	if snapshots := world.FrameValue[renderSnapshots2DScratch, renderSnapshots2D](); snapshots.capacity() != 0 {
		t.Fatal("restored retained scene pinned direct collector snapshots")
	}
}

func TestRetainedRender2DNodeGrowthAndReuse(t *testing.T) {
	world, canvas, _, entities := incrementalRenderFixture(t, 100, false)
	incrementalFrame(t, world, canvas)
	cache := world.ScopeValue[renderTree2D, renderTree2D]()
	owner := cache.nodes[entities[0]]
	spawner := world.NewSpawner3[Sprite2D, UIGlobalTransform, Visibility]()
	for range 200 {
		spawner.Spawn(Sprite2D{Shape: RoundedRectShape2D(graphics.White, 0), Width: 1, Height: 1, Alpha: 1}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true})
	}
	incrementalFrame(t, world, canvas)
	if cache.nodes[entities[0]] != owner {
		t.Fatal("node growth moved a snapshot owner")
	}
	for i := range cache.items {
		if cache.items[i].paint != &cache.paints[i] {
			t.Fatal("paint growth left a stale pointer")
		}
	}
	world.Despawn(entities[0])
	incrementalFrame(t, world, canvas)
	if cache.nodes[entities[0]] != nil || owner.sprites != nil || owner.snapshots != nil || owner.sourceText != nil {
		t.Fatal("removed node retained content")
	}
	blocks := len(cache.nodeBlocks)
	spawner.Spawn(Sprite2D{Shape: RoundedRectShape2D(graphics.Black, 0), Width: 1, Height: 1, Alpha: 1}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true})
	incrementalFrame(t, world, canvas)
	if len(cache.nodeBlocks) != blocks {
		t.Fatal("deleted node storage was not reused")
	}
}

func BenchmarkRetainedRender2DStatic(b *testing.B) {
	for _, mode := range []string{"base", "unused-material", "empty-particle", "removed-particle"} {
		b.Run(mode, func(b *testing.B) {
			world, canvas, _, _ := incrementalRenderFixture(b, 10000, false)
			if mode == "unused-material" {
				RenderWorldFor(world).RegisterMaterial2D[customMaterial2DTest]()
			}
			if mode == "empty-particle" || mode == "removed-particle" {
				RegisterParticleRenderer2D(world)
				spawner := world.NewSpawner1[ParticleEmitter2D]()
				entity := spawner.Spawn(ParticleEmitter2D{})
				if mode == "removed-particle" {
					world.Despawn(entity)
				}
			}
			for range 8 {
				incrementalFrame(b, world, canvas)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				incrementalFrame(b, world, canvas)
			}
			b.StopTimer()
			cache := world.ScopeValue[renderTree2D, renderTree2D]()
			bytes := uintptr(cap(cache.items))*unsafe.Sizeof(renderItem2D{}) + uintptr(cap(cache.paints))*unsafe.Sizeof(paintItem2D{})
			for _, block := range cache.nodeBlocks {
				bytes += uintptr(cap(block)) * unsafe.Sizeof(retainedEntity2D{})
			}
			for _, node := range cache.nodes {
				bytes += uintptr(cap(node.sprites))*unsafe.Sizeof(Sprite2D{}) + uintptr(cap(node.extra))*unsafe.Sizeof(uint32(0))
			}
			b.ReportMetric(float64(bytes), "retained-B")
		})
	}
}

func TestDynamicRenderInputsAreLocalAndIdempotent(t *testing.T) {
	w := ecs.NewWorld()
	state := RenderWorldFor(w)
	RegisterTextRenderer2D(w)
	if state.patchPaintLists2D != nil {
		t.Fatal("text-only renderer installed the paint list patcher")
	}
	RegisterSpriteRenderer2D(w)
	if (state.patchPaintLists2D != nil) != paintListsEnabled2D {
		t.Fatal("paint list patcher and collector registration differ")
	}
	register := func() {
		RegisterSpineRenderer2D(w)
		RegisterParticleRenderer2D(w)
		RegisterTilemapRenderer2D(w)
		RegisterSpriteTrailRenderer2D(w)
		RegisterSpriteLayersRenderer2D(w)
	}
	register()
	revision := state.registry2D
	register()
	if len(state.inputs2D) != baseRenderInputCount2D+5 || state.registry2D != revision {
		t.Fatalf("duplicate registration changed inputs or revision: %d/%d", len(state.inputs2D), state.registry2D)
	}
	if got := len(NewRenderWorld().retainedInputs()); got != baseRenderInputCount2D {
		t.Fatalf("a second world inherited %d dynamic inputs", got-baseRenderInputCount2D)
	}
}
