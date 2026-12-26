//go:build wechat

package graphics

import (
	"syscall/js"

	"github.com/onix-engine/onix/render"
)

// CreateWeChatImageTexture uploads a decoded, straight-alpha platform image
// without keeping a CPU copy. A nil result requests normal byte decoding.
func CreateWeChatImageTexture(device *render.Device, image js.Value, options TextureOptions) *Texture {
	if device == nil || !image.Truthy() || options.Usage != ResourceUsageGPU || options.PremultiplyAlpha || options.SRGB {
		return nil
	}
	driver, ok := device.Driver().(interface {
		CreateImageTexture(render.TextureDescriptor, js.Value) render.TextureHandle
	})
	if !ok {
		return nil
	}
	width, height := image.Get("width").Int(), image.Get("height").Int()
	filter := render.TextureFilterLinear
	if options.Mipmap && render.MipLevels(width, height) > 1 {
		filter = render.TextureFilterLinearMipmapLinear
	}
	handle := driver.CreateImageTexture(render.TextureDescriptor{
		Width: width, Height: height, Filter: filter, Format: render.TextureFormatRGBA8,
		WrapU: options.WrapU, WrapV: options.WrapV, Levels: 1,
	}, image)
	if !handle.Valid() {
		return nil
	}
	texture := newTexture(width, height, render.TextureFormatRGBA8, nil, options)
	texture.deviceValues().Set(device, handle)
	return texture
}
