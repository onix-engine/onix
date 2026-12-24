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
	driver := c.Device().Driver()
	width, height := c.Size()
	if driver == nil || width <= 0 || height <= 0 {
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
	viewport := driver.Viewport()
	bounds := item.paint.boundsRect(item, mgl32.Vec2{float32(viewport.Width) / width, float32(viewport.Height) / height})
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
	backdrop    bool // LCD coverage needs the actual destination color.
	cacheable   bool
	fringe      float32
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
	fringe := float32(1)
	var opaque, backdrop bool
	if item.kind == renderItemTextLayer2D {
		text := item.snapshot[textPaint2D]()
		if text == nil {
			return paintItem2D{}
		}
		backdrop = text.LCD && item.lcdText && text.Alpha == 1
		scale := float32(normalizeTextRasterScale(text.rasterScale))
		fringe = float32(math.Ceil(float64(max(1, 1/scale))))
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
			a, b, d, e, _ := boundsFromBase2D(translateQuad2D(item.transform, x, y), float32(source.Width)/scale, float32(source.Height)/scale)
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
		// Pixel coverage and clip depend on the current translation.
		opaque = item.kind == renderItemShape2D && shape.Kind == render.ShapeRoundedRect &&
			shape.Radius == 0 && shape.BorderWidth == 0 && shape.Fill.A == 1 && sprite.Alpha == 1 &&
			matrix[1] == 0 && matrix[4] == 0 && matrix[3] == 0 && matrix[7] == 0 && matrix[15] == 1
	}
	// Quarter-pixel text rasterization can extend one pixel past base glyph
	// metrics. Keep a conservative fringe around every primitive.
	if !finitePaintBounds2D(minX, minY, maxX, maxY) {
		return paintItem2D{}
	}
	return paintItem2D{contentHash: hash, rawBounds: [4]float32{minX, minY, maxX, maxY}, isOpaque: opaque, backdrop: backdrop, cacheable: true, fringe: fringe}
}

// Geometry-only updates reuse the content fingerprint and glyph geometry.
func (paint paintItem2D) boundsRect(item *renderItem2D, scale mgl32.Vec2) image.Rectangle {
	b := paint.rawBounds
	fx, fy := max(1, paint.fringe*scale[0]), max(1, paint.fringe*scale[1])
	x0, y0, x1, y1 := b[0]*scale[0]-fx, b[1]*scale[1]-fy, b[2]*scale[0]+fx, b[3]*scale[1]+fy
	if item.clip.valid {
		x0, y0 = max(x0, item.clip.minX*scale[0]), max(y0, item.clip.minY*scale[1])
		x1, y1 = min(x1, item.clip.maxX*scale[0]), min(y1, item.clip.maxY*scale[1])
	}
	return image.Rectangle{
		Min: image.Pt(int(math.Floor(float64(x0))), int(math.Floor(float64(y0)))),
		Max: image.Pt(int(math.Ceil(float64(x1))), int(math.Ceil(float64(y1)))),
	}
}

func (paint paintItem2D) opaqueRect(item *renderItem2D, scale mgl32.Vec2) image.Rectangle {
	if !paint.isOpaque || item.clip.hasRounded {
		return image.Rectangle{}
	}
	b := paint.rawBounds
	if item.clip.valid {
		b[0], b[1] = max(b[0], item.clip.minX), max(b[1], item.clip.minY)
		b[2], b[3] = min(b[2], item.clip.maxX), min(b[3], item.clip.maxY)
	}
	// Keep inverted limits empty when no complete pixel fits inside.
	return image.Rectangle{
		Min: image.Pt(int(math.Ceil(float64(b[0]*scale[0]))), int(math.Ceil(float64(b[1]*scale[1])))),
		Max: image.Pt(int(math.Floor(float64(b[2]*scale[0]))), int(math.Floor(float64(b[3]*scale[1])))),
	}
}

func (view *compositor2D) tileHash(item *renderItem2D, rect image.Rectangle) uint64 {
	paint := item.paint
	if view.fixed {
		// A slot never moves on fractional grids. Keep all clip coordinates
		// in the hash without rounding the physical edges to logical units.
		rect.Min = image.Point{}
	}
	hash := xxh64.Words(paint.contentHash, floatPair2D(item.transform[12]-float32(rect.Min.X), item.transform[13]-float32(rect.Min.Y)))
	if item.clip.valid {
		clip := item.clip
		if !view.fixed {
			// Only the clip that intersects this tile affects its pixels.
			clip.minX, clip.minY = max(clip.minX, float32(rect.Min.X))-float32(rect.Min.X), max(clip.minY, float32(rect.Min.Y))-float32(rect.Min.Y)
			clip.maxX, clip.maxY = min(clip.maxX, float32(rect.Max.X))-float32(rect.Min.X), min(clip.maxY, float32(rect.Max.Y))-float32(rect.Min.Y)
		}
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
	bounds  image.Rectangle // Last physical bounds in this camera, before any pending damage.
	visible uint32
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
	layer, scroll     renderBatch2D
	scrollOffset      image.Point
	scissor           render.Rect
	scale             mgl32.Vec2
	fixed             bool
	prepared          bool
	valid             bool
	spatial           bool
	scrollDerivatives bool
	skipFrames        uint8
}

// One target per camera: opaque tiles, or a contiguous layer in painter order.
func (view *compositor2D) draw(c *graphics.Canvas2D, world *ecs.World, state *RenderWorld, camera ExtractedCamera, tree *renderTree2D, budget int64) (bool, error) {
	generation := tree.generation
	widthValue, heightValue := c.Size()
	viewport := c.Device().Driver().Viewport()
	width, height := int(viewport.Width), int(viewport.Height)
	scale := mgl32.Vec2{float32(width) / widthValue, float32(height) / heightValue}
	bytes := int64(width) * int64(height) * 4
	view.stats = CompositeStatistics2D{}
	if c.BlendState() != render.PremultipliedAlphaBlend || width <= 0 || height <= 0 || budget <= 0 || bytes > budget && tree.scroll.end == 0 {
		view.stats.Direct = true
		return false, view.dispose()
	}
	if _, ok := c.Device().Driver().(render.RenderTargetDriver); !ok {
		view.stats.Direct = true
		return false, nil
	}
	step := compositeTileSize2D * c.RasterScale()
	fixed := scale != (mgl32.Vec2{1, 1}) || step != math.Trunc(step)
	resized := view.width != width || view.height != height || view.device != c.Device() || view.scale != scale || view.fixed != fixed
	if resized {
		if err := view.dispose(); err != nil {
			return true, err
		}
		view.width, view.height, view.device = width, height, c.Device()
		view.scale, view.fixed = scale, fixed
	}
	cameraKey := xxh64.Words(uint64(camera.Entity), uint64(camera.defaultUI), camera.Scene.ID, camera.Scene.Order,
		uint64(camera.Pipeline), xxh64.Bool(state.opaqueBackground2D),
		xxh64.Bool(camera.Scene.Overlay), xxh64.Bool(camera.RenderLayers.empty), xxh64.Words(camera.RenderLayers.blocks...))
	sameCamera := view.tree == tree && view.cameraKey == cameraKey
	sameRouting := sameCamera && view.routingRevision == tree.routingRevision
	if !sameRouting {
		view.routingRevision = tree.routingRevision
		view.tree, view.cameraKey = tree, cameraKey
		previous := view.layer
		view.scroll, view.scrollOffset = renderBatch2D{}, image.Point{}
		view.layer = view.selectLayer(&camera, state.opaqueBackground2D)
		if previous.end != 0 || view.layer.end != 0 || !view.prepared {
			view.prepared, view.valid, view.skipFrames = false, false, 0
		}
	}
	if len(view.visiblePositions) == 0 {
		c.BindMaterial2D(nil)
		return true, view.releaseTarget()
	}
	if view.layer.start < 0 {
		view.stats.Direct = true
		return false, view.releaseTarget()
	}
	if tree.scroll.end != 0 {
		if drawn, err := view.drawScroll(c, world, budget); drawn || err != nil {
			return drawn, err
		}
		tree.finishScroll()
	}
	if bytes > budget {
		view.stats.Direct = true
		return false, view.dispose()
	}
	if view.scroll.end != 0 {
		view.scroll, view.scrollOffset, view.valid = renderBatch2D{}, image.Point{}, false
		sameCamera = false
	}
	if view.layer.end != 0 {
		return true, view.drawLayer(c, world)
	}
	if view.tiles == nil {
		view.columns = (width + compositeTileSize2D - 1) / compositeTileSize2D
		view.tiles = make([]compositeTile2D, view.columns*((height+compositeTileSize2D-1)/compositeTileSize2D))
		capacity := 1
		for !fixed && capacity < len(view.tiles)*4 {
			capacity *= 2
		}
		view.reuse = make([]compositeReuse2D, capacity)
		view.usedSlots = make([]bool, len(view.tiles))
	}
	clearChanged := view.clear != camera.Camera.ClearColor
	view.clear = camera.Camera.ClearColor
	sameView := sameCamera && !clearChanged
	dense := tree.stats.PropertiesUpdated > max(16, len(tree.items)/8)
	if view.skipFrames > 0 && dense && sameView && sameRouting && generation != view.generation {
		view.skipFrames--
		view.prepared = false
		view.stats = CompositeStatistics2D{Tiles: len(view.tiles), CacheBytes: bytes, Direct: true}
		return false, nil
	}
	view.skipFrames = 0
	prepared := view.prepared && sameView
	if !prepared || view.generation != generation {
		clear(view.reuse)
		// After a direct frame the hashes still predict whether rebuilding
		// the cache would pay off. Only a valid target can supply pixels.
		if view.target != nil && !clearChanged && !view.fixed {
			for i := range view.tiles {
				tile := &view.tiles[i]
				entry := view.reuseEntry(tile.previous)
				*entry = compositeReuse2D{hash: tile.previous, slot: tile.slot, used: true}
			}
		}
		if prepared && view.spatial && view.generation+1 == generation && tree.hasDamageJournal() && len(view.coverage) == len(tree.items) {
			if !view.updateDamage(tree, camera, tree.damage) {
				view.stats.Direct = true
				return false, view.releaseTarget()
			}
		} else {
			view.stats.PreparedTiles = len(view.tiles)
			view.occluded = 0
			// Dense scrolling uses sequential preparation without maintaining a
			// spatial index that will be replaced again on the next frame.
			spatial := !dense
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
			positions := view.visiblePositions
			// One reverse traversal builds spatial bins and rejects occluded parts.
			for i := len(positions) - 1; i >= 0; i-- {
				view.stats.PreparedItems++
				part := renderPart2D(positions[i])
				item := tree.itemForPart(part)
				paint := item.paint
				if paint == nil || !paint.cacheable {
					view.stats.Direct = true
					return false, view.releaseTarget()
				}
				bounds := paint.boundsRect(item, scale).Intersect(screen)
				if bounds.Empty() {
					continue
				}
				if spatial {
					view.coverage[part].bounds = bounds
				}
				opaque := paint.opaqueRect(item, scale)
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
						tile.hash = paintMix2D(tile.hash, view.tileHash(item, view.tileRect(index)))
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
	}
	view.stats.Tiles, view.stats.CacheBytes, view.stats.Occluded = len(view.tiles), bytes, view.occluded
	if !view.spatial {
		view.coverage = view.coverage[:0]
	}
	view.coverage = view.coverageRetention.Trim(view.coverage, 64)
	clear(view.usedSlots)
	dirty, misses := 0, 0
	indexCapacity, indexCount := 0, 0
	for i := range view.tiles {
		tile := &view.tiles[i]
		indexCapacity += cap(tile.candidates)
		indexCount += len(tile.candidates)
		tile.dirty = !view.valid
		if tile.hash != tile.previous || clearChanged {
			if entry := view.reuseEntry(tile.hash); !entry.used {
				tile.dirty = true
				misses++
			} else if view.valid {
				tile.slot = entry.slot
				view.stats.ReusedTiles++
			}
		}
		if tile.dirty {
			dirty++
		} else {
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
	// Full-screen animation avoids the extra render target pass and bandwidth.
	if sameView && (view.valid || dense) && misses*2 > len(view.tiles) {
		// Two consecutive misses let dense motion bypass tile preparation.
		// Retry when motion settles or after eight frames.
		if dense && prepared && !view.valid {
			view.skipFrames = 8
		}
		view.stats.ReusedTiles = 0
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
		if err := view.ensureTarget(width, height); err != nil {
			return true, err
		}
		full := !view.valid || dirty == len(view.tiles)
		err := c.DrawToSize(view.target, render.RenderTargetClear{ClearColor: full, Color: render.Color(view.clear)}, widthValue, heightValue, func() error {
			c.ResetProjectionMatrix()
			c.ResetViewMatrix()
			c.BindMaterial2D(nil)
			viewport := renderViewport2DForSpace(c, world, true)
			for i := range view.tiles {
				tile := &view.tiles[i]
				if !tile.dirty {
					continue
				}
				r := view.tileRect(tile.slot)
				logical := view.tileRect(i)
				dx, dy := float32(r.Min.X-logical.Min.X), float32(r.Min.Y-logical.Min.Y)
				view.stats.RasterPixels += r.Dx() * r.Dy()
				// Scissor in physical pixels. Round-tripping the edges through
				// logical coordinates can overwrite a neighbouring tile.
				view.scissor = render.Rect{X: int32(r.Min.X), Y: int32(r.Min.Y), Width: int32(r.Dx()), Height: int32(r.Dy())}
				c.Device().Driver().SetScissor(&view.scissor)
				if !full {
					// Opaque output lets an ordinary opaque quad reset precisely the
					// dirty pixels, including pixels uncovered by removals or moves.
					model := view.rectModel(r)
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
					state.drawers2D[item.kind](c, item, viewport)
					view.stats.Submitted++
				}
				c.DrawFrame()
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
	textureMatrix := view.bind(c)
	identity := true
	for i := range view.tiles {
		identity = identity && view.tiles[i].slot == i
	}
	if identity {
		c.DrawTintedMatrices(mgl32.Scale3D(widthValue, heightValue, 1), textureMatrix, graphics.White, 1, [4][4]float32{})
	} else {
		for i := range view.tiles {
			r, source := view.tileRect(i), view.tileRect(view.tiles[i].slot)
			view.drawCachedRect(c, textureMatrix, r, source.Min, widthValue, heightValue, [4][4]float32{})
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

func (view *compositor2D) rectModel(r image.Rectangle) mgl32.Mat4 {
	sx, sy := view.scale[0], view.scale[1]
	return mgl32.Mat4{
		0: float32(r.Dx()) / sx, 5: float32(r.Dy()) / sy, 10: 1,
		12: float32(r.Min.X) / sx, 13: float32(r.Min.Y) / sy, 15: 1,
	}
}

func (view *compositor2D) drawCachedRect(c *graphics.Canvas2D, uv mgl32.Mat3, dst image.Rectangle, src image.Point, w, h float32, custom [4][4]float32) {
	uv = subTexture2D(uv, float32(src.X)/w, float32(src.Y)/h, float32(dst.Dx())/w, float32(dst.Dy())/h)
	c.DrawTintedMatrices(view.rectModel(dst), uv, graphics.White, 1, custom)
}

func (view *compositor2D) bind(c *graphics.Canvas2D) mgl32.Mat3 {
	c.ResetProjectionMatrix()
	c.ResetViewMatrix()
	c.BindMaterial2D(nil)
	c.BindTexture(view.texture)
	textureMatrix := mgl32.Ident3()
	if c.Device().Driver().RendererInfo().RenderTargetBottomLeft {
		textureMatrix[4], textureMatrix[7] = -1, 1
	}
	return textureMatrix
}

func (view *compositor2D) ensureTarget(width, height int) error {
	if view.target != nil {
		w, h := view.target.Size()
		if w == width && h == height {
			return nil
		}
		if err := view.target.Dispose(); err != nil {
			return err
		}
	}
	var err error
	view.target, err = render.NewRenderTarget(render.RenderTargetDescriptor{SingleSample: true, Width: width, Height: height})
	if err != nil {
		return err
	}
	view.texture, err = graphics.CreateTextureFromRenderTarget(view.target)
	return err
}
