package render

import (
	"math"
	"slices"
	"testing"
)

func TestR8RenderTargetReadbackUsesOneBytePerPixel(t *testing.T) {
	driver := &renderTargetTestDriver{}
	device := activateRenderTargetTestDriver(t, driver)
	target, err := NewRenderTarget(RenderTargetDescriptor{Width: 7, Height: 3, ColorFormat: RenderTargetR8})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = target.Dispose() })
	region := TextureRegion{Width: 7, Height: 3}
	pixels := make([]byte, 21)
	if err := target.ReadFor(device, region, pixels); err != nil {
		t.Fatal(err)
	}
	for i, v := range pixels {
		if v != byte(i) {
			t.Fatal("R8 readback changed the byte layout")
		}
	}
	if target.ReadFor(device, region, make([]byte, 84)) == nil {
		t.Fatal("R8 readback accepted an RGBA buffer")
	}
	if _, err := NewRenderTarget(RenderTargetDescriptor{Width: 7, Height: 3, ColorFormat: RenderTargetR8, Depth: true}); err == nil {
		t.Fatal("R8 accepted an unsupported depth attachment")
	}
}

func TestRenderTargetInvalidReadDoesNotRealizeOrResize(t *testing.T) {
	driver := &renderTargetTestDriver{}
	device := activateRenderTargetTestDriver(t, driver)
	target, err := NewRenderTarget(RenderTargetDescriptor{Width: 8, Height: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer target.Dispose()
	for _, region := range []TextureRegion{
		{X: math.MaxInt, Width: 1, Height: 1},
		{Y: -1, Width: 1, Height: 1},
		{Width: 2, Height: 2},
	} {
		if target.ReadFor(device, region, make([]byte, 4)) == nil || driver.created != 0 {
			t.Fatalf("invalid read %+v reached the device", region)
		}
	}
	if _, err := target.ColorTextureFor(device); err != nil {
		t.Fatal(err)
	}
	target.Resize(1, 1)
	if target.ReadFor(device, TextureRegion{X: 1, Width: 1, Height: 1}, make([]byte, 4)) == nil || driver.resized != 0 {
		t.Fatal("invalid read triggered a resize")
	}
}

func TestRenderTargetDefersRealizationAndResize(t *testing.T) {
	driver := &renderTargetTestDriver{}
	device := activateRenderTargetTestDriver(t, driver)
	target, err := NewRenderTarget(RenderTargetDescriptor{Width: 320, Height: 180, Depth: true})
	if err != nil {
		t.Fatal(err)
	}
	if driver.created != 0 {
		t.Fatal("new render target realized GPU resources eagerly")
	}
	first, err := target.ColorTextureFor(device)
	if err != nil {
		t.Fatal(err)
	}
	if driver.created != 1 || driver.resized != 0 || !first.Valid() {
		t.Fatalf("first realization = created %d resized %d color %s", driver.created, driver.resized, first)
	}
	if !target.Resize(640, 360) || driver.resized != 0 {
		t.Fatal("resize did not remain deferred")
	}
	second, err := target.ColorTextureFor(device)
	if err != nil {
		t.Fatal(err)
	}
	if driver.created != 1 || driver.resized != 1 || second == first {
		t.Fatalf("resize = created %d resized %d color %s, first %s", driver.created, driver.resized, second, first)
	}
	if target.Resize(640, 360) {
		t.Fatal("unchanged render target size was marked dirty")
	}
}

func TestRenderTargetBeginReadAndDispose(t *testing.T) {
	driver := &renderTargetTestDriver{}
	device := activateRenderTargetTestDriver(t, driver)
	target, err := NewRenderTarget(RenderTargetDescriptor{Width: 8, Height: 4, ColorFormat: RenderTargetUint32, Depth: true})
	if err != nil {
		t.Fatal(err)
	}
	clear := RenderTargetClear{Color: Color{R: 0.25, A: 1}, Depth: 0, ClearColor: true, ClearDepth: true}
	if err := target.BeginFor(device, clear); err != nil {
		t.Fatal(err)
	}
	if err := target.End(); err != nil {
		t.Fatal(err)
	}
	if driver.begins != 1 || driver.ends != 1 || driver.clear != clear {
		t.Fatalf("target pass calls = begin %d end %d clear %+v", driver.begins, driver.ends, driver.clear)
	}
	pixels := make([]byte, 2*2*4)
	if err := target.ReadFor(device, TextureRegion{X: 1, Y: 1, Width: 2, Height: 2}, pixels); err != nil {
		t.Fatal(err)
	}
	for index, value := range pixels {
		if value != byte(index) {
			t.Fatalf("readback byte %d = %d", index, value)
		}
	}
	if err := target.Dispose(); err != nil {
		t.Fatal(err)
	}
	if driver.destroyed != 1 {
		t.Fatalf("destroy calls = %d, want 1", driver.destroyed)
	}
	if _, err := target.ColorTextureFor(device); err == nil {
		t.Fatal("disposed render target was realized again")
	}
}

func TestRealizedRenderTargetBeginDoesNotAllocate(t *testing.T) {
	driver := &renderTargetTestDriver{}
	device := activateRenderTargetTestDriver(t, driver)
	target, err := NewRenderTarget(RenderTargetDescriptor{Width: 64, Height: 64, Depth: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.ColorTextureFor(device); err != nil {
		t.Fatal(err)
	}
	allocations := testing.AllocsPerRun(100, func() {
		if err := target.BeginFor(device, RenderTargetClear{ClearDepth: true}); err != nil {
			t.Fatal(err)
		}
		if err := target.End(); err != nil {
			t.Fatal(err)
		}
	})
	if allocations != 0 {
		t.Fatalf("render target pass allocations = %v, want 0", allocations)
	}
}

func TestRenderTargetRecreatesForNewDeviceGeneration(t *testing.T) {
	firstDriver := &renderTargetTestDriver{}
	first := activateRenderTargetTestDriver(t, firstDriver)
	target, err := NewRenderTarget(RenderTargetDescriptor{Width: 64, Height: 64, Depth: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.ColorTextureFor(first); err != nil {
		t.Fatal(err)
	}

	first.Destroy()
	secondDriver := &renderTargetTestDriver{}
	second := activateRenderTargetTestDriver(t, secondDriver)
	if _, err := target.ColorTextureFor(second); err != nil {
		t.Fatal(err)
	}
	if firstDriver.created != 1 || secondDriver.created != 1 || secondDriver.resized != 0 {
		t.Fatalf("generation recreation = first created %d, second created %d resized %d", firstDriver.created, secondDriver.created, secondDriver.resized)
	}
	if err := target.Dispose(); err != nil {
		t.Fatal(err)
	}
	if firstDriver.destroyed != 0 || secondDriver.destroyed != 1 {
		t.Fatalf("generation destruction = first %d, second %d", firstDriver.destroyed, secondDriver.destroyed)
	}
}

func TestNewRenderViewDefaults(t *testing.T) {
	type camera struct{ Entity uint32 }
	view := NewRenderView(camera{Entity: 7})
	want := RenderTargetClear{ClearColor: true, ClearDepth: true}
	if view.Camera.Entity != 7 || view.Mode != RenderViewLit || view.Clear != want {
		t.Fatalf("unexpected typed render view: %+v", view)
	}
}

func TestFlipRenderTargetRowsUsesTopLeftOrder(t *testing.T) {
	pixels := []byte{
		1, 2, 3, 4, 5, 6, 7, 8,
		9, 10, 11, 12, 13, 14, 15, 16,
		17, 18, 19, 20, 21, 22, 23, 24,
	}
	flipRenderTargetRows(pixels, 8, 3)
	want := [...]byte{
		17, 18, 19, 20, 21, 22, 23, 24,
		9, 10, 11, 12, 13, 14, 15, 16,
		1, 2, 3, 4, 5, 6, 7, 8,
	}
	if !slices.Equal(pixels, want[:]) {
		t.Fatalf("flipped rows = %v, want %v", pixels, want)
	}
}

func activateRenderTargetTestDriver(t *testing.T, driver *renderTargetTestDriver) *Device {
	t.Helper()
	device, err := NewDevice(driver)
	if err != nil {
		t.Fatal(err)
	}
	device.Activate()
	t.Cleanup(device.Destroy)
	return device
}

type renderTargetTestDriver struct {
	viewport  Rect
	next      uint32
	created   int
	resized   int
	destroyed int
	begins    int
	ends      int
	clear     RenderTargetClear
}

func (driver *renderTargetTestDriver) RendererInfo() RendererInfo { return RendererInfo{} }
func (driver *renderTargetTestDriver) BeginFrame(Color) error     { return nil }
func (driver *renderTargetTestDriver) SetViewport(viewport Rect)  { driver.viewport = viewport }
func (driver *renderTargetTestDriver) Viewport() Rect             { return driver.viewport }
func (driver *renderTargetTestDriver) SetBlend(BlendState) error  { return nil }
func (*renderTargetTestDriver) SetScissor(*Rect)                  {}
func (driver *renderTargetTestDriver) CreateTexture(descriptor TextureDescriptor, pixels []byte) (TextureHandle, error) {
	if err := descriptor.Validate(pixels); err != nil {
		return TextureHandle{}, err
	}
	driver.next++
	return NewHandle[TextureResource](driver.next, 1), nil
}
func (*renderTargetTestDriver) UpdateTextures([]TextureUpdate) error { return nil }
func (*renderTargetTestDriver) DestroyTexture(TextureHandle) error   { return nil }
func (*renderTargetTestDriver) DrawSprites(SpriteBatch) error        { return nil }
func (*renderTargetTestDriver) DrawShapes(ShapeBatch) error          { return nil }
func (*renderTargetTestDriver) Present() error                       { return nil }
func (*renderTargetTestDriver) ResizeSurface(int, int) error         { return nil }
func (*renderTargetTestDriver) SetVSync(bool)                        {}
func (*renderTargetTestDriver) Destroy()                             {}

func (driver *renderTargetTestDriver) CreateRenderTarget(RenderTargetDescriptor) (RenderTargetHandle, TextureHandle, error) {
	driver.created++
	driver.next++
	target := NewHandle[RenderTargetResource](driver.next, 1)
	driver.next++
	return target, NewHandle[TextureResource](driver.next, 1), nil
}

func (driver *renderTargetTestDriver) ResizeRenderTarget(RenderTargetHandle, RenderTargetDescriptor) (TextureHandle, error) {
	driver.resized++
	driver.next++
	return NewHandle[TextureResource](driver.next, 1), nil
}

func (driver *renderTargetTestDriver) DestroyRenderTarget(RenderTargetHandle) error {
	driver.destroyed++
	return nil
}

func (driver *renderTargetTestDriver) BeginRenderTarget(_ RenderTargetHandle, clear RenderTargetClear) error {
	driver.begins++
	driver.clear = clear
	return nil
}

func (driver *renderTargetTestDriver) EndRenderTarget() error {
	driver.ends++
	return nil
}

func (*renderTargetTestDriver) ReadRenderTarget(_ RenderTargetHandle, _ TextureRegion, destination []byte) error {
	for index := range destination {
		destination[index] = byte(index)
	}
	return nil
}
