package codec

import (
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/onix-engine/onix/graphics"
)

func TestRasterDecoderExtensions(t *testing.T) {
	var jpg, pngData, gifData bytes.Buffer
	source := image.NewRGBA(image.Rect(0, 0, 3, 2))
	if err := jpeg.Encode(&jpg, source, nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&pngData, source); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gifData, source, nil); err != nil {
		t.Fatal(err)
	}
	decoder := RasterDecoder{}
	options := graphics.TextureOptions{Usage: graphics.ResourceUsageCPU, Mipmap: true}
	for name, data := range map[string][]byte{"a.jpg": jpg.Bytes(), "a.JPEG": jpg.Bytes(), "dir/a.PNG": pngData.Bytes(), "a.gif": gifData.Bytes()} {
		texture, err := decoder.DecodeImage(data, name, options)
		if err != nil || !texture.Valid() || texture.Width != 3 || texture.Height != 2 || !texture.Mipmapped() {
			t.Fatalf("decode %q: texture=%v error=%v", name, texture, err)
		}
		texture.Dispose()
	}
	if texture, err := decoder.DecodeImage(jpg.Bytes(), "unknown.bin", options); texture != nil || err == nil {
		t.Fatal("accepted an unsupported extension")
	}
}
