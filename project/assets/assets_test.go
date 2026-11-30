package assets

import (
	"bytes"
	"image"
	"image/color"
	stdpng "image/png"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/graphics"
	graphicspng "github.com/onix-engine/onix/graphics/codec/png"
	"github.com/onix-engine/onix/project"
	sceneapi "github.com/onix-engine/onix/scene"
)

func TestImageFeatureInstantiatesPNGSprite(t *testing.T) {
	var encoded bytes.Buffer
	pixels := image.NewRGBA(image.Rect(0, 0, 1, 1))
	pixels.SetRGBA(0, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	if err := stdpng.Encode(&encoded, pixels); err != nil {
		t.Fatal(err)
	}
	source := fstest.MapFS{"background/image.png": {Data: encoded.Bytes()}}
	type decoders = graphics.ImageDecoderSet[
		graphics.NoImageDecoder,
		graphics.NoImageDecoder,
		graphicspng.Decoder,
		graphics.NoImageDecoder,
		graphics.NoImageDecoder,
	]
	type feature = project.ImageFeature[decoders]
	resources, err := project.OpenModResources(source, &project.ModPlan{ID: "background"}, feature{})
	if err != nil {
		t.Fatal(err)
	}
	defer resources.Dispose()
	bundle, err := resources.ModContent(project.ModComponents{Sprite: &project.ModSpriteSpec{Texture: &project.TextureSpec{Image: "image.png"}}})
	if err != nil {
		t.Fatal(err)
	}
	sprite, ok := bundle.Value[sceneapi.Sprite2D]()
	if !ok || sprite.Texture == nil || sprite.Texture.Width != 1 {
		t.Fatal("missing PNG sprite texture")
	}
}
