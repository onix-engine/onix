package scene

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
)

// QueueMaterial2DUploads uses the same registered generic material readers as
// rendering, including the entity's shader override.
func QueueMaterial2DUploads(queue *graphics.UploadQueue, world *ecs.World, entity ecs.Entity) {
	queue.AddMaterial2DShader(material2DForEntity(world, entity).Shader)
}

type textLayout2D struct {
	measure func(*Text2D) (float32, float32, bool)
	prepare func(*Text2D) bool
}

// RegisterTextLayout2D enables intrinsic sizing and glyph preparation for
// headless hosts.
// Install before the first UI transform pass. Text renderers register it too.
func RegisterTextLayout2D(world *ecs.World) {
	if world.GetResourceRef[textLayout2D]() == nil {
		world.InsertResource(textLayout2D{measure: MeasureText2D, prepare: PrepareText2D})
	}
}

// PrepareEntityText2D warms the entity's glyphs on the owning thread before
// module uploads are collected. The renderer can also be installed explicitly.
func PrepareEntityText2D(world *ecs.World, entity ecs.Entity) error {
	layout, ok := world.GetResource[textLayout2D]()
	if !ok {
		return nil
	}
	text := world.GetRef[Text2D](entity)
	if text == nil || text.Font == nil {
		return nil
	}
	if !text.layoutCurrent() || !text.glyphsCurrent() {
		text = world.MustMut[Text2D](entity)
		if !layout.prepare(text) {
			return nil
		}
	}
	// Populate the CPU shadow before the queue can upload the atlas.
	return text.cache.FlushUploads()
}

// PrepareText2D shapes and rasterizes the current glyph window without uploading
// its atlas. Call on the owning loop thread after layout has settled.
func PrepareText2D(text *Text2D) bool {
	return text != nil && text.Font != nil && text.ensureLayout()
}

// QueueUploads adds resources referenced by CPU-side text layout. Layout and
// rasterization stay on the owning loop thread; the queue budgets first upload.
func (t *Text2D) QueueUploads(queue *graphics.UploadQueue) {
	if t == nil || t.cache == nil {
		return
	}
	for _, glyph := range t.glyphs {
		if texture, ok := t.cache.Atlas(glyph.raster.Glyph().Atlas); ok {
			queue.AddTexture(texture)
		}
	}
	for _, glyph := range t.outlineGlyphs {
		if texture, ok := t.cache.Atlas(glyph.Glyph().Atlas); ok {
			queue.AddTexture(texture)
		}
	}
}
