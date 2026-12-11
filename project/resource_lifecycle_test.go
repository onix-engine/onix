package project

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/onix-engine/onix/graphics"
	graphicsgif "github.com/onix-engine/onix/graphics/codec/gif"
	graphicsjpeg "github.com/onix-engine/onix/graphics/codec/jpeg"
	graphicspng "github.com/onix-engine/onix/graphics/codec/png"
	graphicswebp "github.com/onix-engine/onix/graphics/codec/webp"
	"github.com/onix-engine/onix/resource"
)

func TestTextureCacheUsesContentIdentityAndSharesAtlasImage(t *testing.T) {
	directory := t.TempDir()
	image := tinyPNG(t)
	writeTestBinaryFile(t, directory, "a.png", image)
	writeTestBinaryFile(t, directory, "b.png", image)
	atlasData, err := graphics.MarshalAtlas(&graphics.AtlasMetadata{
		Meta:   graphics.AtlasMeta{Image: "a.png", Size: graphics.AtlasSize{W: 1, H: 1}},
		Frames: []graphics.AtlasFrame{{Filename: "pixel", Bounds: graphics.AtlasBounds{W: 1, H: 1}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeTestBinaryFile(t, directory, "atlas.json", atlasData)
	resources := newResources()
	resources.source = os.DirFS(directory)
	resources.baseDir = "."
	resources.imageDecoder = graphics.ImageDecoderSet[
		graphicsgif.Decoder,
		graphicsjpeg.Decoder,
		graphicspng.Decoder,
		graphicswebp.Decoder,
		graphics.NoImageDecoder,
	]{}
	defer resources.Dispose()

	first, err := resources.texture(&TextureSpec{Image: "a.png"})
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := resources.texture(&TextureSpec{Image: "b.png"})
	if err != nil {
		t.Fatal(err)
	}
	atlas, err := resources.Atlas("atlas.json")
	if err != nil {
		t.Fatal(err)
	}
	if first != duplicate || first != atlas.Texture {
		t.Fatal("identical image contents were decoded into different textures")
	}
	if resources.textures.len() != 1 {
		t.Fatalf("resident textures = %d, want 1", resources.textures.len())
	}
	statistics := resources.Statistics()
	if statistics.CacheHits < 2 || statistics.CacheMisses != 3 || statistics.ResidentResources != 3 {
		t.Fatalf("resource statistics = %+v", statistics)
	}
}

func TestModuleResourcesRemainPinnedUntilDispose(t *testing.T) {
	fontData, err := os.ReadFile(filepath.Join("..", "testdata", "fonts", "Noto_Sans_SC", "static", "NotoSansSC-Regular.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	manager := newPackedProjectManager(t, map[string][]byte{
		"cinema/font.otf":  fontData,
		"cinema/intro.mp4": []byte("encoded video"),
	})
	defer manager.Close()
	mod := ModPlan{ID: "cinema", Spec: ModSpec{Resources: map[string]ModResourceSpec{"ui": {Kind: "font", Path: "font.otf"}, "intro": {Kind: "video", Path: "intro.mp4"}}}, Resources: []ModResourcePlan{{Kind: "font", Name: "ui"}, {Kind: "video", Name: "intro"}}}
	resources, err := OpenModResources(manager, &mod, nil)
	if err != nil {
		t.Fatal(err)
	}
	if statistics := manager.Statistics(); statistics.PinnedBlobs != 0 {
		t.Fatalf("bundle load pinned %d blobs before first access", statistics.PinnedBlobs)
	}
	if _, err := resources.Font("ui"); err != nil {
		t.Fatal(err)
	}
	video, err := resources.Video("intro")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := video.Bytes(); err != nil || string(data) != "encoded video" {
		t.Fatalf("video bytes = %q, %v", data, err)
	}
	if statistics := manager.Statistics(); statistics.PinnedBlobs != 2 {
		t.Fatalf("pinned blobs = %d, want 2", statistics.PinnedBlobs)
	}
	if err := resources.Dispose(); err != nil {
		t.Fatal(err)
	}
	if statistics := manager.Statistics(); statistics.PinnedBlobs != 0 {
		t.Fatalf("bundle dispose retained %d pinned blobs", statistics.PinnedBlobs)
	}
}

func TestVideoReaderRetainsBlobPastVideoClose(t *testing.T) {
	video := newVideo(resource.NewMemoryBlob("intro.mp4", []byte("video")))
	reader, err := video.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := video.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != "video" {
		t.Fatalf("reader data = %q, %v", data, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := video.Bytes(); err == nil {
		t.Fatal("closed video returned borrowed bytes")
	}
}

func newPackedProjectManager(t *testing.T, files map[string][]byte) *resource.Manager {
	t.Helper()
	inputs := make([]resource.PackInput, 0, len(files))
	for name, data := range files {
		inputs = append(inputs, resource.BytesInput(name, data))
	}
	var packageData bytes.Buffer
	result, err := resource.Pack(&packageData, inputs)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(packageData.Bytes())
	catalog := resource.Catalog{Version: resource.CatalogVersion, Packages: []resource.PackageInfo{{
		Name: resource.BasePackage, File: resource.BasePackage + resource.Extension,
		SHA256: digest, Size: int64(packageData.Len()), Required: true, Assets: result.Assets,
	}}}
	catalogData, err := resource.MarshalCatalog(catalog)
	if err != nil {
		t.Fatal(err)
	}
	manager, err := resource.NewMemoryManager(catalogData, map[string][]byte{
		resource.BasePackage + resource.Extension: packageData.Bytes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}
