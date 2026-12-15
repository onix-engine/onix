package editor

import (
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/ontex"
)

func TestEditorImageDecoderLoadsSVG(t *testing.T) {
	texture, err := (editorImageDecoder{}).DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><path d="M0 0h16v16H0z" fill="red"/></svg>`), "resources/icon.svg", graphics.TextureOptions{Usage: graphics.ResourceUsageCPU})
	if err != nil {
		t.Fatalf("decode SVG: %v", err)
	}
	defer texture.Dispose()
	if texture.Width != 16 || texture.Height != 16 || !texture.Valid() {
		t.Fatalf("SVG texture = %#v", texture)
	}
}

func TestEditorImageDecoderPrefersPackagedTextureToSVG(t *testing.T) {
	data, err := ontex.Encode(make([]byte, 4*4*4), 4, 4, ontex.EncodeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	texture, err := (editorImageDecoder{}).DecodeImage(data, "icon.SVG", graphics.TextureOptions{})
	if err != nil || !texture.Format().Compressed() {
		t.Fatalf("expected packaged texture under SVG name, got %v", err)
	}
	defer texture.Dispose()
}
