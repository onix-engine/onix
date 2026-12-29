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
	clr, err := ParseColor("rgba(255, 182, 62, 0.5)", .5)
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

func TestProjectColorChannelsAndAllocations(t *testing.T) {
	for _, value := range []string{"#f07", "#FF0077", " rgb(255, 0, 119) "} {
		got, err := ParseColor(value, .5)
		if err != nil || got.R != 1 || got.G != 0 || got.B != float32(119)/255 || got.A != .5 {
			t.Fatalf("%q = %+v, %v", value, got, err)
		}
	}
	for _, value := range []string{"#F07a", "#ff0077AA", "rgba(255,0,119,0.66666667)"} {
		got, err := ParseColor(value, .5)
		if err != nil || got.R != 1 || got.G != 0 || got.B != float32(119)/255 || got.A != float32(85)/255 {
			t.Fatalf("%q = %+v, %v", value, got, err)
		}
		if allocs := testing.AllocsPerRun(100, func() { ParseColor(value, 1) }); allocs != 0 {
			t.Fatalf("%q allocated %g times", value, allocs)
		}
	}
	for _, value := range []string{"#", "#+45", "#ff00g0", "#abcde", "rgb(1,2,3,4)", "rgba(10,20,30)", "rgba(1,,2,0.5)", "rgb(0,0,256)", "rgba(1,2,3,-1)", "rgba(1,2,3,1.1)", "rgba(1,2,3,1,)", "rgb(0,0,0"} {
		if _, err := ParseColor(value, 1); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
}
