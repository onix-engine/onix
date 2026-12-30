package launchimage

import (
	"bytes"
	"image"
	"testing"
)

func TestLaunchLogoRuns(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 256, 2))
	// A run longer than 256 spans two rows. Preserve the translucent edge.
	copy(img.Pix[len(img.Pix)-4:], []byte{7, 35, 55, 90})
	packed := Pack(img, 19)
	if len(packed) != 19 || Pack(img, 18) != "" {
		t.Fatalf("expected three runs within the size limit, got %d bytes", len(packed))
	}
	got, err := Unpack(packed)
	if err != nil || got.Rect != img.Rect || !bytes.Equal(got.Pix, img.Pix) {
		t.Fatal("logo pixels changed", err)
	}
	for _, invalid := range []string{"", packed[:10], packed[:14], packed + packed[4:9], "\xff\xff" + packed[2:]} {
		if _, err := Unpack(invalid); err == nil {
			t.Fatal("invalid dimensions, truncated or overflowing run accepted")
		}
	}
}

func TestLaunchLogoRejectsInvalidPixels(t *testing.T) {
	for _, img := range []*image.RGBA{
		nil, {}, image.NewRGBA(image.Rect(0, 0, MaxSide+1, 1)),
		{Rect: image.Rect(0, 0, 2, 1), Stride: 8, Pix: make([]byte, 7)},
		{Rect: image.Rect(0, 0, 2, 1), Stride: 12, Pix: make([]byte, 12)},
	} {
		if Pack(img, 1024) != "" {
			t.Fatal("accepted invalid or padded pixels")
		}
	}
}
