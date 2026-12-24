package scene

import (
	"image"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/render"
)

func (tree *renderTree2D) updatePaint(item *renderItem2D, device *render.Device) {
	next := preparePaintItem2D(item, device)
	if next.cacheable != item.paint.cacheable || next.backdrop != item.paint.backdrop {
		tree.routingRevision++
	}
	*item.paint = next
}

// Keep a single contiguous run so a dynamic item never crosses a translucent
// neighbour. An opaque camera containing only UI can use the tiled path even
// with LCD text, whose per-channel coverage depends on the background.
func (view *compositor2D) selectLayer(camera *ExtractedCamera, opaque bool) renderBatch2D {
	var best renderBatch2D
	positions := view.visiblePositions[:0]
	start := 0
	for pos := range view.tree.items {
		item := &view.tree.items[pos]
		if !item.visibleIn(camera) {
			continue
		}
		positions = append(positions, uint32(pos))
		paint := item.paint
		opaque = opaque && paint.cacheable
		if !paint.cacheable || paint.backdrop {
			start = len(positions)
		} else if len(positions)-start > best.end-best.start {
			best = renderBatch2D{start, len(positions)}
		}
	}
	view.visiblePositions = view.visibleRetention.Trim(positions, 64)
	if opaque {
		return renderBatch2D{}
	}
	if best.end-best.start < 2 {
		return renderBatch2D{start: -1}
	}
	return best
}

func (view *compositor2D) layerChanged() bool {
	tree := view.tree
	if !view.valid || view.generation == tree.generation {
		return !view.valid
	}
	if view.generation+1 != tree.generation {
		return true
	}
	if tree.worldMotion {
		return false
	}
	if !tree.hasDamageJournal() {
		return true
	}
	first, last := view.visiblePositions[view.layer.start], view.visiblePositions[view.layer.end-1]
	for _, part := range tree.damage {
		if pos := uint32(part); pos >= first && pos <= last {
			return true
		}
	}
	return false
}

func (view *compositor2D) drawLayer(c *graphics.Canvas2D, world *ecs.World) error {
	if view.layerChanged() {
		view.valid = false
		if err := view.ensureTarget(view.width, view.height); err != nil {
			return err
		}
		// A transparent source-over quad cannot erase previously drawn ink.
		// Clear the attachment before rebuilding the isolated UI.
		width, height := c.Size()
		if err := c.DrawToSize(view.target, render.RenderTargetClear{ClearColor: true}, width, height, func() error {
			positions := view.visiblePositions[view.layer.start:view.layer.end]
			drawRenderItemList2D(c, world, renderItemList2D{items: view.tree.items, indices: positions, count: len(positions)}, DrawViews2D{}, true)
			return nil
		}); err != nil {
			return err
		}
		view.stats.RasterPixels = view.width * view.height
		view.stats.Submitted = view.layer.end - view.layer.start
		view.valid = true
	}
	view.composeLayer(c, world, view.layer, image.Rect(0, 0, view.width, view.height), image.Point{})
	return nil
}

func (view *compositor2D) composeLayer(c *graphics.Canvas2D, world *ecs.World, run renderBatch2D, area image.Rectangle, src image.Point) {
	items := renderItemList2D{items: view.tree.items, indices: view.visiblePositions, count: len(view.visiblePositions)}
	var width, height int
	if view.target != nil {
		width, height = view.target.Size()
		view.stats.CacheBytes = int64(width) * int64(height) * 4
	}
	view.generation = view.tree.generation
	if run.start != 0 {
		drawRenderItemList2D(c, world, items.slice(0, run.start), DrawViews2D{}, true)
	}
	if view.stats.Direct {
		c.ResetProjectionMatrix()
		c.ResetViewMatrix()
		c.BindMaterial2D(nil)
		view.replayScroll(c, world, image.Point{}, view.tree.items[view.tree.scroll.start].clip)
	} else {
		// Negative clip mode samples the already premultiplied color attachment.
		view.drawCachedRect(c, view.bind(c), area, src, float32(width), float32(height), [4][4]float32{3: {1: -1}})
	}
	if run.end != items.count {
		drawRenderItemList2D(c, world, items.slice(run.end, items.count), DrawViews2D{}, true)
	}
}
