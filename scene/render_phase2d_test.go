package scene

import (
	"runtime"
	"slices"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
)

type materialBatch2D struct {
	start, end, sortIndex int
	material              renderMaterialKey
	ui                    bool
}

func buildRenderPhase2DBatches(items []renderItem2D) []materialBatch2D {
	return buildRenderPhase2DBatchesInto(items, nil)
}

func TestStreamRenderPhase2DExplicitViewsCullInCanvasSpace(t *testing.T) {
	canvas := graphics.NewCanvas2D(nil, 400, 300)
	world := ecs.NewWorld()
	items := []renderItem2D{{}, {ui: true}}
	views := DrawViews2D{World: mgl32.Translate3D(200, 150, 0).Mul4(mgl32.Scale3D(2, -2, 1)), UI: mgl32.Translate3D(200, 150, 0)}
	drawRenderPhase2D(canvas, world, items, views, false, nil, func(batch renderBatch2D, viewport renderViewport2D, _ bool) {
		// Negative module coordinates land inside the canvas after the view transform.
		if !viewport.visible(mgl32.Translate3D(-80, -60, 0), 20, 20) {
			t.Fatalf("ui=%v: visible negative coordinates were culled", items[batch.start].ui)
		}
		if viewport.visible(mgl32.Translate3D(1000, 1000, 0), 20, 20) {
			t.Fatalf("ui=%v: off-canvas geometry was not culled", items[batch.start].ui)
		}
	})
}

func buildRenderPhase2DBatchesInto(items []renderItem2D, batches []materialBatch2D) []materialBatch2D {
	new(renderSnapshots2D).sortItems(items)

	if len(items) == 0 {
		return batches[:0]
	}
	batches = batches[:0]
	if cap(batches) < len(items) {
		batches = make([]materialBatch2D, 0, len(items))
	}
	for start := 0; start < len(items); {
		end := start + 1
		key := items[start].renderSortKey()
		material := items[start].material
		for end < len(items) {
			nextKey := items[end].renderSortKey()
			if nextKey.ui != key.ui || nextKey.sortIndex != key.sortIndex || items[end].material != material {
				break
			}
			end++
		}
		batches = append(batches, materialBatch2D{
			start:     start,
			end:       end,
			ui:        key.ui,
			sortIndex: key.sortIndex,
			material:  material,
		})
		start = end
	}
	return batches
}

func TestStreamRenderPhase2DPreservesMixedBatchBoundaries(t *testing.T) {
	items := []renderItem2D{
		{entity: 8, kind: renderItemSprite2D, ui: true, material: renderMaterialKey{textureID: 2}},
		{entity: 3, kind: renderItemRigby2D, material: renderMaterialKey{textureID: 3}},
		{entity: 1, kind: renderItemSprite2D, material: renderMaterialKey{textureID: 1}},
		{entity: 2, kind: renderItemSprite2D, material: renderMaterialKey{textureID: 1}},
		{entity: 4, kind: renderItemRigby2D, material: renderMaterialKey{textureID: 3}},
		{entity: 5, kind: renderItemSprite2D, material: renderMaterialKey{textureID: 1}},
		{entity: 6, kind: renderItemShape2D, material: renderMaterialKey{textureID: 4}},
		{entity: 7, kind: renderItemSprite2D, material: renderMaterialKey{textureID: 1}},
	}
	world := ecs.NewWorld()
	canvas := graphics.NewCanvas2D(nil, 320, 180)
	batched := func(item *renderItem2D) bool { return item.kind == renderItemRigby2D }
	var orders []ecs.Entity
	var begins []ecs.Entity
	var sizes []int
	new(renderSnapshots2D).sortItems(items)
	drawRenderPhase2D(canvas, world, items, DrawViews2D{}, false, batched, func(batch renderBatch2D, _ renderViewport2D, begin bool) {
		if begin {
			begins = append(begins, items[batch.start].entity)
		}
		sizes = append(sizes, batch.end-batch.start)
		for _, item := range items[batch.start:batch.end] {
			orders = append(orders, item.entity)
		}
	})
	if !slices.Equal(orders, []ecs.Entity{1, 2, 3, 4, 5, 6, 7, 8}) || !slices.Equal(begins, []ecs.Entity{1, 3, 5, 6, 7, 8}) || !slices.Equal(sizes, []int{1, 1, 2, 1, 1, 1, 1}) {
		t.Fatalf("orders=%v begins=%v sizes=%v", orders, begins, sizes)
	}
	if allocations := testing.AllocsPerRun(100, func() {
		drawRenderPhase2D(canvas, world, items, DrawViews2D{}, false, batched, func(renderBatch2D, renderViewport2D, bool) {})
	}); allocations != 0 {
		t.Fatalf("stream allocations = %v", allocations)
	}
}

func TestIndexedRenderPhase2DPreservesFilteredBatches(t *testing.T) {
	items := []renderItem2D{
		{entity: 1, kind: renderItemSprite2D},
		{entity: 2, kind: renderItemShape2D},
		{entity: 3, kind: renderItemRigby2D},
		{entity: 4, kind: renderItemShape2D},
		{entity: 5, kind: renderItemRigby2D},
		{entity: 6, kind: renderItemSprite2D},
		{entity: 7, kind: renderItemSprite2D, ui: true},
	}
	for i := range items {
		items[i].material.textureID = uint64(items[i].kind)
	}
	indices := []uint32{0, 2, 4, 5, 6}
	filtered := renderItemList2D{items: items, indices: indices, count: len(indices)}
	world, canvas := ecs.NewWorld(), graphics.NewCanvas2D(nil, 320, 180)
	var orders []ecs.Entity
	var sizes []int
	batched := func(item *renderItem2D) bool { return item.kind == renderItemRigby2D }
	drawRenderPhaseList2D(canvas, world, filtered, DrawViews2D{}, false, batched, func(batch renderBatch2D, _ renderViewport2D, _ bool) {
		subset := filtered.slice(batch.start, batch.end)
		sizes = append(sizes, subset.len())
		for i := 0; i < subset.len(); i++ {
			if subset.at(i) != &items[indices[batch.start+i]] {
				t.Fatal("filtered batch copied a render item")
			}
			orders = append(orders, subset.at(i).entity)
		}
	})
	if !slices.Equal(orders, []ecs.Entity{1, 3, 5, 6, 7}) || !slices.Equal(sizes, []int{1, 2, 1, 1}) {
		t.Fatalf("filtered orders=%v sizes=%v", orders, sizes)
	}
	drawRenderPhaseList2D(canvas, world, renderItemList2D{items: items}, DrawViews2D{}, false, batched, func(renderBatch2D, renderViewport2D, bool) {
		t.Fatal("empty camera filter drew an unfiltered item")
	})
	if allocations := testing.AllocsPerRun(100, func() {
		drawRenderPhaseList2D(canvas, world, filtered, DrawViews2D{}, false, batched, func(renderBatch2D, renderViewport2D, bool) {})
	}); allocations != 0 {
		t.Fatalf("filtered traversal allocated %v times", allocations)
	}
}

func BenchmarkRenderPhase2DTraversal(b *testing.B) {
	for _, alternating := range []bool{false, true} {
		name := "shared"
		if alternating {
			name = "alternating"
		}
		b.Run(name, func(b *testing.B) {
			items := make([]renderItem2D, 10000)
			for i := range items {
				items[i].entity = ecs.Entity(i)
				if alternating {
					items[i].material.textureID = uint64(i % 2)
				}
			}
			canvas, world := graphics.NewCanvas2D(nil, 320, 180), ecs.NewWorld()
			var total ecs.Entity
			b.Run("materialized", func(b *testing.B) {
				batches := buildRenderPhase2DBatches(items)
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					batches = buildRenderPhase2DBatchesInto(items, batches)
					for _, batch := range batches {
						for i := batch.start; i < batch.end; i++ {
							total += items[i].entity
						}
					}
				}
			})
			b.Run("stream", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					drawRenderPhase2D(canvas, world, items, DrawViews2D{}, false, nil, func(batch renderBatch2D, _ renderViewport2D, _ bool) { total += items[batch.start].entity })
				}
			})
			runtime.KeepAlive(total)
		})
	}
}

func drawRenderPhase2D(c *graphics.Canvas2D, world *ecs.World, items []renderItem2D, views DrawViews2D, cull bool, batched func(*renderItem2D) bool, draw func(renderBatch2D, renderViewport2D, bool)) {
	drawRenderPhaseList2D(c, world, renderItemList2D{items: items, count: len(items)}, views, cull, batched, draw)
}

func TestRenderOrderReusesPermutationWithoutMovingPayloadsTwice(t *testing.T) {
	var snapshots renderSnapshots2D
	items := make([]renderItem2D, 257)
	frame := func(step int) {
		for i := range items {
			items[i] = renderItem2D{entity: ecs.Entity(i + 1), sequence: uint32(i), sortIndex: (i * step) % len(items)}
		}
		snapshots.sortItems(items)
		for i := range items {
			item := &items[i]
			if item.sortIndex != i || item.entity != ecs.Entity(item.sequence)+1 || int(item.sequence)*step%len(items) != i {
				t.Fatalf("step %d position %d received entity %d, key %d", step, i, item.entity, item.sortIndex)
			}
		}
	}
	for _, step := range []int{1, 97, 97, 13, 1, 23} {
		frame(step)
	}
	if n := testing.AllocsPerRun(50, func() { frame(23) }); n != 0 {
		t.Fatalf("warm permutation allocated %v times", n)
	}
	items = items[:127]
	frame(31)
}
