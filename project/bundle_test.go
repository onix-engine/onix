package project

import (
	"bytes"
	"image"
	stdpng "image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestResourcesParseFunctionalCSSColor(t *testing.T) {
	clr, err := parseColorValue("rgba(255, 182, 62, 0.5)", .5)
	if err != nil {
		t.Fatal(err)
	}
	if clr.R != 1 || clr.G < .713 || clr.G > .715 || clr.B < .242 || clr.B > .244 || clr.A != .25 {
		t.Fatalf("unexpected color: %+v", clr)
	}
}

func writeTestFile(t *testing.T, dir string, name string, contents string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func writeTestBinaryFile(t *testing.T, dir string, name string, contents []byte) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, contents, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 1, 1))
	im.Pix = []byte{0xff, 0x80, 0x40, 0xff}
	if err := stdpng.Encode(&buf, im); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}
