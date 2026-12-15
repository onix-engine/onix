package graphics

import (
	"bytes"
	"errors"
	"image"
	"math"
	"strconv"
	"testing"

	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/render"
)

func TestTextureRejectsOverflowedSizesAndOffsets(t *testing.T) {
	const side = 1 << (strconv.IntSize/2 - 1)
	if CreateEmptyTexture(side, side, render.TextureFormatRGBA8, TextureOptions{Usage: ResourceUsageGPU}).Valid() {
		t.Fatal("empty texture accepted an overflowed payload")
	}
	texture := CreateEmptyTexture(4, 4, render.TextureFormatR8, TextureOptions{Usage: ResourceUsageDefault})
	defer texture.Dispose()
	before := texture.ContentRevision()
	if err := texture.UpdateRegions([]TextureRegionUpdate{{X: math.MaxInt, Width: 1, Height: 1, Pixels: []byte{1}}}); err == nil {
		t.Fatal("accepted invalid offset")
	}
	if texture.ContentRevision() != before || len(texture.pix) != 0 {
		t.Fatal("invalid offset updated texture contents")
	}
}

func TestEmptyTextureRestoresCompactShadow(t *testing.T) {
	for _, format := range []render.TextureFormat{render.TextureFormatR8, render.TextureFormatRGBA8} {
		t.Run(format.Name(), func(t *testing.T) {
			const size = 128
			texture := CreateEmptyTexture(size, size, format, TextureOptions{Usage: ResourceUsageDefault})
			defer texture.Dispose()
			if gotHandle, uploadErr := texture.RenderHandleFor(nil); uploadErr != nil || !texture.Valid() || gotHandle.Valid() || cap(texture.pix) != 0 {
				t.Fatal("empty deferred texture allocated a CPU shadow or became invalid")
			}
			texelBytes := format.TexelBytes()
			want := make([]byte, size*size*texelBytes)
			updates := []TextureRegionUpdate{
				{X: 3, Y: 4, Width: 2, Height: 2, Pixels: bytes.Repeat([]byte{173}, 4*texelBytes)},
				{X: 2, Y: 24, Width: 3, Height: 1, Pixels: bytes.Repeat([]byte{231}, 3*texelBytes)},
			}
			for _, update := range updates {
				texture.UpdateRegions([]TextureRegionUpdate{update})
				for row := range update.Height {
					offset := ((update.Y+row)*size + update.X) * texelBytes
					copy(want[offset:], update.Pixels[row*update.Width*texelBytes:(row+1)*update.Width*texelBytes])
				}
			}
			if cap(texture.pix) >= len(want) {
				t.Fatal("partial updates retained a full CPU shadow")
			}
			if err := texture.UpdateRegions([]TextureRegionUpdate{
				{Width: 1, Height: 1, Pixels: bytes.Repeat([]byte{255}, texelBytes)},
				{X: size, Width: 1, Height: 1, Pixels: make([]byte, texelBytes)},
			}); err == nil {
				t.Fatal("accepted a batch containing an invalid region")
			}
			for range 2 {
				driver := &textureTestDriver{}
				device := rendertest.Activate(t, driver)
				if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || !bytes.Equal(driver.createdPixels, want) {
					t.Fatal("device upload lost updated texels or changed untouched texels")
				}
				if cap(texture.pix) >= len(want) {
					t.Fatal("device upload expanded the retained CPU shadow")
				}
			}
			if allocations := testing.AllocsPerRun(100, func() { texture.UpdateRegions(updates) }); allocations != 0 {
				t.Fatalf("warm compact texture updates allocated %g objects", allocations)
			}
		})
	}
}

func TestEmptyGPUOnlyTextureStaysOnOwningDevice(t *testing.T) {
	first := rendertest.Activate(t, &textureTestDriver{})
	texture := CreateEmptyTexture(8, 8, render.TextureFormatR8, TextureOptions{Usage: ResourceUsageGPU})
	if gotHandle, uploadErr := texture.RenderHandleFor(first); uploadErr != nil || !texture.Valid() || !gotHandle.Valid() || len(texture.pix) != 0 || texture.zeroInitialized {
		t.Fatal("GPU-only empty texture retained a CPU payload")
	}
	second := rendertest.Activate(t, &textureTestDriver{})
	if !texture.Valid() || !texture.ValidFor(first) || texture.ValidFor(second) {
		t.Fatal("activating a second device changed GPU texture ownership")
	}
	if h, err := texture.RenderHandleFor(second); h.Valid() || err != errTextureDevice {
		t.Fatal("GPU-only texture recreated empty pixels on a replacement device")
	}
	first.Destroy()
	if texture.Valid() || texture.ValidFor(first) {
		t.Fatal("GPU-only texture outlived its owner")
	}
}

func TestTextureFromImageStaysValidBeforeDeviceInit(t *testing.T) {
	texture := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 8, 4)), TextureOptions{Usage: ResourceUsageDefault})
	if !texture.Valid() {
		t.Fatal("expected deferred texture to stay valid before device init")
	}
	if gotHandle, uploadErr := texture.RenderHandleFor(nil); uploadErr != nil || gotHandle.Valid() {
		t.Fatal("expected no GPU texture handle before device init")
	}
	if len(texture.pix) == 0 {
		t.Fatal("expected deferred texture pixels to be retained")
	}
}

func TestR8TextureRetainsSingleChannelShadowAndUpdates(t *testing.T) {
	driver := &textureTestDriver{}
	rendertest.Activate(t, driver)
	pixels := make([]byte, 4*3)
	texture := CreateTextureR8(4, 3, pixels, TextureOptions{Usage: ResourceUsageDefault})
	if texture.Format() != render.TextureFormatR8 {
		t.Fatalf("texture format = %v, want R8", texture.Format())
	}
	if len(texture.pix) != 12 {
		t.Fatalf("R8 CPU shadow length = %d, want 12", len(texture.pix))
	}
	texture.UpdateRegions([]TextureRegionUpdate{{X: 1, Y: 1, Width: 2, Height: 1, Pixels: []byte{17, 233}}})
	if got := texture.pix[5:7]; got[0] != 17 || got[1] != 233 {
		t.Fatalf("R8 region update = %v, want [17 233]", got)
	}
}

func TestSubTextureUsesParentHandle(t *testing.T) {
	driver := &textureTestDriver{}
	device := rendertest.Activate(t, driver)
	parent := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 32, 32)), TextureOptions{Usage: ResourceUsageDefault})
	child := NewSubTexture(parent, 16, 16, 0, 0, 0.5, 0.5, 0)
	if !child.Valid() {
		t.Fatal("expected sub texture to be valid when parent texture is valid")
	}
	ch, ce := child.RenderHandleFor(device)
	ph, pe := parent.RenderHandleFor(device)
	if ce != nil || pe != nil || ch != ph {
		t.Fatalf("expected sub texture to reuse parent handle: child=%s parent=%s", ch, ph)
	}
}

func TestDeferredUpdateRegionsMutatesPendingPixels(t *testing.T) {
	texture := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 2, 2)), TextureOptions{Usage: ResourceUsageDefault})
	texture.UpdateRegions([]TextureRegionUpdate{{
		X: 1, Y: 0, Width: 1, Height: 1,
		Pixels: []byte{255, 0, 0, 255},
	}})
	if got := texture.pix[4:8]; got[0] != 255 || got[1] != 0 || got[2] != 0 || got[3] != 255 {
		t.Fatalf("expected deferred sub image update to patch pending pixels, got %v", got)
	}
}

func TestDisposeReleasesTextureAndCPUShadow(t *testing.T) {
	driver := &textureTestDriver{}
	device := rendertest.Activate(t, driver)

	texture := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 8, 8)), TextureOptions{Usage: ResourceUsageDefault})
	if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() {
		t.Fatal("initial texture upload failed")
	}
	if err := texture.Dispose(); err != nil {
		t.Fatalf("dispose texture: %v", err)
	}
	if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr == nil || texture.Valid() || gotHandle.Valid() || len(texture.pix) != 0 {
		t.Fatal("disposed texture retained render or CPU resources")
	}
}

func TestDisposeSubTextureKeepsParentAlive(t *testing.T) {
	driver := &textureTestDriver{}
	device := rendertest.Activate(t, driver)

	parent := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 16, 16)), TextureOptions{Usage: ResourceUsageDefault})
	child := NewSubTexture(parent, 8, 8, 0, 0, 0.5, 0.5, 0)
	if err := child.Dispose(); err != nil {
		t.Fatalf("dispose sub texture: %v", err)
	}
	if gotHandle, uploadErr := parent.RenderHandleFor(device); uploadErr != nil || !parent.Valid() || !gotHandle.Valid() {
		t.Fatal("disposing a sub texture invalidated its parent")
	}
	if child.Valid() || driver.destroyedTextures != 0 {
		t.Fatal("disposing a sub texture released the shared GPU texture")
	}
}

func TestGPUOnlyTextureReleasesCPUShadowAfterUpload(t *testing.T) {
	driver := &textureTestDriver{}
	device := rendertest.Activate(t, driver)

	texture := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 16, 8)), TextureOptions{Usage: ResourceUsageGPU})
	if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !texture.Valid() || !gotHandle.Valid() {
		t.Fatal("GPU-only texture did not remain valid after upload")
	}
	if texture.pix != nil {
		t.Fatalf("GPU-only texture retained %d CPU bytes", len(texture.pix))
	}
}

func TestCreateTextureFromExternalSurface(t *testing.T) {
	driver := &textureTestDriver{}
	device := rendertest.Activate(t, driver)
	texture, err := CreateTextureFromExternal(device, render.ExternalTextureDescriptor{
		Kind: render.ExternalTextureD3D11, Handle: 17, Width: 64, Height: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !texture.Valid() || !gotHandle.Valid() || texture.pix != nil {
		t.Fatal("external texture retained an invalid or CPU-backed representation")
	}
	if driver.externalDescriptor.Handle != 17 {
		t.Fatalf("external handle = %d", driver.externalDescriptor.Handle)
	}
	content, geometry := texture.ContentRevision(), texture.GeometryRevision()
	if err := texture.RefreshExternal(); err != nil {
		t.Fatal(err)
	}
	if texture.ContentRevision() == content || texture.GeometryRevision() != geometry {
		t.Fatal("external pixel refresh did not preserve geometry revision")
	}
	if driver.externalRefreshes != 1 {
		t.Fatalf("external refreshes = %d, want 1", driver.externalRefreshes)
	}
}

func TestCreateTextureFromExternalSurfaceRejectsUnsupportedDriver(t *testing.T) {
	if _, err := CreateTextureFromExternal(nil, render.ExternalTextureDescriptor{
		Kind: render.ExternalTextureD3D11, Handle: 1, Width: 1, Height: 1,
	}); err == nil {
		t.Fatal("expected unsupported external texture driver error")
	}
}

func TestUpdateRegionsUsesOneDriverBatch(t *testing.T) {
	driver := &textureTestDriver{}
	device := rendertest.Activate(t, driver)
	texture := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 8, 8)), TextureOptions{Usage: ResourceUsageDefault})
	if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() {
		t.Fatal("initial texture upload failed")
	}

	texture.UpdateRegions([]TextureRegionUpdate{
		{X: 0, Y: 0, Width: 2, Height: 2, Pixels: make([]byte, 16)},
		{X: 4, Y: 4, Width: 2, Height: 2, Pixels: make([]byte, 16)},
	})

	if driver.updateCalls != 1 || driver.updateCount != 2 {
		t.Fatalf("texture updates = %d calls / %d regions, want 1 / 2", driver.updateCalls, driver.updateCount)
	}
}

type textureTestDriver struct {
	updateErr          error
	createdPixels      []byte
	externalDescriptor render.ExternalTextureDescriptor
	descriptor         render.TextureDescriptor
	destroyedTextures  int
	updateCalls        int
	updateCount        int
	externalRefreshes  int
	next               uint32
}

func (d *textureTestDriver) RendererInfo() render.RendererInfo { return render.RendererInfo{} }
func (d *textureTestDriver) BeginFrame(render.Color) error     { return nil }
func (d *textureTestDriver) SetViewport(render.Rect)           {}
func (d *textureTestDriver) Viewport() render.Rect             { return render.Rect{} }
func (d *textureTestDriver) SetBlend(render.BlendState) error  { return nil }
func (d *textureTestDriver) SetScissor(*render.Rect)           {}
func (d *textureTestDriver) CreateTexture(descriptor render.TextureDescriptor, pixels []byte) (render.TextureHandle, error) {
	if err := descriptor.Validate(pixels); err != nil {
		return render.TextureHandle{}, err
	}
	d.descriptor = descriptor
	d.createdPixels = append(d.createdPixels[:0], pixels...)
	d.next++
	return render.NewHandle[render.TextureResource](d.next, 1), nil
}
func (d *textureTestDriver) CreateExternalTexture(descriptor render.ExternalTextureDescriptor) (render.TextureHandle, error) {
	if err := descriptor.Validate(); err != nil {
		return render.TextureHandle{}, err
	}
	d.externalDescriptor = descriptor
	d.next++
	return render.NewHandle[render.TextureResource](d.next, 1), nil
}
func (d *textureTestDriver) RefreshExternalTexture(render.TextureHandle) error {
	d.externalRefreshes++
	return nil
}
func (d *textureTestDriver) UpdateTextures(updates []render.TextureUpdate) error {
	d.updateCalls++
	d.updateCount += len(updates)
	return d.updateErr
}
func (d *textureTestDriver) DestroyTexture(render.TextureHandle) error {
	d.destroyedTextures++
	return nil
}
func (d *textureTestDriver) DrawSprites(render.SpriteBatch) error { return nil }
func (d *textureTestDriver) DrawShapes(render.ShapeBatch) error   { return nil }
func (d *textureTestDriver) Present() error                       { return nil }
func (d *textureTestDriver) ResizeSurface(int, int) error         { return nil }
func (d *textureTestDriver) SetVSync(bool)                        {}
func (d *textureTestDriver) Destroy()                             {}

func TestDecodedTextureAddressingReachesDriverBeforeUpload(t *testing.T) {
	driver := &textureTestDriver{}
	device := rendertest.Activate(t, driver)
	texture := TextureFromOwnedImage(image.NewNRGBA(image.Rect(0, 0, 2, 2)), TextureOptions{Usage: ResourceUsageGPU, Mipmap: true, WrapU: render.TextureAddressRepeat, WrapV: render.TextureAddressMirror})
	defer texture.Dispose()
	if driver.next != 0 || !texture.Valid() {
		t.Fatal("CPU construction or validation invoked the driver")
	}
	if _, err := texture.RenderHandleFor(device); err != nil {
		t.Fatal(err)
	}
	if driver.next != 1 || driver.descriptor.WrapU != render.TextureAddressRepeat || driver.descriptor.WrapV != render.TextureAddressMirror || driver.descriptor.Filter != render.TextureFilterLinearMipmapLinear {
		t.Fatalf("sampler upload: count=%d descriptor=%+v", driver.next, driver.descriptor)
	}
}

func TestPagedTextureRestoresSparseOverlappingRegions(t *testing.T) {
	for _, format := range []render.TextureFormat{render.TextureFormatR8, render.TextureFormatRGBA8} {
		t.Run(format.Name(), func(t *testing.T) {
			const width, height = 1031, 137
			step := format.TexelBytes()
			texture := CreateEmptyTexture(width, height, format, TextureOptions{Usage: ResourceUsageDefault})
			defer texture.Dispose()
			want := make([]byte, width*height*step)
			updates := []TextureRegionUpdate{
				{X: 800, Y: 7, Width: 220, Height: 6, Pixels: bytes.Repeat([]byte{17}, 220*6*step)},
				{X: 980, Y: 8, Width: 48, Height: 1, Pixels: bytes.Repeat([]byte{214}, 48*step)},
				{X: width - 1, Y: height - 1, Width: 1, Height: 1, Pixels: bytes.Repeat([]byte{63}, step)},
			}
			for _, u := range updates {
				texture.UpdateRegions([]TextureRegionUpdate{u})
				for row := range u.Height {
					start := ((u.Y+row)*width + u.X) * step
					copy(want[start:], u.Pixels[row*u.Width*step:(row+1)*u.Width*step])
				}
			}
			if n := testing.AllocsPerRun(50, func() { texture.UpdateRegions(updates) }); n != 0 {
				t.Fatalf("warm updates allocated %g", n)
			}
			for range 2 {
				driver := &textureTestDriver{}
				device, err := render.NewDevice(driver)
				if err != nil {
					t.Fatal(err)
				}
				defer device.Destroy()
				scratch := acquireTextureUploadScratch(len(want))
				for i := range scratch.pixels {
					scratch.pixels[i] = 255
				}
				releaseTextureUploadScratch(scratch)
				if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || !bytes.Equal(want, driver.createdPixels) {
					t.Fatal("device recreation changed shadow pixels")
				}
			}
		})
	}
}

func TestNestedSubTexturesShareStorageAndSampler(t *testing.T) {
	options := TextureOptions{
		Usage: ResourceUsageDefault, Mipmap: true, PremultiplyAlpha: true, SRGB: true,
		WrapU: render.TextureAddressRepeat, WrapV: render.TextureAddressMirror,
	}
	base := TextureFromOwnedImage(image.NewRGBA(image.Rect(0, 0, 8, 4)), options)
	defer base.Dispose()
	view := NewSubTexture(base, 4, 2, 0, 0, .5, .5, 0)
	nested := NewSubTexture(view, 2, 1, 0, 0, .25, .25, 0)
	driver := &textureTestDriver{}
	device := rendertest.Activate(t, driver)
	for _, texture := range []*Texture{nested, view, base} {
		if handle, err := texture.RenderHandleFor(device); err != nil || !handle.Valid() || driver.next != 1 {
			t.Fatalf("atlas view failed to reuse the parent upload: %v", err)
		}
		if !texture.PremultipliedAlpha() || !texture.Mipmapped() || texture.MipLevels() != 4 ||
			texture.Format() != render.TextureFormatSRGBA8 || driver.descriptor.WrapU != options.WrapU || driver.descriptor.WrapV != options.WrapV ||
			texture.BatchKey() != base.BatchKey() {
			t.Fatal("atlas view lost backing texture properties")
		}
	}
}

func TestTextureUpdateFailureKeepsShadowAndOtherDevicesCurrent(t *testing.T) {
	broken := &textureTestDriver{updateErr: errors.New("upload failed")}
	healthy := &textureTestDriver{}
	texture := CreateTextureR8(1, 1, []byte{1}, TextureOptions{Usage: ResourceUsageDefault})
	defer texture.Dispose()
	for _, driver := range []*textureTestDriver{broken, healthy} {
		device, err := render.NewDevice(driver)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(device.Destroy)
		if _, err := texture.RenderHandleFor(device); err != nil {
			t.Fatal(err)
		}
	}
	updates := []TextureRegionUpdate{{Width: 1, Height: 1, Pixels: []byte{42}}}
	if err := texture.UpdateRegions(updates); !errors.Is(err, broken.updateErr) {
		t.Fatalf("update error = %v, want %v", err, broken.updateErr)
	}
	if healthy.updateCalls != 1 || texture.pix[0] != 42 {
		t.Fatal("failed update prevented another device or the CPU shadow from receiving the change")
	}
	broken.updateErr = nil
	if err := texture.UpdateRegions(updates); err != nil || broken.updateCalls != 2 {
		t.Fatalf("retry failed: %v", err)
	}
}
