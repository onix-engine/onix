package graphics

import (
	"errors"
	"sync/atomic"

	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/render"
)

var (
	errTextureDevice    = errors.New("graphics: texture has no CPU payload for this device")
	textureBatchCounter atomic.Uint64
)

type Texture struct {
	pages              *texturePages
	externalDevice     *render.Device
	renderTarget       *render.RenderTarget
	source             *Texture
	colorOwner         *colorTextureEntry
	residencies        render.DeviceValues[render.TextureHandle]
	updates            []render.TextureUpdate
	pix                []byte
	Width              int
	contentRevision    uint64
	OffsetX            int
	SourceHeight       int
	geometryRevision   uint64
	SourceWidth        int
	Height             int
	batchKey           uint64
	OffsetY            int
	mipLevels          int
	MaxV               float32
	rasterScaleY       float32
	U, V               float32
	Angle              float32
	MaxU               float32
	rasterScaleX       float32
	mipmap             bool
	usage              ResourceUsage
	format             render.TextureFormat
	wrapU              render.TextureAddressMode
	premultipliedAlpha bool
	hasASTCVariant     bool
	zeroInitialized    bool
	wrapV              render.TextureAddressMode
}

var textureRevision atomic.Uint64

// TextureRevision signals that per-texture dependencies may have changed.
// Content updates do not necessarily invalidate retained geometry.
func TextureRevision() uint64 { return textureRevision.Load() }

// ContentRevision is shared by atlas views of the same backing texture.
func (t *Texture) ContentRevision() uint64 {
	if base := t.baseTexture(); base != nil {
		return max(t.contentRevision, base.contentRevision)
	}
	return 0
}

// GeometryRevision changes when logical bounds or resource lifetime change.
// Pixel updates preserve this revision, including external surface refreshes.
func (t *Texture) GeometryRevision() uint64 {
	if base := t.baseTexture(); base != nil {
		return max(t.geometryRevision, base.geometryRevision)
	}
	return 0
}

// DynamicContent identifies textures produced outside the retained paint
// lifecycle. Their consumers must be redrawn even without component writes.
func (t *Texture) DynamicContent() bool {
	base := t.baseTexture()
	return base != nil && (base.externalDevice != nil || base.renderTarget != nil)
}

// CreateTextureFromExternal imports a platform-owned surface without copying
// pixels through Go memory. The device driver must implement
// render.ExternalTextureDriver.
func CreateTextureFromExternal(device *render.Device, descriptor render.ExternalTextureDescriptor) (*Texture, error) {
	if err := descriptor.Validate(); err != nil {
		return nil, err
	}
	driver, ok := device.Driver().(render.ExternalTextureDriver)
	if !ok {
		return nil, errors.New("graphics: render driver cannot import external textures")
	}
	handle, err := driver.CreateExternalTexture(descriptor)
	if err != nil {
		return nil, err
	}
	if !handle.Valid() {
		return nil, errors.New("graphics: render driver returned an invalid external texture")
	}
	texture := newTexture(descriptor.Width, descriptor.Height, render.TextureFormatRGBA8, nil, TextureOptions{Usage: ResourceUsageGPU})
	texture.externalDevice = device
	texture.deviceValues().Set(texture.externalDevice, handle)
	return texture, nil
}

// CreateTextureFromRenderTarget exposes a target color attachment to 2D/UI
// rendering without transferring ownership of the attachment. Construction is
// CPU-only; RenderHandleFor realizes the attachment on the supplied device.
func CreateTextureFromRenderTarget(target *render.RenderTarget) (*Texture, error) {
	if target == nil {
		return nil, errors.New("graphics: nil render target")
	}
	if !target.Valid() {
		return nil, errors.New("graphics: invalid render target")
	}
	descriptor := target.Descriptor()
	if descriptor.ColorFormat == render.RenderTargetUint32 {
		return nil, errors.New("graphics: integer render targets cannot be sampled as canvas textures")
	}
	texture := newTexture(descriptor.Width, descriptor.Height, render.TextureFormatRGBA8, nil, TextureOptions{Usage: ResourceUsageGPU})
	texture.renderTarget = target
	if descriptor.ColorFormat == render.RenderTargetR8 {
		texture.format = render.TextureFormatR8
	}
	return texture, nil
}

// RefreshExternal marks a newly produced version of an imported surface ready
// for rendering. The native texture handle and graphics.Texture remain stable.
func (t *Texture) RefreshExternal() error {
	if t == nil || t.externalDevice == nil || t.externalDevice.Driver() == nil {
		return errors.New("graphics: invalid external texture refresh")
	}
	t.contentRevision = textureRevision.Add(1)
	handle, valid := t.deviceValues().Get(t.externalDevice)
	if !valid {
		return errors.New("graphics: invalid external texture refresh")
	}
	driver, ok := t.externalDevice.Driver().(render.ExternalTextureDriver)
	if !ok {
		return errors.New("graphics: render driver cannot refresh external textures")
	}
	return driver.RefreshExternalTexture(handle)
}

// CreateTextureR8 adopts a single channel of unorm pixels.
func CreateTextureR8(width, height int, pixels []byte, options TextureOptions) *Texture {
	if len(pixels) == 0 || len(pixels) != render.TextureFormatR8.LevelSize(width, height) {
		width, height, pixels = 0, 0, nil
	}
	return newTexture(width, height, render.TextureFormatR8, pixels, options)
}

// CreateEmptyTexture retains only the updated regions of its zero-filled CPU
// shadow. The first upload expands it into a temporary full-size payload.
func CreateEmptyTexture(width, height int, format render.TextureFormat, options TextureOptions) *Texture {
	if format.TexelBytes() == 0 || format.LevelSize(width, height) == 0 {
		width, height = 0, 0
	}
	t := newTexture(width, height, format, nil, options)
	t.zeroInitialized = width > 0
	return t
}

func newTexture(width, height int, format render.TextureFormat, pixels []byte, options TextureOptions) *Texture {
	if options.SRGB {
		format = format.SRGBVariant(true)
	}
	return &Texture{
		Width: width, Height: height, SourceWidth: width, SourceHeight: height,
		MaxU: 1, MaxV: 1, batchKey: nextTextureBatchKey(),
		mipmap: options.Mipmap, usage: options.Usage, wrapU: options.WrapU, wrapV: options.WrapV,
		premultipliedAlpha: options.PremultiplyAlpha, format: format, pix: pixels,
	}
}

// Format reports the texture's texel layout.
func (t *Texture) Format() render.TextureFormat {
	if t == nil {
		return render.TextureFormatRGBA8
	}
	return t.baseTexture().format
}

func (t *Texture) Dispose() error {
	if t == nil {
		return nil
	}
	t.contentRevision = textureRevision.Add(1)
	t.geometryRevision = t.contentRevision
	if t.source != nil {
		t.source = nil
		t.Width = 0
		t.Height = 0
		return nil
	}
	if t.renderTarget != nil {
		t.renderTarget = nil
		t.Width = 0
		t.Height = 0
		return nil
	}
	if err := t.destroyHandle(); err != nil {
		return err
	}
	t.Width = 0
	t.Height = 0
	t.pix, t.pages = nil, nil
	t.hasASTCVariant = false
	t.zeroInitialized = false
	t.updates = nil
	t.externalDevice = nil
	return nil
}

type TextureRegionUpdate struct {
	Pixels []byte
	X      int
	Y      int
	Width  int
	Height int
}

// UpdateRegions validates the entire batch before modifying the CPU shadow.
// A driver error leaves any retained CPU shadow ready for retry.
func (t *Texture) UpdateRegions(updates []TextureRegionUpdate) error {
	base := t.baseTexture()
	if len(updates) == 0 {
		return nil
	}
	if base == nil || base.externalDevice != nil || base.renderTarget != nil {
		return errors.New("graphics: texture cannot be updated")
	}
	// Packaged mip chains are immutable, including their decoded RGBA fallback.
	texelBytes := base.format.TexelBytes()
	if texelBytes == 0 || base.mipLevels != 0 {
		return errors.New("graphics: immutable texture payload")
	}
	pixelCount := len(base.pix)
	for _, update := range updates {
		if update.X < 0 || update.Y < 0 || update.Width <= 0 || update.Height <= 0 ||
			update.X > base.Width-update.Width || update.Y > base.Height-update.Height ||
			len(update.Pixels) != update.Width*update.Height*texelBytes {
			return errors.New("graphics: invalid texture region")
		}
		pixelCount = max(pixelCount, ((update.Y+update.Height-1)*base.Width+update.X+update.Width)*texelBytes)
	}

	wasResident := base.deviceValues().Resident()
	if !base.usage.Has(ResourceUsageCPU) && len(base.pix) == 0 && !base.zeroInitialized && !wasResident {
		return errTextureDevice
	}
	base.contentRevision = textureRevision.Add(1)
	retainPixels := base.usage.Has(ResourceUsageCPU) || !wasResident
	if retainPixels && base.zeroInitialized && base.payloadBytes() > 4*texturePageBytes {
		if base.pages == nil {
			base.pages = new(texturePages)
		}
		base.pages.update(updates, base.Width*texelBytes, texelBytes, pixelCount)
	} else if retainPixels {
		if !base.zeroInitialized {
			pixelCount = base.Width * base.Height * texelBytes
		}
		if pixelCount > cap(base.pix) {
			pixels := make([]byte, pixelCount, min(base.payloadBytes(), max(pixelCount, 2*cap(base.pix))))
			copy(pixels, base.pix)
			base.pix = pixels
		} else {
			base.pix = base.pix[:pixelCount]
		}
		for _, update := range updates {
			// Generated rasters already write the shared CPU shadow. Only the
			// driver upload is needed when source and destination rows coincide.
			if update.Width == base.Width && &base.pix[update.Y*base.Width*texelBytes] == &update.Pixels[0] {
				continue
			}
			rowSize := update.Width * texelBytes
			for row := range update.Height {
				dstOffset := ((update.Y+row)*base.Width + update.X) * texelBytes
				srcOffset := row * rowSize
				copy(base.pix[dstOffset:dstOffset+rowSize], update.Pixels[srcOffset:srcOffset+rowSize])
			}
		}
	}

	if !wasResident {
		return nil
	}
	var firstErr error
	base.deviceValues().Each(func(device *render.Device, handle render.TextureHandle) error {
		if len(base.updates) == 0 {
			base.updates = reuse.Resize(base.updates, len(updates))
			for i, u := range updates {
				base.updates[i] = render.TextureUpdate{
					Texture: handle, Pixels: u.Pixels,
					Region: render.TextureRegion{X: u.X, Y: u.Y, Width: u.Width, Height: u.Height},
				}
			}
		} else {
			// Regions and pixels are shared across all live devices.
			for i := range base.updates {
				base.updates[i].Texture = handle
			}
		}
		if err := device.Driver().UpdateTextures(base.updates); err != nil && firstErr == nil {
			firstErr = err
		}
		return nil
	})
	clear(base.updates)
	base.updates = base.updates[:0]
	if firstErr == nil && !base.usage.Has(ResourceUsageCPU) {
		base.pix, base.pages = nil, nil
	}
	return firstErr
}

// Valid reports whether the texture has source data or a live device residency.
func (t *Texture) Valid() bool {
	return t.valid(nil, true)
}

func (t *Texture) ValidFor(device *render.Device) bool {
	return t.valid(device, false)
}

func (t *Texture) valid(device *render.Device, anyDevice bool) bool {
	base := t.baseTexture()
	if base == nil {
		return false
	}
	if base.renderTarget != nil {
		if !base.renderTarget.Valid() {
			return false
		}
		base.syncTargetSize()
		return true
	}
	if base.Width <= 0 || base.Height <= 0 {
		return false
	}
	if base.hasPixelPayload() {
		return true
	}
	if anyDevice {
		return base.deviceValues().Resident()
	}
	handle, ok := base.deviceValues().Get(device)
	return ok && handle.Valid()
}

func (t *Texture) hasPixelPayload() bool {
	return t.zeroInitialized || len(t.pix) > 0 && len(t.pix) == t.payloadBytes()
}

// payloadLevels reports how many mip levels the CPU payload holds. Uncompressed
// textures hold exactly one, because the device generates the chain; compressed
// textures ship a prebuilt chain.
func (t *Texture) payloadLevels() int {
	if t.format.Compressed() {
		return max(t.mipLevels, 1)
	}
	return 1
}

// payloadBytes reports the encoded size of the texture's CPU pixel payload.
func (t *Texture) payloadBytes() int {
	return t.format.PayloadSize(t.Width, t.Height, t.payloadLevels(), t.hasASTCVariant)
}

// MipLevels reports the depth the uploaded texture will have. It differs from
// payloadLevels for uncompressed textures, whose chain the device builds.
func (t *Texture) MipLevels() int {
	if t == nil {
		return 0
	}
	base := t.baseTexture()
	if base.mipLevels > 0 {
		return base.mipLevels
	}
	if base.mipmap {
		return render.MipLevels(base.Width, base.Height)
	}
	return 1
}

func (t *Texture) BatchKey() uint64 {
	if t == nil {
		return 0
	}
	return t.batchKey
}

func (t *Texture) PremultipliedAlpha() bool {
	base := t.baseTexture()
	return base != nil && base.premultipliedAlpha
}

func (t *Texture) Mipmapped() bool {
	base := t.baseTexture()
	return base != nil && base.mipmap
}

func NewSubTexture(parent *Texture, width, height int, u, v, maxU, maxV, angle float32) *Texture {
	texture := &Texture{
		Width:        width,
		Height:       height,
		SourceWidth:  width,
		SourceHeight: height,
		U:            u,
		V:            v,
		MaxU:         maxU,
		MaxV:         maxV,
		Angle:        angle,
	}
	if parent == nil {
		texture.batchKey = nextTextureBatchKey()
	} else {
		texture.batchKey = parent.batchKey
		texture.source = parent
	}
	return texture
}

// SetSourceRect records the untrimmed logical size and the trimmed frame offset.
// Atlas formats use this information to draw packed sprites without stretching
// the cropped pixels across the original sprite bounds.
func (t *Texture) SetSourceRect(width, height, offsetX, offsetY int) {
	if t == nil {
		return
	}
	t.contentRevision = textureRevision.Add(1)
	t.geometryRevision = t.contentRevision
	if width <= 0 {
		width = t.Width
	}
	if height <= 0 {
		height = t.Height
	}
	t.SourceWidth = width
	t.SourceHeight = height
	t.OffsetX = offsetX
	t.OffsetY = offsetY
	t.rasterScaleX = 0
	t.rasterScaleY = 0
}

// SetLogicalSize records the layout size of a higher-resolution texture.
// Unlike SetSourceRect, it preserves the complete texture as drawable content.
func (t *Texture) SetLogicalSize(width, height int) {
	if t == nil {
		return
	}
	t.contentRevision = textureRevision.Add(1)
	t.geometryRevision = t.contentRevision
	if width <= 0 {
		width = t.Width
	}
	if height <= 0 {
		height = t.Height
	}
	t.SourceWidth = width
	t.SourceHeight = height
	t.OffsetX = 0
	t.OffsetY = 0
	if t.Width > 0 {
		t.rasterScaleX = float32(t.Width) / float32(width)
	}
	if t.Height > 0 {
		t.rasterScaleY = float32(t.Height) / float32(height)
	}
}

func (t *Texture) Trimmed() bool {
	return t != nil && (t.OffsetX != 0 || t.OffsetY != 0 || t.SourceWidth != t.packedLogicalWidth() || t.SourceHeight != t.packedLogicalHeight())
}

// RasterScale returns the physical pixels represented by one logical texture unit.
func (t *Texture) RasterScale() (x, y float32) {
	if t == nil {
		return 1, 1
	}
	x, y = t.rasterScaleX, t.rasterScaleY
	if x <= 0 {
		x = 1
	}
	if y <= 0 {
		y = 1
	}
	return x, y
}

func (t *Texture) packedLogicalWidth() int {
	if t == nil {
		return 0
	}
	scale, _ := t.RasterScale()
	return int(float32(t.Width)/scale + .5)
}

func (t *Texture) packedLogicalHeight() int {
	if t == nil {
		return 0
	}
	_, scale := t.RasterScale()
	return int(float32(t.Height)/scale + .5)
}

func (t *Texture) LogicalWidth() int {
	if t == nil {
		return 0
	}
	if t.SourceWidth > 0 {
		return t.SourceWidth
	}
	return t.Width
}

func (t *Texture) LogicalHeight() int {
	if t == nil {
		return 0
	}
	if t.SourceHeight > 0 {
		return t.SourceHeight
	}
	return t.Height
}

func (t *Texture) syncTargetSize() {
	descriptor := t.renderTarget.Descriptor()
	if t.Width != descriptor.Width || t.Height != descriptor.Height {
		t.Width, t.Height = descriptor.Width, descriptor.Height
		t.SourceWidth, t.SourceHeight = descriptor.Width, descriptor.Height
		t.contentRevision = textureRevision.Add(1)
		t.geometryRevision = t.contentRevision
	}
}

func (t *Texture) RenderHandleFor(device *render.Device) (render.TextureHandle, error) {
	t = t.baseTexture()
	if t == nil {
		return render.TextureHandle{}, ErrUploadUnavailable
	}
	if t.renderTarget != nil {
		t.syncTargetSize()
		return t.renderTarget.ColorTextureFor(device)
	}
	return residentHandle(device, t.deviceValues(), t.upload)
}

func (t *Texture) upload(driver render.Driver) (render.TextureHandle, error) {
	size := t.payloadBytes()
	if !t.usage.Has(ResourceUsageGPU) || size == 0 {
		return render.TextureHandle{}, ErrUploadUnavailable
	}
	if !t.zeroInitialized && len(t.pix) != size {
		return render.TextureHandle{}, errTextureDevice
	}
	// A mipmap sampler filter is only valid when the texture actually has a
	// chain; asking for one on a single-level texture samples undefined data.
	filter := render.TextureFilterLinear
	if t.mipmap && t.MipLevels() > 1 {
		filter = render.TextureFilterLinearMipmapLinear
	}
	pixels := t.pix
	if t.zeroInitialized && len(pixels) < size {
		scratch := acquireTextureUploadScratch(size)
		defer releaseTextureUploadScratch(scratch)
		pixels = scratch.pixels
		if t.pages != nil {
			t.pages.restore(pixels)
		} else {
			copy(pixels, t.pix)
			clear(pixels[len(t.pix):])
		}
	}
	descriptor := render.TextureDescriptor{
		WrapU: t.wrapU, WrapV: t.wrapV,
		Width:  t.Width,
		Height: t.Height,
		Filter: filter,
		Format: t.format,
		Levels: t.payloadLevels(),
	}
	if t.hasASTCVariant {
		pixels = t.selectTextureVariant(driver, &descriptor)
	}
	handle, err := driver.CreateTexture(descriptor, pixels)
	if err != nil {
		return render.TextureHandle{}, err
	}
	if !handle.Valid() {
		return render.TextureHandle{}, ErrUploadUnavailable
	}
	t.format = descriptor.Format
	if !t.usage.Has(ResourceUsageCPU) {
		t.pix, t.pages = nil, nil
		t.hasASTCVariant = false
		t.zeroInitialized = false
	}
	return handle, nil
}

func (t *Texture) destroyHandle() error {
	return t.deviceValues().Release(func(device *render.Device, handle render.TextureHandle) error {
		return device.Driver().DestroyTexture(handle)
	})
}

func (t *Texture) baseTexture() *Texture {
	if t == nil || t.source == nil {
		return t
	}
	return t.source.baseTexture()
}

func nextTextureBatchKey() uint64 {
	return textureBatchCounter.Add(1)
}
