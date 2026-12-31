package scene

import (
	"math"
	"slices"
	"sort"

	"github.com/onix-engine/onix/font"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	onixtext "github.com/onix-engine/onix/text"
)

type standaloneTextScratchTag struct{}

type standaloneTextScratch struct {
	layers []renderItem2D
	text   textPaint2D
}

// Drawing snapshots share immutable positioned glyphs and retain their atlas
// pages without copying document text, edit indices or layout invalidation state.
type textPaint2D struct {
	cache            *onixtext.GlyphCache
	glyphs           []textGlyph2D
	outlineGlyphs    []onixtext.GlyphRef
	rasterScale      float64
	Alpha            float32
	OutlineWidth     float32
	ShadowX, ShadowY float32
	LCD              bool
}

func (t *Text2D) paintSnapshot() textPaint2D {
	return textPaint2D{cache: t.cache, glyphs: t.glyphs, outlineGlyphs: t.outlineGlyphs,
		rasterScale: t.rasterScale, Alpha: t.Alpha, OutlineWidth: t.OutlineWidth,
		ShadowX: t.ShadowX, ShadowY: t.ShadowY, LCD: t.LCD}
}

func (t *Text2D) appendRenderItems(dst []renderItem2D, item renderItem2D, paint *textPaint2D) []renderItem2D {
	if t == nil || paint.cache == nil || len(paint.glyphs) == 0 {
		return dst
	}
	if t.InkOffsetY != 0 {
		item.transform = translateQuad2D(item.transform, 0, t.InkOffsetY)
	}
	if t.shadowEnabled() {
		base := item.transform
		item.transform = translateQuad2D(base, t.ShadowX, t.ShadowY)
		dst = paint.appendRuns(dst, &item, t.ShadowColor, nil, false)
		item.transform = base
	}
	if t.outlineEnabled() {
		item.outlined = true
		dst = paint.appendRuns(dst, &item, t.OutlineColor, nil, false)
		item.outlined = false
	}
	return paint.appendRuns(dst, &item, t.Color, t.Spans, true)
}

// All layers split at atlas boundaries. Only the fill follows color spans
// and can use LCD blending. Copy the complete item once per emitted run.
func (paint *textPaint2D) appendRuns(dst []renderItem2D, item *renderItem2D, color graphics.ColorRGBA, spans []TextSpan2D, fill bool) []renderItem2D {
	item.kind, item.content = renderItemTextLayer2D, paint
	item.depth = item.transform[14]
	// A scrolled editor retains spans for the whole document but shapes only
	// the visible glyph band. Seek to that band before the linear color walk.
	if len(spans) != 0 && len(paint.glyphs) != 0 {
		first := int(paint.glyphs[0].byteIndex)
		if spans[0].End <= first {
			spans = spans[sort.Search(len(spans), func(i int) bool { return spans[i].End > first }):]
		}
		if len(spans) >= 16 && cap(dst) == len(dst) {
			last := int(paint.glyphs[len(paint.glyphs)-1].byteIndex)
			// A full layout can have many spans that coalesce into one run.
			// Bound speculative storage and let append handle larger batches.
			limit := min(len(spans), len(paint.glyphs), 1024)
			count := sort.Search(limit, func(i int) bool { return spans[i].Start > last })
			dst = slices.Grow(dst, count)
		}
	}
	atlasAt := func(index int) int32 {
		if item.outlined {
			return paint.outlineGlyphs[index].Glyph().Atlas
		}
		return paint.glyphs[index].raster.Glyph().Atlas
	}
	colorAt := func(index int) graphics.ColorRGBA {
		offset := int(paint.glyphs[index].byteIndex)
		for len(spans) != 0 && spans[0].End <= offset {
			spans = spans[1:]
		}
		if len(spans) != 0 && spans[0].Start <= offset {
			return spans[0].Color
		}
		return color
	}
	for start := 0; start < len(paint.glyphs); {
		atlas := atlasAt(start)
		item.color = colorAt(start)
		styled := len(spans) != 0
		end := start + 1
		for end < len(paint.glyphs) && atlasAt(end) == atlas && (!styled || colorAt(end) == item.color) {
			end++
		}
		if item.color.A > 0 {
			if texture, ok := paint.cache.Atlas(atlas); ok && texture != nil {
				item.material = textureMaterialKey(texture, nil)
				item.texture = texture
				item.glyphStart, item.glyphEnd = uint32(start), uint32(end)
				item.lcdText = fill && !paint.glyphs[start].raster.Glyph().RGBA()
				item.sequence = uint32(len(dst))
				dst = append(dst, *item)
			}
		}
		start = end
	}
	return dst
}

// A quarter turn still maps glyph axes to pixel axes. The sign of the
// returned scale gives the direction. Allow for float32 cosine error.
func sidewaysTextZoom(m *mgl32.Mat4) float32 {
	if m[1] != 0 && m[4] == -m[1] && max(absFloat32(m[0]), absFloat32(m[5])) <= 1e-6*absFloat32(m[1]) {
		return m[1]
	}
	return 0
}

func (item *renderItem2D) drawText(c *graphics.Canvas2D) {
	paint := item.snapshot[textPaint2D]()
	width, height := c.Size()
	paintTransform := item.transform
	tx, ty := paintTransform[12], paintTransform[13]
	screen := item.ui && !item.outlined && c.ProjectionMatrix() == mgl32.Ortho2D(0, width, height, 0) && c.ViewMatrix() == mgl32.Ident4()
	horizontal := paintTransform[0] == 1 && paintTransform[5] == 1 && paintTransform[1] == 0 && paintTransform[4] == 0
	zoom := sidewaysTextZoom(&paintTransform)
	aligned := screen && (horizontal || zoom != 0)
	if screen && zoom != 0 {
		// Express the screen translation in glyph coordinates so the same
		// baseline snapping and grayscale phases apply before rotation.
		tx, ty = ty/zoom, -tx/zoom
		paintTransform[0], paintTransform[5] = 0, 0
	}
	lcd := aligned && horizontal && c.BlendState() == render.PremultipliedAlphaBlend && item.lcdText && paint.LCD && item.color.A > 0 && paint.Alpha == 1
	if lcd {
		blend := render.LCDTextBlend
		blend.Constant = render.Color{R: item.color.R, G: item.color.G, B: item.color.B}
		c.SetBlendState(blend)
	}
	scale := float32(normalizeTextRasterScale(paint.rasterScale))
	red, green, blue := uint8(math.Round(float64(item.color.R)*255)), uint8(math.Round(float64(item.color.G)*255)), uint8(math.Round(float64(item.color.B)*255))
	lcdColor, grayColor := font.LCDColorFromRGB(red, green, blue), font.GrayColorFromRGB(red, green, blue)
	for index := item.glyphStart; index < item.glyphEnd; index++ {
		glyph := &paint.glyphs[index]
		base := glyph.raster.Glyph()
		source := base
		if item.outlined {
			source = paint.outlineGlyphs[index].Glyph()
		}
		if !source.Visible() {
			continue
		}
		// Placement is stored in logical units while the atlas bitmap is stored at
		// the raster scale, so both offsets are shared through that divisor.
		baseOffsetX, baseOffsetY := base.OffsetX/scale, base.OffsetY/scale
		x := glyph.x + source.OffsetX/scale - baseOffsetX
		y := glyph.y + source.OffsetY/scale - baseOffsetY
		raster := source
		texture := item.texture
		if aligned {
			originX := (tx + glyph.x - baseOffsetX) * scale
			originY := (ty + glyph.y - baseOffsetY) * scale
			quarter := int(math.Floor(float64(originX)*4 + 0.5))
			if lcd {
				raster = paint.cache.GlyphLCDColorAt(base.Rune, uint8(quarter&3), lcdColor)
			} else {
				raster = paint.cache.GlyphGrayAt(base.Rune, uint8(quarter&3), 0, grayColor)
			}
			if atlas, ok := paint.cache.Atlas(raster.Atlas); ok {
				texture = atlas
			}
			c.BindTexture(texture)
			x = (float32(quarter>>2)+raster.OffsetX)/scale - tx
			y = (float32(math.Floor(float64(originY)+0.5))+raster.OffsetY)/scale - ty
		}
		if lcd || raster.RGBA() {
			coverageColor := graphics.White
			coverageColor.A = item.color.A
			paint.drawGlyph(c, raster, paintTransform, x, y, texture, coverageColor, item.clip)
		} else {
			paint.drawGlyph(c, raster, paintTransform, x, y, texture, item.color, item.clip)
		}
	}
	// Submit layout and subpixel glyphs together before a blend change can flush the batch.
	c.RecordError(paint.cache.FlushUploads())
	if lcd {
		c.SetBlendState(render.PremultipliedAlphaBlend)
	}
	if aligned {
		c.BindTexture(item.texture)
	}
}

func drawStandaloneTextLayers(c *graphics.Canvas2D, layers []renderItem2D) {
	material := renderMaterialKey{}
	materialSet := false
	for i := range layers {
		if !materialSet || material != layers[i].material {
			material = layers[i].material
			materialSet = true
			c.BindTexture(layers[i].texture)
		}
		layers[i].drawText(c)
	}
}
