package scene

import (
	"image"
	"math"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/internal/xxh64"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

const compositeTileSize2D = 128
const defaultCompositeBudget2D = 64 << 20

func (tree *renderTree2D) shouldComposite(c *graphics.Canvas2D) bool {
	// Tiles are rasterized in logical units. Resampling them to a different
	// pixel grid changes sharpness whenever a frame switches to direct drawing.
	driver := c.Device().Driver()
	if driver == nil {
		return false
	}
	viewport := driver.Viewport()
	width, height := c.Size()
	if float32(viewport.Width) != width || float32(viewport.Height) != height {
		return false
	}
	// A single small item costs less to draw than a full viewport texture.
	if len(tree.items) != 1 {
		return len(tree.items) > 1
	}
	item := &tree.items[0]
	if item.paint == nil || !item.paint.cacheable {
		return false
	}
	bounds := item.paint.boundsRect(item)
	return bounds.Dx() > compositeTileSize2D || bounds.Dy() > compositeTileSize2D
}

func floatPair2D(a, b float32) uint64 {
	return uint64(xxh64.Float32(a)) | uint64(xxh64.Float32(b))<<32
}

func colorHash2D(c graphics.ColorRGBA) uint64 {
	return xxh64.Words(floatPair2D(c.R, c.G), floatPair2D(c.B, c.A))
}

type paintItem2D struct {
	contentHash uint64
	rawBounds   [4]float32
	isOpaque    bool
	cacheable   bool
	fringe      int
}

func paintMix2D(hash, value uint64) uint64 {
	return (hash ^ (value + 0x9e3779b97f4a7c15 + hash<<6 + hash>>2)) * 0x100000001b3
}

func preparePaintItem2D(item *renderItem2D, device *render.Device) paintItem2D {
	if !item.ui || item.materialData().Shader != nil || item.kind != renderItemSprite2D && item.kind != renderItemShape2D && item.kind != renderItemTextLayer2D {
		return paintItem2D{}
	}
	if item.texture.DynamicContent() {
		return paintItem2D{}
	}
	// Hash values rather than snapshot addresses. Retained text and sprite
	// snapshots may move during capacity growth without changing any pixels.
	// Translation is relative to the tile and is included in tileHash.
	m := &item.transform
	hash := xxh64.Words(colorHash2D(item.color), floatPair2D(item.anchor[0], item.anchor[1]),
		floatPair2D(item.width, item.height), uint64(item.kind),
		floatPair2D(m[0], m[1]), floatPair2D(m[2], m[3]), floatPair2D(m[4], m[5]),
		floatPair2D(m[6], m[7]), floatPair2D(m[8], m[9]), floatPair2D(m[10], m[11]), uint64(xxh64.Float32(m[15])))
	if texture := item.texture; texture != nil {
		uv := textureMatrix(texture)
		sx, sy := texture.RasterScale()
		hash = xxh64.Words(hash, texture.BatchKey(), texture.ContentRevision(), floatPair2D(uv[0], uv[1]),
			floatPair2D(uv[2], uv[3]), floatPair2D(uv[4], uv[5]), floatPair2D(uv[6], uv[7]), uint64(xxh64.Float32(uv[8])),
			uint64(texture.SourceWidth), uint64(texture.SourceHeight), uint64(texture.OffsetX), uint64(texture.OffsetY), floatPair2D(sx, sy))
		if !texture.ValidFor(device) {
			return paintItem2D{cacheable: true}
		}
	}
	var minX, minY, maxX, maxY float32
	fringe := 1
	var opaque image.Rectangle
	if item.kind == renderItemTextLayer2D {
		text := item.snapshot[textPaint2D]()
		if text == nil {
			return paintItem2D{}
		}
		scale := float32(normalizeTextRasterScale(text.rasterScale))
		step := float64(compositeTileSize2D) * normalizeTextRasterScale(text.rasterScale)
		if step != math.Trunc(step) {
			// Slot translations must preserve the glyph's raster grid phase.
			return paintItem2D{}
		}
		fringe = int(math.Ceil(float64(max(1, 1/scale))))
		hash = xxh64.Words(hash, floatPair2D(text.Alpha, scale), xxh64.Bool(text.LCD), xxh64.Bool(item.outlined), xxh64.Bool(item.lcdText))
		minX, minY = float32(math.Inf(1)), float32(math.Inf(1))
		maxX, maxY = -minX, -minY
		for i := item.glyphStart; i < item.glyphEnd; i++ {
			glyph := text.glyphs[i]
			base := glyph.raster.Glyph()
			source := base
			if item.outlined {
				source = text.outlineGlyphs[i].Glyph()
			}
			hash = xxh64.Words(hash, floatPair2D(glyph.x, glyph.y), floatPair2D(glyph.logicalWidth, glyph.logicalHeight),
				source.AtlasKey(), uint64(source.Atlas), uint64(source.X), uint64(source.Y), uint64(source.Width), uint64(source.Height),
				uint64(source.Rune), floatPair2D(source.OffsetX, source.OffsetY), uint64(xxh64.Float32(source.Advance)))
			if !source.Visible() {
				continue
			}
			x := glyph.x + (source.OffsetX-base.OffsetX)/scale
			y := glyph.y + (source.OffsetY-base.OffsetY)/scale
			a, b, d, e, _ := boundsFromBase2D(item.transform.Mul4(mgl32.Translate3D(x, y, 0)), float32(source.Width)/scale, float32(source.Height)/scale)
			minX, minY, maxX, maxY = min(minX, a), min(minY, b), max(maxX, d), max(maxY, e)
		}
		if minX > maxX {
			return paintItem2D{cacheable: true}
		}
	} else {
		sprite := item.snapshot[Sprite2D]()
		if sprite == nil {
			return paintItem2D{}
		}
		shape := &sprite.Shape
		hash = xxh64.Words(hash, uint64(shape.Kind), colorHash2D(shape.Fill), colorHash2D(shape.Border),
			floatPair2D(shape.Radius, shape.BorderWidth), colorHash2D(sprite.Tint), uint64(xxh64.Float32(sprite.Alpha)))
		if slice := sprite.Slice; slice != nil {
			hash = xxh64.Words(hash, floatPair2D(slice.Left, slice.Right), floatPair2D(slice.Top, slice.Bottom))
		}
		matrix := item.quadTransform()
		minX, minY, maxX, maxY, _ = boundsFromBase2D(matrix, item.width, item.height)
		if item.kind == renderItemShape2D && sprite.Shape.Kind == render.ShapeRoundedRect && sprite.Shape.Radius == 0 && sprite.Shape.BorderWidth == 0 && sprite.Shape.Fill.A == 1 && sprite.Alpha == 1 && !item.clip.hasRounded && matrix[1] == 0 && matrix[4] == 0 && matrix[3] == 0 && matrix[7] == 0 && matrix[15] == 1 {
			opaque = image.Rect(int(math.Ceil(float64(minX))), int(math.Ceil(float64(minY))), int(math.Floor(float64(maxX))), int(math.Floor(float64(maxY))))
		}
	}
	// Quarter-pixel text rasterization can extend one pixel past base glyph
	// metrics. Keep a conservative fringe around every primitive.
	if !finitePaintBounds2D(minX, minY, maxX, maxY) {
		return paintItem2D{}
	}
	paint := paintItem2D{contentHash: hash, rawBounds: [4]float32{minX, minY, maxX, maxY}, isOpaque: !opaque.Empty(), cacheable: true, fringe: fringe}
	return paint
}

// Geometry-only updates reuse the content fingerprint and glyph geometry.
func (paint paintItem2D) rectangles(item *renderItem2D) (bounds, opaque image.Rectangle) {
	return paint.boundsRect(item), paint.opaqueRect(item)
}

func (paint paintItem2D) boundsRect(item *renderItem2D) image.Rectangle {
	b := paint.rawBounds
	bounds := image.Rect(int(math.Floor(float64(b[0])))-paint.fringe, int(math.Floor(float64(b[1])))-paint.fringe, int(math.Ceil(float64(b[2])))+paint.fringe, int(math.Ceil(float64(b[3])))+paint.fringe)
	if item.clip.valid {
		clip := image.Rect(int(math.Floor(float64(item.clip.minX))), int(math.Floor(float64(item.clip.minY))), int(math.Ceil(float64(item.clip.maxX))), int(math.Ceil(float64(item.clip.maxY))))
		bounds = bounds.Intersect(clip)
	}
	return bounds
}

func (paint paintItem2D) opaqueRect(item *renderItem2D) image.Rectangle {
	if !paint.isOpaque || item.clip.hasRounded {
		return image.Rectangle{}
	}
	b := paint.rawBounds
	opaque := image.Rect(int(math.Ceil(float64(b[0]))), int(math.Ceil(float64(b[1]))), int(math.Floor(float64(b[2]))), int(math.Floor(float64(b[3]))))
	if item.clip.valid {
		inner := image.Rect(int(math.Ceil(float64(item.clip.minX))), int(math.Ceil(float64(item.clip.minY))), int(math.Floor(float64(item.clip.maxX))), int(math.Floor(float64(item.clip.maxY))))
		opaque = opaque.Intersect(inner)
	}
	return opaque
}

func (paint *paintItem2D) tileHash(item *renderItem2D, rect image.Rectangle) uint64 {
	hash := xxh64.Words(paint.contentHash, floatPair2D(item.transform[12]-float32(rect.Min.X), item.transform[13]-float32(rect.Min.Y)))
	if item.clip.valid {
		clip := item.clip
		// Only the clip that intersects this tile affects its pixels.
		clip.minX, clip.minY = max(clip.minX, float32(rect.Min.X))-float32(rect.Min.X), max(clip.minY, float32(rect.Min.Y))-float32(rect.Min.Y)
		clip.maxX, clip.maxY = min(clip.maxX, float32(rect.Max.X))-float32(rect.Min.X), min(clip.maxY, float32(rect.Max.Y))-float32(rect.Min.Y)
		hash = xxh64.Words(hash, floatPair2D(clip.minX, clip.minY), floatPair2D(clip.maxX, clip.maxY))
		if clip.hasRounded {
			r := &clip.rounded
			hash = xxh64.Words(hash, floatPair2D(r.minX-float32(rect.Min.X), r.minY-float32(rect.Min.Y)),
				floatPair2D(r.maxX-float32(rect.Min.X), r.maxY-float32(rect.Min.Y)), uint64(xxh64.Float32(r.radius)), colorHash2D(r.maskColor))
		}
	}
	return hash
}

func finitePaintBounds2D(values ...float32) bool {
	for _, v := range values {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || v < -1<<29 || v > 1<<29 {
			return false
		}
	}
	return true
}

type compositeTile2D struct {
	candidates     []renderPart2D // front to back, including occluded content
	hash, previous uint64
	slot           int
	visible        uint32 // visible candidates form a prefix
	covered        bool
	dirty          bool
	changed        bool
}

func (tile *compositeTile2D) visibleItems() []renderPart2D { return tile.candidates[:tile.visible] }

type compositeCoverage2D struct {
	visible uint32
	present bool
}

type compositeReuse2D struct {
	hash uint64
	slot int
	used bool
}

// CompositeSettings2D bounds the persistent viewport cache. A negative budget
// disables it; zero selects 64 MiB. Dense animation uses direct drawing.
type CompositeSettings2D struct{ MaxCacheBytes int64 }

// CompositeStatistics2D distinguishes cached pixels from draw submission work.
// RasterPixels is the area redrawn, not a GPU time or fragment-count estimate.
type CompositeStatistics2D struct {
	Tiles, DirtyTiles            int
	ReusedTiles                  int
	RasterPixels                 int
	Submitted, Occluded          int
	PreparedItems, PreparedTiles int
	CacheBytes                   int64
	Direct                       bool
}

type compositor2D struct {
	texture           *graphics.Texture
	tree              *renderTree2D
	target            *render.RenderTarget
	device            *render.Device
	tiles             []compositeTile2D
	damageTiles       []int
	coverage          []compositeCoverage2D
	usedSlots         []bool
	visiblePositions  []uint32
	reuse             []compositeReuse2D
	replay            renderItem2D
	indicesRetention  reuse.Retention
	coverageRetention reuse.Retention
	visibleRetention  reuse.Retention
	stats             CompositeStatistics2D
	columns           int
	seen              uint64
	cameraKey         uint64
	routingRevision   uint64
	occluded          int
	generation        uint64
	height            int
	width             int
	clear             graphics.ColorRGBA
	prepared          bool
	valid             bool
	spatial           bool
}

// compositeUI2D consumes a full UI output. Other camera pipelines, transparent
// outputs and custom materials keep their normal rendering semantics.
func (view *compositor2D) draw(c *graphics.Canvas2D, world *ecs.World, state *RenderWorld, camera ExtractedCamera, tree *renderTree2D, budget int64) (bool, error) {
	generation := tree.generation
	widthValue, heightValue := c.Size()
	width, height := int(widthValue), int(heightValue)
	bytes := int64(width) * int64(height) * 4
	view.stats = CompositeStatistics2D{}
	if camera.Target != nil || camera.Pipeline != CameraPipeline2D || !camera.Camera.Clear || camera.Camera.ClearColor.A != 1 || c.BlendState() != render.PremultipliedAlphaBlend || width <= 0 || height <= 0 || bytes > budget {
		view.stats.Direct = true
		return false, view.dispose()
	}
	if _, ok := c.Device().Driver().(render.RenderTargetDriver); !ok {
		view.stats.Direct = true
		return false, nil
	}
	resized := view.width != width || view.height != height || view.device != c.Device()
	if resized {
		if err := view.dispose(); err != nil {
			return true, err
		}
		view.width, view.height, view.device = width, height, c.Device()
		view.columns = (width + compositeTileSize2D - 1) / compositeTileSize2D
		view.tiles = make([]compositeTile2D, view.columns*((height+compositeTileSize2D-1)/compositeTileSize2D))
		capacity := 1
		for capacity < len(view.tiles)*4 {
			capacity *= 2
		}
		view.reuse = make([]compositeReuse2D, capacity)
		view.usedSlots = make([]bool, len(view.tiles))
	}
	clearChanged := view.clear != camera.Camera.ClearColor
	view.clear = camera.Camera.ClearColor
	cameraKey := xxh64.Words(uint64(camera.Entity), uint64(camera.defaultUI), camera.Scene.ID, camera.Scene.Order,
		xxh64.Bool(camera.Scene.Overlay), xxh64.Bool(camera.RenderLayers.empty), xxh64.Words(camera.RenderLayers.blocks...))
	if !view.prepared || view.tree != tree || view.generation != generation || clearChanged || view.cameraKey != cameraKey {
		clear(view.reuse)
		if view.valid && !clearChanged {
			for i := range view.tiles {
				tile := &view.tiles[i]
				entry := view.reuseEntry(tile.previous)
				*entry = compositeReuse2D{hash: tile.previous, slot: tile.slot, used: true}
			}
		}
		if view.prepared && view.spatial && view.tree == tree && view.generation+1 == generation && tree.damageValid && !clearChanged && view.cameraKey == cameraKey && len(view.coverage) == len(tree.items) {
			if !view.updateDamage(tree, camera, tree.damage) {
				view.stats.Direct = true
				return false, view.releaseTarget()
			}
		} else {
			view.stats.PreparedTiles = len(view.tiles)
			view.occluded = 0
			// Dense scrolling uses sequential preparation without maintaining a
			// spatial index that will be replaced again on the next frame.
			spatial := tree.stats.PropertiesUpdated <= max(16, len(tree.items)/8)
			if spatial {
				view.coverage = reuse.Resize(view.coverage, len(tree.items))
				clear(view.coverage)
			}
			for i := range view.tiles {
				tile := &view.tiles[i]
				tile.candidates = tile.candidates[:0]
				tile.changed = false
				tile.visible = 0
				r := view.tileRect(i)
				tile.hash, tile.covered = paintMix2D(uint64(r.Dx()), uint64(r.Dy())), false
			}
			screen := image.Rect(0, 0, width, height)
			if !view.prepared || view.tree != tree || view.cameraKey != cameraKey || view.routingRevision != tree.routingRevision {
				view.visiblePositions = tree.appendVisiblePositions(world, camera, view.visiblePositions[:0])
				view.routingRevision = tree.routingRevision
			}
			positions := view.visiblePositions
			// One reverse traversal builds spatial bins and rejects occluded parts.
			for i := len(positions) - 1; i >= 0; i-- {
				view.stats.PreparedItems++
				item := &tree.items[positions[i]]
				part := item.part
				paint := item.paint
				if paint == nil || !paint.cacheable {
					view.stats.Direct = true
					return false, view.releaseTarget()
				}
				raw, opaque := paint.rectangles(item)
				bounds := raw.Intersect(screen)
				if bounds.Empty() {
					continue
				}
				if spatial {
					view.coverage[part].present = true
				}
				x0, y0 := bounds.Min.X/compositeTileSize2D, bounds.Min.Y/compositeTileSize2D
				x1, y1 := (bounds.Max.X-1)/compositeTileSize2D, (bounds.Max.Y-1)/compositeTileSize2D
				visible := false
				for y := y0; y <= y1; y++ {
					for x := x0; x <= x1; x++ {
						index := y*view.columns + x
						tile := &view.tiles[index]
						if spatial || !tile.covered {
							tile.candidates = append(tile.candidates, part)
						}
						if tile.covered {
							continue
						}
						visible = true
						if spatial {
							view.coverage[part].visible++
						}
						tile.visible++
						tile.hash = paintMix2D(tile.hash, paint.tileHash(item, view.tileRect(index)))
						if view.tileRect(index).In(opaque) {
							tile.covered = true
						}
					}
				}
				if !visible {
					view.occluded++
				}
			}
			view.spatial = spatial
		}
		view.generation, view.prepared = generation, true
		view.tree = tree
		view.cameraKey = cameraKey
	}
	view.stats.Tiles, view.stats.CacheBytes, view.stats.Occluded = len(view.tiles), bytes, view.occluded
	view.visiblePositions = view.visibleRetention.Trim(view.visiblePositions, 64)
	if !view.spatial {
		view.coverage = view.coverage[:0]
	}
	view.coverage = view.coverageRetention.Trim(view.coverage, 64)
	clear(view.usedSlots)
	changed := 0
	indexCapacity, indexCount := 0, 0
	for i := range view.tiles {
		tile := &view.tiles[i]
		indexCapacity += cap(tile.candidates)
		indexCount += len(tile.candidates)
		tile.dirty = !view.valid || clearChanged || tile.hash != tile.previous
		if tile.hash != tile.previous || clearChanged {
			changed++
		}
		if !tile.dirty {
			view.usedSlots[tile.slot] = true
		}
	}
	if view.indicesRetention.TrimCapacity(indexCapacity, indexCount, len(view.tiles)*16) != 0 {
		for i := range view.tiles {
			tile := &view.tiles[i]
			target := max(16, len(tile.candidates)*2)
			if cap(tile.candidates) > target {
				indices := make([]renderPart2D, len(tile.candidates), target)
				copy(indices, tile.candidates)
				tile.candidates = indices
			}
		}
	}
	dirty := 0
	for i := range view.tiles {
		tile := &view.tiles[i]
		if !tile.dirty {
			continue
		}
		if view.valid && !clearChanged {
			entry := view.reuseEntry(tile.hash)
			if entry.used {
				tile.slot, tile.dirty = entry.slot, false
				view.usedSlots[tile.slot] = true
				view.stats.ReusedTiles++
				continue
			}
		}
		dirty++
	}
	// Full-screen animation avoids the extra render target pass and bandwidth.
	if view.target != nil && changed*2 > len(view.tiles) && dirty*2 > len(view.tiles) {
		view.valid, view.stats.Direct = false, true
		view.commitTiles()
		return false, nil
	}
	for i := range view.tiles {
		tile := &view.tiles[i]
		if !tile.dirty {
			continue
		}
		// Keep identity placement when possible. Edge slots must have the same
		// dimensions; reused slots cannot be overwritten during this frame.
		slot := i
		if view.usedSlots[slot] {
			r := view.tileRect(i)
			for slot = 0; slot < len(view.tiles); slot++ {
				other := view.tileRect(slot)
				if !view.usedSlots[slot] && r.Size() == other.Size() {
					break
				}
			}
		}
		tile.slot = slot
		view.usedSlots[slot] = true
	}
	view.stats.DirtyTiles = dirty
	if dirty != 0 {
		if view.target == nil {
			var err error
			view.target, err = render.NewRenderTarget(render.RenderTargetDescriptor{SingleSample: true, Width: width, Height: height})
			if err != nil {
				return true, err
			}
			view.texture, err = graphics.CreateTextureFromRenderTarget(view.target)
			if err != nil {
				return true, err
			}
		}
		full := !view.valid || dirty == len(view.tiles)
		err := c.DrawTo(view.target, render.RenderTargetClear{ClearColor: full, Color: render.Color(view.clear)}, func() error {
			c.ResetProjectionMatrix()
			c.ResetViewMatrix()
			c.BindMaterial2D(nil)
			for i := range view.tiles {
				tile := &view.tiles[i]
				if !tile.dirty {
					continue
				}
				r := view.tileRect(tile.slot)
				logical := view.tileRect(i)
				dx, dy := float32(r.Min.X-logical.Min.X), float32(r.Min.Y-logical.Min.Y)
				view.stats.RasterPixels += r.Dx() * r.Dy()
				c.PushClipRect(float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy()))
				if !full {
					// Opaque output lets an ordinary opaque quad reset precisely the
					// dirty pixels, including pixels uncovered by removals or moves.
					model := mgl32.Translate3D(float32(r.Min.X), float32(r.Min.Y), 0).Mul4(mgl32.Scale3D(float32(r.Dx()), float32(r.Dy()), 1))
					c.DrawShapeMatrices(model, mgl32.Ident3(), float32(r.Dx()), float32(r.Dy()), render.ShapeRoundedRect, view.clear, graphics.ColorRGBA{}, 0, 0, 1)
				}
				for j := int(tile.visible) - 1; j >= 0; j-- {
					view.replay = *tree.itemForPart(tile.candidates[j])
					item := &view.replay
					item.transform[12] += dx
					item.transform[13] += dy
					if item.clip.valid {
						item.clip.minX, item.clip.maxX = item.clip.minX+dx, item.clip.maxX+dx
						item.clip.minY, item.clip.maxY = item.clip.minY+dy, item.clip.maxY+dy
						item.clip.rounded.minX += dx
						item.clip.rounded.maxX += dx
						item.clip.rounded.minY += dy
						item.clip.rounded.maxY += dy
					}
					if item.texture != nil {
						c.BindTexture(item.texture)
					}
					state.drawers2D[item.kind](c, item, renderViewport2D{clipFromLayer: mgl32.Ortho2D(0, widthValue, heightValue, 0), active: true})
					view.stats.Submitted++
				}
				c.PopClipRect()
			}
			return nil
		})
		if err != nil {
			view.valid = false
			return true, err
		}
		view.valid = true
	}
	view.commitTiles()
	c.ResetProjectionMatrix()
	c.ResetViewMatrix()
	c.BindMaterial2D(nil)
	c.BindTexture(view.texture)
	textureMatrix := mgl32.Ident3()
	if c.Device().Driver().RendererInfo().RenderTargetBottomLeft {
		textureMatrix = mgl32.Translate2D(0, 1).Mul3(mgl32.Scale2D(1, -1))
	}
	identity := true
	for i := range view.tiles {
		identity = identity && view.tiles[i].slot == i
	}
	if identity {
		c.DrawTintedMatrices(mgl32.Scale3D(widthValue, heightValue, 1), textureMatrix, graphics.White, 1, [4][4]float32{})
	} else {
		for i := range view.tiles {
			r, source := view.tileRect(i), view.tileRect(view.tiles[i].slot)
			uv := textureMatrix.Mul3(mgl32.Translate2D(float32(source.Min.X)/widthValue, float32(source.Min.Y)/heightValue)).Mul3(mgl32.Scale2D(float32(source.Dx())/widthValue, float32(source.Dy())/heightValue))
			model := mgl32.Translate3D(float32(r.Min.X), float32(r.Min.Y), 0).Mul4(mgl32.Scale3D(float32(r.Dx()), float32(r.Dy()), 1))
			c.DrawTintedMatrices(model, uv, graphics.White, 1, [4][4]float32{})
		}
	}
	return true, nil
}

// A reusable open-addressed table avoids map bucket allocations during scroll.
func (view *compositor2D) reuseEntry(hash uint64) *compositeReuse2D {
	mask := uint64(len(view.reuse) - 1)
	for index := hash & mask; ; index = (index + 1) & mask {
		entry := &view.reuse[index]
		if !entry.used || entry.hash == hash {
			return entry
		}
	}
}

func (view *compositor2D) tileRect(index int) image.Rectangle {
	x, y := index%view.columns*compositeTileSize2D, index/view.columns*compositeTileSize2D
	return image.Rect(x, y, min(x+compositeTileSize2D, view.width), min(y+compositeTileSize2D, view.height))
}

func (view *compositor2D) commitTiles() {
	for i := range view.tiles {
		view.tiles[i].previous = view.tiles[i].hash
		view.tiles[i].dirty = false
	}
}

func (view *compositor2D) dispose() error {
	if err := view.releaseTarget(); err != nil {
		return err
	}
	// A disabled or retired compositor owns no reusable scene storage. Preserve
	// only the caller's frame accounting; resizing rebuilds the workspace.
	*view = compositor2D{stats: view.stats, seen: view.seen}
	return nil
}

func (view *compositor2D) releaseTarget() error {
	if view.target != nil {
		if err := view.target.Dispose(); err != nil {
			return err
		}
	}
	view.target, view.texture, view.valid, view.prepared = nil, nil, false, false
	view.tree = nil
	view.visiblePositions = view.visiblePositions[:0]
	return nil
}

func (item *renderItem2D) visibleIn(camera *ExtractedCamera) bool {
	return camera.matches2D(item.scene.ID, item.layers, item.ui, item.target)
}

func (camera *ExtractedCamera) matches2D(sceneID uint64, layers RenderLayers, ui bool, target ecs.Entity) bool {
	if camera.Scene.ID != 0 && sceneID != 0 && camera.Scene.ID != sceneID || !camera.RenderLayers.Intersects(layers) {
		return false
	}
	if !ui {
		return camera.Pipeline == CameraPipeline2D
	}
	if target == 0 {
		target = camera.defaultUI
	}
	return target == camera.Entity
}
