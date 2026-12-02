package graphics

import (
	"image"
	"image/color"
	"slices"
	"testing"
)

func TestStraightRGBAKeepsStraightAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})

	dst := StraightRGBA8(src)
	got := dst.Pix[:4]
	if got[0] != 200 || got[1] != 100 || got[2] != 50 || got[3] != 128 {
		t.Fatalf("unexpected straight RGBA pixel: %v", got)
	}
}

func TestDecodedTexturePremultipliesAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	src.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 0})

	texture := decodedTexture(src, TextureOptions{PremultiplyAlpha: true, Usage: ResourceUsageCPU})
	defer texture.Dispose()
	if got, want := texture.pix, []byte{100, 50, 25, 128, 0, 0, 0, 0}; !slices.Equal(got, want) {
		t.Fatalf("premultiplied pixels = %v, want %v", got, want)
	}
	if !texture.PremultipliedAlpha() {
		t.Fatal("texture lost its premultiplied-alpha metadata")
	}
}

func TestDecodedRGBAHandlesNonZeroBounds(t *testing.T) {
	src := image.NewNRGBA(image.Rect(5, 7, 7, 8))
	src.SetNRGBA(5, 7, color.NRGBA{R: 10, G: 20, B: 30, A: 40})
	src.SetNRGBA(6, 7, color.NRGBA{R: 50, G: 60, B: 70, A: 80})

	dst := decodedRGBA(src, false)
	if got, want := dst.Bounds(), image.Rect(0, 0, 2, 1); got != want {
		t.Fatalf("bounds = %v, want %v", got, want)
	}
	if got, want := dst.Pix, []byte{10, 20, 30, 40, 50, 60, 70, 80}; !slices.Equal(got, want) {
		t.Fatalf("pixels = %v, want %v", got, want)
	}
}

func TestDecodedGray16SubImage(t *testing.T) {
	parent := image.NewGray16(image.Rect(0, 0, 4, 4))
	src := parent.SubImage(image.Rect(1, 1, 3, 3)).(*image.Gray16)
	src.SetGray16(1, 1, color.Gray16{Y: 0x00ff})
	src.SetGray16(2, 1, color.Gray16{Y: 0x1201})
	src.SetGray16(1, 2, color.Gray16{Y: 0x80fe})
	src.SetGray16(2, 2, color.Gray16{Y: 0xff00})
	want := []byte{0, 0, 0, 255, 0x12, 0x12, 0x12, 255, 0x80, 0x80, 0x80, 255, 255, 255, 255, 255}
	if got := StraightRGBA8(src).Pix; !slices.Equal(got, want) {
		t.Fatalf("straight pixels = %v, want %v", got, want)
	}
	texture := TextureFromOwnedDecodedImage(src, TextureOptions{Usage: ResourceUsageCPU, PremultiplyAlpha: true})
	defer texture.Dispose()
	if !slices.Equal(texture.pix, want) {
		t.Fatalf("premultiplied pixels = %v, want %v", texture.pix, want)
	}
}

func TestOwnedImagePixelsAreTransferredToTexture(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 2, 1))
	texture := createTextureByOwnedImageWithUsage(im, false, ResourceUsageCPU)
	defer texture.Dispose()

	if &texture.pix[0] != &im.Pix[0] {
		t.Fatal("owned image pixels were copied")
	}
}

func TestOwnedDecodedImageReusesTightlyPackedPixels(t *testing.T) {
	for _, source := range []image.Image{
		image.NewRGBA(image.Rect(0, 0, 2, 1)),
		image.NewNRGBA(image.Rect(0, 0, 2, 1)),
	} {
		texture := TextureFromOwnedDecodedImage(source, TextureOptions{Usage: ResourceUsageCPU})
		var pixels []byte
		switch image := source.(type) {
		case *image.RGBA:
			pixels = image.Pix
		case *image.NRGBA:
			pixels = image.Pix
		}
		if &texture.pix[0] != &pixels[0] {
			t.Fatalf("decoded %T pixels were copied", source)
		}
		_ = texture.Dispose()
	}
}

func TestOwnedNRGBAPixelsAreTransferredWithoutChangingStraightAlpha(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	im.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	texture := TextureFromOwnedNRGBA(im, TextureOptions{Usage: ResourceUsageCPU})
	defer texture.Dispose()

	if &texture.pix[0] != &im.Pix[0] {
		t.Fatal("owned NRGBA image pixels were copied")
	}
	if got, want := texture.pix, []byte{200, 100, 50, 128}; !slices.Equal(got, want) {
		t.Fatalf("straight pixels = %v, want %v", got, want)
	}
	if texture.PremultipliedAlpha() {
		t.Fatal("straight texture marked as premultiplied")
	}
}

func TestOwnedNRGBAPixelsPremultiplyInPlace(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	im.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	texture := TextureFromOwnedNRGBA(im, TextureOptions{PremultiplyAlpha: true, Usage: ResourceUsageCPU})
	defer texture.Dispose()

	if got, want := texture.pix, []byte{100, 50, 25, 128}; !slices.Equal(got, want) {
		t.Fatalf("premultiplied pixels = %v, want %v", got, want)
	}
	if !texture.PremultipliedAlpha() {
		t.Fatal("premultiplied texture lost metadata")
	}
}

func TestOwnedRGBAPixelsBecomeStraightAlphaWhenRequested(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 3, 1))
	im.SetRGBA(0, 0, color.RGBA{R: 100, G: 50, B: 25, A: 128})
	im.SetRGBA(1, 0, color.RGBA{R: 5, G: 127, B: 250, A: 255})
	im.SetRGBA(2, 0, color.RGBA{R: 20, A: 0})
	texture := TextureFromOwnedImage(im, TextureOptions{Usage: ResourceUsageCPU})
	defer texture.Dispose()

	if got, want := texture.pix, []byte{199, 100, 50, 128, 5, 127, 250, 255, 0, 0, 0, 0}; !slices.Equal(got, want) {
		t.Fatalf("straight pixels = %v, want %v", got, want)
	}
	if texture.PremultipliedAlpha() {
		t.Fatal("straight texture marked as premultiplied")
	}
}
