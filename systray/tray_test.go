package systray_test

import (
	"testing"

	"github.com/onix-engine/onix/systray"
	"github.com/onix-engine/onix/window/codec/png"
	"github.com/onix-engine/onix/window/codec/svg"
)

type iconSize struct{}

func (iconSize) SVGIconSize() (int, int) { return 32, 32 }

func TestSetIconDataUsesSelectedCodec(t *testing.T) {
	var tray systray.Tray
	data := []byte(`<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="red"/></svg>`)
	if err := tray.SetIconData[svg.Decoder[iconSize]](data); err != nil {
		t.Fatal(err)
	}
	icon := tray.Icon
	if bounds := icon.Bounds(); bounds.Dx() != 32 || bounds.Dy() != 32 {
		t.Fatalf("SVG bounds = %v", bounds)
	}
	if r, g, b, a := icon.At(16, 16).RGBA(); r != 65535 || g != 0 || b != 0 || a != 65535 {
		t.Fatalf("unexpected SVG center pixel: %d %d %d %d", r, g, b, a)
	}
	if err := tray.SetIconData[png.Decoder](data); err == nil || tray.Icon != icon {
		t.Fatal("wrong codec should fail without replacing the icon")
	}
}
