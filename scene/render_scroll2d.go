package scene

import (
	"image"
	"slices"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

// Positions form one uninterrupted run in painter order. For a retained
// surface, pending moves the entire display list without rewriting its parts.
type scrollMotion2D struct {
	renderBatch2D
	delta, pending mgl32.Vec2
}

const minScrollItems2D = 64

func smallScroll2D(delta mgl32.Vec2) bool {
	return delta != (mgl32.Vec2{}) && absFloat32(delta[0]) <= 32 && absFloat32(delta[1]) <= 32
}

// Keep the original transforms until a different edit needs them. Compare
// absolute offsets from that baseline, so fractional steps do not accumulate.
func (tree *renderTree2D) moveSurface(world *ecs.World, changed ecs.EntityQuery) bool {
	var next scrollMotion2D
	total := 0
	var clip clipRect2D
	for entity := range changed.All {
		node := tree.nodes[entity]
		if node == nil {
			return false
		}
		count := node.positionCount()
		if !node.properties || !node.ui || node.mixedCamera || count == 0 ||
			count > 1 && int(node.extra[count-2]) != node.first+count-1 ||
			node.text != nil && node.paintList == nil {
			return false
		}
		current := world.GetRef[UIGlobalTransform](entity)
		if current == nil || current.clip != tree.items[node.first].clip {
			return false
		}
		m := current.Matrix
		offset := mgl32.Vec2{m[12] - node.matrix[12], m[13] - node.matrix[13]}
		m[12], m[13] = node.matrix[12], node.matrix[13]
		if m != node.matrix || node.matrix[12]+offset[0] != current.Matrix[12] || node.matrix[13]+offset[1] != current.Matrix[13] {
			return false
		}
		if total == 0 {
			next.start, next.pending, clip = node.first, offset, current.clip
			next.delta = offset.Sub(tree.scroll.pending)
			if !smallScroll2D(next.delta) {
				return false
			}
		} else if offset != next.pending || clip != current.clip {
			return false
		}
		if node.text != nil && (offset[0] != float32(int(offset[0])) || offset[1] != float32(int(offset[1]))) {
			return false
		}
		next.start = min(next.start, node.first)
		next.end = max(next.end, node.first+count)
		total += count
	}
	if total < minScrollItems2D || total != next.end-next.start || tree.scroll.end != 0 && next.renderBatch2D != tree.scroll.renderBatch2D {
		return false
	}
	tree.scroll = next
	tree.damageValid = false
	tree.stats.Reused = len(tree.items)
	tree.generation++
	return true
}

func (tree *renderTree2D) finishScroll() {
	s := tree.scroll
	if s.pending != (mgl32.Vec2{}) {
		var previous ecs.Entity
		for i := s.start; i < s.end; i++ {
			item := &tree.items[i]
			item.translate(s.pending[0], s.pending[1])
			if item.entity != previous {
				node := tree.nodes[item.entity]
				node.matrix[12] += s.pending[0]
				node.matrix[13] += s.pending[1]
				previous = item.entity
			}
		}
		tree.damageValid = false
	}
	tree.scroll = scrollMotion2D{}
}

func (item *renderItem2D) translate(dx, dy float32) {
	item.transform[12] += dx
	item.transform[13] += dy
	if item.paint.cacheable {
		item.paint.rawBounds[0] += dx
		item.paint.rawBounds[2] += dx
		item.paint.rawBounds[1] += dy
		item.paint.rawBounds[3] += dy
	}
}

// Rasterize a guard band along the scrolling axis. While the viewport stays
// inside that band, moving it changes only the sampled source rectangle.
func (view *compositor2D) drawScroll(c *graphics.Canvas2D, world *ecs.World, budget int64) (bool, error) {
	tree := view.tree
	s := tree.scroll
	// The last frame replayed fractional motion directly. Once it stops,
	// commit the offset and let the normal tile or layer cache take over.
	if !view.valid && view.generation == tree.generation {
		return false, nil
	}
	clip := tree.items[s.start].clip
	scale := view.scale
	if clip.hasRounded || scale[0] != float32(int(scale[0])) || scale[1] != float32(int(scale[1])) {
		return false, nil
	}
	delta := mgl32.Vec2{s.delta[0] * scale[0], s.delta[1] * scale[1]}
	area := image.Rect(0, 0, view.width, view.height)
	if clip.valid {
		x0, y0, x1, y1 := clip.minX*scale[0], clip.minY*scale[1], clip.maxX*scale[0], clip.maxY*scale[1]
		if x0 != float32(int(x0)) || y0 != float32(int(y0)) || x1 != float32(int(x1)) || y1 != float32(int(y1)) {
			return false, nil
		}
		area = area.Intersect(image.Rectangle{Min: image.Pt(int(x0), int(y0)), Max: image.Pt(int(x1), int(y1))})
	}
	if area.Empty() {
		return false, nil
	}
	start, found := slices.BinarySearch(view.visiblePositions, uint32(s.start))
	run := renderBatch2D{start, start + s.end - s.start}
	if !found || run.end > len(view.visiblePositions) || view.visiblePositions[run.end-1] != uint32(s.end-1) {
		return false, nil
	}
	same := view.valid && view.scroll == run && (view.generation == tree.generation || view.generation+1 == tree.generation)
	if !same {
		view.scrollDerivatives = false
		for i := s.start; i < s.end; i++ {
			item := &tree.items[i]
			if !item.paint.cacheable || item.paint.backdrop || item.clip != clip || item.transform[1] != 0 || item.transform[4] != 0 {
				return false, nil
			}
			if item.kind == renderItemShape2D || item.texture.MipLevels() > 1 || item.material2D != nil {
				view.scrollDerivatives = true
			}
			if item.kind == renderItemTextLayer2D {
				raster := normalizeTextRasterScale(item.snapshot[textPaint2D]().rasterScale)
				if raster != float64(scale[0]) || raster != float64(scale[1]) {
					return false, nil
				}
			}
		}
	}

	// A fractional physical step changes sampling. Replay the original quads
	// with their shared offset instead of rebuilding the list or filtering pixels.
	if delta[0] != float32(int(delta[0])) || delta[1] != float32(int(delta[1])) {
		if view.target != nil {
			w, h := view.target.Size()
			if int64(w)*int64(h)*4 > budget {
				if err := view.releaseTarget(); err != nil {
					return true, err
				}
			}
		}
		view.scroll = renderBatch2D{}
		view.valid, view.prepared = false, false
		view.stats.Direct = true
		view.composeLayer(c, world, run, area, image.Point{})
		return true, nil
	}
	// Distance field antialiasing uses derivatives over 2x2 pixel groups.
	// Align the first copy to the window grid. An odd step needs the other
	// phase as well, stored next to it in the same attachment.
	if delta[0] != 0 && delta[1] != 0 {
		return false, nil
	}
	parity := area.Min
	if c.Device().Driver().RendererInfo().RenderTargetBottomLeft {
		parity.Y += view.height
	}
	// Shrink the guard band before giving up an otherwise reusable layer.
	// Even padding keeps the first copy on the same derivative grid.
	base := image.Pt(parity.X&1, parity.Y&1)
	size := area.Size().Add(base)
	size.X = (size.X + 1) &^ 1
	size.Y = (size.Y + 1) &^ 1
	var padding, phase image.Point
	axis, cross, pad, shift := &size.Y, size.X, &padding.Y, &phase.Y
	if delta[0] != 0 {
		axis, cross, pad, shift = &size.X, size.Y, &padding.X, &phase.X
	}
	limit := budget / (4 * int64(cross))
	odd := view.scrollDerivatives && (int(delta[0])|int(delta[1]))&1 != 0
	if odd {
		limit = limit/2 - 2
	}
	if limit < int64(*axis)+4 {
		return false, nil
	}
	margin := int(min(compositeTileSize2D, (limit-int64(*axis))/2)) &^ 1
	*pad = margin
	base = base.Add(padding)
	*axis += 2 * margin
	if odd {
		*axis = (*axis + 2) * 2
		*shift = *axis/2 + 1
	}
	reuse := false
	if same {
		w, h := view.target.Size()
		if view.generation != tree.generation {
			view.scrollOffset = view.scrollOffset.Sub(image.Pt(int(delta[0]), int(delta[1])))
		}
		reuse = w == size.X && h == size.Y && view.scrollOffset.X >= -padding.X && view.scrollOffset.Y >= -padding.Y && view.scrollOffset.X <= padding.X && view.scrollOffset.Y <= padding.Y
	}
	view.scroll, view.prepared, view.skipFrames = run, false, 0
	if !reuse {
		view.scrollOffset = image.Point{}
		view.valid = false
		if err := view.ensureTarget(size.X, size.Y); err != nil {
			return true, err
		}
		err := c.DrawToSize(view.target, render.RenderTargetClear{ClearColor: true}, float32(size.X)/scale[0], float32(size.Y)/scale[1], func() error {
			c.BindMaterial2D(nil)
			offset := base.Sub(area.Min)
			if phase != (image.Point{}) {
				view.scissor = render.Rect{Width: int32(size.X), Height: int32(size.Y)}
				if phase.X != 0 {
					view.scissor.Width /= 2
				} else {
					view.scissor.Height /= 2
				}
				c.Device().Driver().SetScissor(&view.scissor)
				view.replayScroll(c, world, offset, clipRect2D{})
				c.DrawFrame()
				view.scissor.X, view.scissor.Y = int32(phase.X&^1), int32(phase.Y&^1)
				c.Device().Driver().SetScissor(&view.scissor)
			}
			view.replayScroll(c, world, offset.Add(phase), clipRect2D{})
			return nil
		})
		if err != nil {
			return true, err
		}
		view.stats.RasterPixels = size.X * size.Y
		view.valid = true
	}
	src := base.Add(view.scrollOffset)
	if (view.scrollOffset.X|view.scrollOffset.Y)&1 != 0 {
		src = src.Add(phase)
	}
	view.composeLayer(c, world, run, area, src)
	return true, nil
}

func (view *compositor2D) replayScroll(c *graphics.Canvas2D, world *ecs.World, offset image.Point, clip clipRect2D) {
	state := RenderWorldFor(world)
	viewport := renderViewport2DForSpace(c, world, true)
	s := view.tree.scroll
	dx, dy := float32(offset.X)/view.scale[0]+s.pending[0], float32(offset.Y)/view.scale[1]+s.pending[1]
	for i := s.start; i < s.end; i++ {
		view.replay = view.tree.items[i]
		item := &view.replay
		item.transform[12] += dx
		item.transform[13] += dy
		item.clip = clip
		if item.texture != nil {
			c.BindTexture(item.texture)
		}
		state.drawers2D[item.kind](c, item, viewport)
		// Avoid regrowing a large batch after the canvas retention window.
		if !view.stats.Direct && (i-s.start+1)%256 == 0 {
			c.DrawFrame()
		}
	}
	view.stats.Submitted += s.end - s.start
}
