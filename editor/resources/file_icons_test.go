package resources

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/images/webp"
	"github.com/onix-engine/onix/render"
)

func TestFileIconsAtlasBoundsAndSharedTexture(t *testing.T) {
	pixels, err := webp.Decode(bytes.NewReader(fileIconsWebP))
	if err != nil {
		t.Fatal(err)
	}
	var metadata graphics.AtlasMetadata
	if err := json.Unmarshal(fileIconsMetadata, &metadata); err != nil {
		t.Fatal(err)
	}
	width, height := pixels.Bounds().Dx(), pixels.Bounds().Dy()
	if metadata.Meta.Image != "file-icons.webp" || metadata.Meta.Size.W != width || metadata.Meta.Size.H != height || len(metadata.Frames) != 16 {
		t.Fatal("atlas does not match the supplied icon sheet")
	}
	seen := make(map[string]bool)
	base := FileIconTexture("json")
	for _, frame := range metadata.Frames {
		bounds := frame.Bounds
		if seen[frame.Filename] || bounds.X < 0 || bounds.Y < 0 || bounds.W <= 0 || bounds.H <= 0 || bounds.X+bounds.W > width || bounds.Y+bounds.H > height {
			t.Fatalf("invalid icon frame: %+v", frame)
		}
		seen[frame.Filename] = true
		_, _, _, alpha := pixels.At(bounds.X+bounds.W/2, bounds.Y+bounds.H/2).RGBA()
		if alpha == 0 {
			t.Fatalf("icon %s has no artwork at its center", frame.Filename)
		}
		texture := FileIconTexture(frame.Filename)
		if texture == nil || texture.BatchKey() != base.BatchKey() || texture.Width != bounds.W || texture.Height != bounds.H {
			t.Fatalf("icon %s does not reuse the atlas texture", frame.Filename)
		}
	}
	if FileIconTexture("missing") != nil {
		t.Fatal("unknown icon resolved to an unrelated frame")
	}
	if allocations := testing.AllocsPerRun(100, func() { FileIconTexture("image") }); allocations != 0 {
		t.Fatalf("cached icon lookup allocated %g", allocations)
	}
}

type fileIconUploadDriver struct {
	render.Driver
	uploads uint32
}

func (driver *fileIconUploadDriver) CreateTexture(descriptor render.TextureDescriptor, pixels []byte) (render.TextureHandle, error) {
	if err := descriptor.Validate(pixels); err != nil {
		return render.TextureHandle{}, err
	}
	driver.uploads++
	return render.NewHandle[render.TextureResource](driver.uploads, 1), nil
}

func (*fileIconUploadDriver) Destroy() {}

func TestFileIconsUploadAfterDeviceInitializationAndRecreation(t *testing.T) {
	var noDevice *render.Device
	icon := FileIconTexture("json")
	if gotHandle, uploadErr := icon.RenderHandleFor(noDevice); uploadErr != nil || gotHandle.Valid() {
		t.Fatal("icon has a GPU handle before device initialization")
	}
	for range 2 {
		driver := &fileIconUploadDriver{}
		device, err := render.NewDevice(driver)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(device.Destroy)
		device.Activate()
		handle, uploadErr := icon.RenderHandleFor(device)
		if !handle.Valid() || uploadErr != nil {
			t.Fatalf("file icon was not uploaded: handle=%s error=%v", handle, uploadErr)
		}
		for _, name := range []string{"json", "image", "folder", "script"} {
			if h, err := FileIconTexture(name).RenderHandleFor(device); err != nil || h != handle {
				t.Fatalf("icon %s did not share the uploaded atlas", name)
			}
		}
		if driver.uploads != 1 || FileIconTexture("json") != icon {
			t.Fatal("device upload rebuilt the atlas or uploaded individual icons")
		}
		if allocations := testing.AllocsPerRun(100, func() { FileIconTexture("json").RenderHandleFor(device) }); allocations != 0 {
			t.Fatalf("uploaded icon lookup allocated %g", allocations)
		}
		device.Destroy()
	}
}

func TestFileIconStructuredPathsAndFallback(t *testing.T) {
	for _, test := range []struct {
		path string
		want string
		dir  bool
	}{
		{path: "assets.json", dir: true, want: "folder"},
		{path: "button/mod.json", dir: false, want: "module"},
		{path: "resources/scenes/main.json", dir: false, want: "scene"},
		{path: "levels/main.scene.json", dir: false, want: "json"},
		{path: "button/private/data.json", dir: false, want: "json"},
		{path: "assets/TEXTURE.PNG", dir: false, want: "image"},
		{path: "assets/walk.anim.json", dir: false, want: "animation"},
		{path: "assets/terrain.tileset.json", dir: false, want: "tile"},
		{path: "assets/no-extension", dir: false, want: "binary"},
	} {
		if got := FileIconName(test.path, test.dir); got != test.want {
			t.Errorf("%s: got %s, want %s", test.path, got, test.want)
		}
	}
}

func TestFileIconSourceAllocations(t *testing.T) {
	if allocs := testing.AllocsPerRun(50, func() {
		if FileIconSource("res/图.PnG", false) != FileIconPrefix+"image" ||
			FileIconSource("res/hero.AnImAtIoN.JSON", false) != FileIconPrefix+"animation" ||
			FileIconSource("assets/MOD.JSON", false) != FileIconPrefix+"module" {
			t.Fatal("incorrect icon for mixed-case extension")
		}
	}); allocs != 0 {
		t.Fatalf("file icons allocated %g times", allocs)
	}
}
