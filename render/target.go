package render

import "errors"

type RenderTargetColorFormat uint8

const (
	RenderTargetRGBA8 RenderTargetColorFormat = iota
	RenderTargetUint32
	RenderTargetR8
	// RenderTargetDepth exposes the depth attachment for sampling and allocates no color image.
	RenderTargetDepth
)

type RenderTargetDescriptor struct {
	Width       int
	Height      int
	ColorFormat RenderTargetColorFormat
	Depth       bool
	// SingleSample skips window MSAA for targets used for compositing and filtering.
	SingleSample bool
}

func (descriptor RenderTargetDescriptor) Validate() error {
	if !validTextureSize(descriptor.Width, descriptor.Height) {
		return errors.New("render: invalid render target dimensions")
	}
	if descriptor.ColorFormat > RenderTargetDepth {
		return errors.New("render: invalid render target color format")
	}
	if descriptor.ColorFormat == RenderTargetDepth && !descriptor.Depth {
		return errors.New("render: a depth-only target requires a depth attachment")
	}
	if descriptor.ColorFormat == RenderTargetR8 && descriptor.Depth {
		return errors.New("render: R8 render targets require no depth attachment")
	}
	return nil
}

// TexelBytes returns the byte size used by color attachment readback.
func (format RenderTargetColorFormat) TexelBytes() int {
	if format == RenderTargetR8 {
		return 1
	}
	return 4
}

type RenderTargetClear struct {
	Color      Color
	Depth      float32
	ClearColor bool
	ClearDepth bool
}

func flipRenderTargetRows(pixels []byte, stride, height int) {
	for top, bottom := 0, height-1; top < bottom; top, bottom = top+1, bottom-1 {
		topOffset := top * stride
		bottomOffset := bottom * stride
		for column := range stride {
			pixels[topOffset+column], pixels[bottomOffset+column] = pixels[bottomOffset+column], pixels[topOffset+column]
		}
	}
}

type RenderTargetDriver interface {
	CreateRenderTarget(RenderTargetDescriptor) (RenderTargetHandle, TextureHandle, error)
	ResizeRenderTarget(RenderTargetHandle, RenderTargetDescriptor) (TextureHandle, error)
	DestroyRenderTarget(RenderTargetHandle) error
	BeginRenderTarget(RenderTargetHandle, RenderTargetClear) error
	EndRenderTarget() error
}

type RenderTargetReadbackDriver interface {
	ReadRenderTarget(RenderTargetHandle, TextureRegion, []byte) error
}

// RenderTarget owns the offscreen attachments in its descriptor. Resize is
// deferred until the target is next used.
type RenderTarget struct {
	active      *Device
	residencies DeviceValues[targetResidency]
	descriptor  RenderTargetDescriptor
	disposed    bool
}

type targetResidency struct {
	handle     RenderTargetHandle
	color      TextureHandle
	descriptor RenderTargetDescriptor
}

func NewRenderTarget(descriptor RenderTargetDescriptor) (*RenderTarget, error) {
	if err := descriptor.Validate(); err != nil {
		return nil, err
	}
	return &RenderTarget{descriptor: descriptor}, nil
}

func (target *RenderTarget) Descriptor() RenderTargetDescriptor {
	if target == nil {
		return RenderTargetDescriptor{}
	}
	return target.descriptor
}

// Valid reports whether the target can be realized, without accessing a device.
func (target *RenderTarget) Valid() bool {
	return target != nil && !target.disposed && target.descriptor.Width > 0 && target.descriptor.Height > 0
}

func (target *RenderTarget) Size() (int, int) {
	descriptor := target.Descriptor()
	return descriptor.Width, descriptor.Height
}

func (target *RenderTarget) Resize(width, height int) bool {
	if target == nil || target.disposed || !validTextureSize(width, height) || target.descriptor.Width == width && target.descriptor.Height == height {
		return false
	}
	target.descriptor.Width = width
	target.descriptor.Height = height
	return true
}

func (target *RenderTarget) ColorTextureFor(device *Device) (TextureHandle, error) {
	if target != nil && target.descriptor.ColorFormat == RenderTargetDepth {
		return TextureHandle{}, errors.New("render: depth-only target has no color attachment")
	}
	return target.sampledTextureFor(device)
}

// DepthTextureFor returns the sampled image owned by a depth-only target.
func (target *RenderTarget) DepthTextureFor(device *Device) (TextureHandle, error) {
	if target == nil || target.descriptor.ColorFormat != RenderTargetDepth {
		return TextureHandle{}, errors.New("render: target has no sampleable depth attachment")
	}
	return target.sampledTextureFor(device)
}

func (target *RenderTarget) sampledTextureFor(device *Device) (TextureHandle, error) {
	value, _, err := target.realize(device)
	return value.color, err
}

// BeginFor allows one active pass per target, even across different devices.
func (target *RenderTarget) BeginFor(device *Device, clear RenderTargetClear) error {
	if target != nil && target.active.Driver() != nil {
		return errors.New("render: render target is already active")
	}
	value, driver, err := target.realize(device)
	if err != nil {
		return err
	}
	if err := driver.BeginRenderTarget(value.handle, clear); err != nil {
		return err
	}
	target.active = device
	return nil
}

func (target *RenderTarget) End() error {
	if target == nil || target.disposed || target.active == nil {
		return errors.New("render: render target is not active")
	}
	driver, ok := target.active.Driver().(RenderTargetDriver)
	if !ok {
		return errors.New("render: current driver does not support render targets")
	}
	err := driver.EndRenderTarget()
	if err == nil {
		target.active = nil
	}
	return err
}

func (desc RenderTargetDescriptor) validateReadback(region TextureRegion, length int) error {
	if desc.ColorFormat == RenderTargetDepth {
		return errors.New("render: color readback requires a color attachment")
	}
	if !region.validBytes(desc.ColorFormat.TexelBytes(), length) ||
		region.X > desc.Width-region.Width || region.Y > desc.Height-region.Height {
		return errors.New("render: invalid render target readback region or destination size")
	}
	return nil
}

func (target *RenderTarget) ReadFor(device *Device, region TextureRegion, destination []byte) error {
	if err := target.Descriptor().validateReadback(region, len(destination)); err != nil {
		return err
	}
	value, owner, err := target.realize(device)
	if err != nil {
		return err
	}
	driver, ok := owner.(RenderTargetReadbackDriver)
	if !ok {
		return errors.New("render: current driver does not support render target readback")
	}
	return driver.ReadRenderTarget(value.handle, region, destination)
}

func (target *RenderTarget) Dispose() error {
	if target == nil || target.disposed {
		return nil
	}
	target.disposed = true
	if err := target.residencies.Release(func(device *Device, value targetResidency) error {
		return device.Driver().(RenderTargetDriver).DestroyRenderTarget(value.handle)
	}); err != nil {
		target.disposed = false
		return err
	}
	target.active = nil
	return nil
}

func (target *RenderTarget) realize(device *Device) (targetResidency, RenderTargetDriver, error) {
	if target == nil {
		return targetResidency{}, nil, errors.New("render: nil render target")
	}
	if target.disposed {
		return targetResidency{}, nil, errors.New("render: render target is disposed")
	}
	if err := target.descriptor.Validate(); err != nil {
		return targetResidency{}, nil, err
	}
	driver, ok := device.Driver().(RenderTargetDriver)
	if !ok {
		return targetResidency{}, nil, errors.New("render: current driver does not support render targets")
	}
	value, resident := target.residencies.Get(device)
	if !resident {
		handle, color, err := driver.CreateRenderTarget(target.descriptor)
		if err != nil {
			return targetResidency{}, nil, err
		}
		if !handle.Valid() || !color.Valid() {
			if handle.Valid() {
				_ = driver.DestroyRenderTarget(handle)
			}
			return targetResidency{}, nil, errors.New("render: driver created an invalid render target")
		}
		value = targetResidency{handle, color, target.descriptor}
		target.residencies.Set(device, value)
		return value, driver, nil
	}
	if value.descriptor == target.descriptor {
		return value, driver, nil
	}
	color, err := driver.ResizeRenderTarget(value.handle, target.descriptor)
	if err != nil {
		return targetResidency{}, nil, err
	}
	if !color.Valid() {
		return targetResidency{}, nil, errors.New("render: driver resized a render target without a color texture")
	}
	value.color, value.descriptor = color, target.descriptor
	target.residencies.Set(device, value)
	return value, driver, nil
}
