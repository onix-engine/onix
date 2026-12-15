package editor

import (
	"bytes"
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/ontex"
	"github.com/onix-engine/onix/internal/texcompress"
	"github.com/onix-engine/onix/render"
)

func TestPackEmbeddedASTCProfiles(t *testing.T) {
	const width, height = 31, 19
	data := textureSourcePNG(t, width, height)
	source, err := decodeTextureSource(data, "image.png")
	if err != nil {
		t.Fatal(err)
	}
	var linear []byte
	for _, format := range []render.TextureFormat{render.TextureFormatASTC4x4, render.TextureFormatASTC4x4SRGB} {
		packed, err := packEmbeddedTextureSource(data, "image/png", TextureTargetASTC, graphics.TextureOptions{SRGB: format.SRGB()})
		if err != nil {
			t.Fatal(err)
		}
		image, err := ontex.Unmarshal(packed)
		if err != nil {
			t.Fatal(err)
		}
		want, levels, err := texcompress.EncodeChain(format, source.Pix, width, height)
		if err != nil {
			t.Fatal(err)
		}
		if image.Format != format || image.Levels != levels || !bytes.Equal(image.Data, want) {
			t.Fatalf("packed %s mip chain differs from encoder output", format.Name())
		}
		if format.SRGB() && bytes.Equal(image.Data, linear) {
			t.Fatal("expected distinct linear and sRGB mip data")
		}
		linear = image.Data
	}
}

func TestTextureTargetForBuildPlatform(t *testing.T) {
	for _, testCase := range []struct {
		platform BuildPlatform
		want     TextureTarget
	}{
		{BuildPlatformWindows, TextureTargetBC},
		{BuildPlatformLinux, TextureTargetBC},
		{BuildPlatformMacOS, TextureTargetBC},
		{BuildPlatformAndroid, TextureTargetASTC},
		{BuildPlatformIOS, TextureTargetASTC},
		{BuildPlatformHarmonyOS, TextureTargetASTC},
		{BuildPlatformWeb, TextureTargetWeb},
		{BuildPlatformWeChat, TextureTargetASTC},
	} {
		if got := textureTargetForBuildPlatform(testCase.platform); got != testCase.want {
			t.Errorf("texture target for %s = %s, want %s", testCase.platform, got, testCase.want)
		}
	}
}

func TestWebTexturePackageVariants(t *testing.T) {
	data := textureSourcePNG(t, 7, 5)
	ordinary, err := packTextureSource(data, "image.png", TextureTargetWeb, true)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := packEmbeddedTextureSource(data, "image/png", TextureTargetWeb, graphics.TextureOptions{SRGB: true})
	if err != nil || !bytes.Equal(ordinary, embedded) {
		t.Fatalf("embedded variants differ: %v", err)
	}
	image, err := ontex.Unmarshal(embedded)
	if err != nil || !image.HasASTCVariant || image.Format != render.TextureFormatBC1SRGB || image.Levels != 3 {
		t.Fatalf("invalid variants: %v, %v", image, err)
	}
	if _, err := ontex.Unmarshal(embedded[:len(embedded)-1]); err == nil {
		t.Fatal("accepted truncated alternate mip chain")
	}
}
