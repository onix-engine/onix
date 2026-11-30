//go:build !onix_release

package project

import (
	"os"
	"testing"

	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/scene/render3d"
)

func TestEnvironmentPathsAndMalformedHDR(t *testing.T) {
	for _, path := range []string{"resources/sky.hdr", "resources/sky.HDR", "resources/sky.png", "resources/sky.jpg", "resources/sky.JPEG", "sky.hdr", "resources/../sky.hdr"} {
		if err := validateEnvironmentSpec(&EnvironmentSpec{Path: path, Intensity: 1}); err != nil {
			t.Fatalf("valid path %q: %v", path, err)
		}
	}
	for _, path := range []string{"https://example.com/sky.jpg", "/sky.hdr", "resources/sky.exr", "resources/sky.gif"} {
		if err := validateEnvironmentSpec(&EnvironmentSpec{Path: path}); err == nil {
			t.Fatalf("accepted invalid environment path %q", path)
		}
	}
	if _, err := ResolveResourcePath("", "../resources/sky.hdr"); err == nil {
		t.Fatal("environment escaped mounted resources")
	}
	dir := t.TempDir()
	writeTestFile(t, dir, "resources/broken.hdr", "not an HDR file")
	resources := newResources()
	resources.source = os.DirFS(dir)
	t.Cleanup(func() { _ = resources.Dispose() })
	if _, err := resources.panoramaEnvironmentFromPath("resources/broken.hdr"); err == nil {
		t.Fatal("accepted malformed HDR")
	}
	if statistics := resources.environments.statistics(); statistics.Resident != 0 {
		t.Fatalf("failed decode cached a resident texture: %+v", statistics)
	}
}

func TestUltraHDREnvironmentCachesOriginalJPEGAndDisposesAtlas(t *testing.T) {
	data, err := os.ReadFile("../testdata/resources/environment/royal_esplanade_2k.hdr.jpg")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeTestBinaryFile(t, dir, "resources/sky.jpg", data)
	writeTestBinaryFile(t, dir, "resources/same.JPEG", data)
	resources := newResources()
	resources.source = os.DirFS(dir)
	t.Cleanup(func() { _ = resources.Dispose() })
	load := func(path string) render3d.Environment {
		t.Helper()
		e, err := resources.modEnvironment(&Camera3DSpec{Environment: &EnvironmentSpec{Path: path, Intensity: 1, Background: true}})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	first, second := load("resources/sky.jpg"), load("resources/same.JPEG")
	if first.Atlas != second.Atlas || first.Panorama != second.Panorama || first.Encoding != render.EnvironmentRGBE {
		t.Fatal("Ultra HDR did not share its RGBE bake")
	}
	if first.Panorama == nil || first.Panorama.Width != 2048 || first.Panorama.Height != 1024 || first.Panorama.Format() != render.TextureFormatRGBA8 || first.Panorama.PremultipliedAlpha() || first.Panorama.Mipmapped() {
		t.Fatal("Ultra HDR background lost source resolution or RGBE data")
	}
	if stats := resources.environments.statistics(); stats.Resident != 1 || stats.Misses != 1 || stats.Hits != 1 {
		t.Fatal("incorrect Ultra HDR cache", stats)
	}
	if err := resources.Dispose(); err != nil {
		t.Fatal(err)
	}
	if first.Atlas.Valid() || first.Panorama.Valid() {
		t.Fatal("disposed Ultra HDR atlas remains resident")
	}
}
