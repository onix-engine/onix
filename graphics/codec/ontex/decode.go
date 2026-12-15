package ontex

import (
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/texcontainer"
)

// DecodeContainer checks the payload before dispatching by extension. A claimed
// container never falls through to the source decoder, even if it is corrupt.
func DecodeContainer(data []byte, extension string, options graphics.TextureOptions) (*graphics.Texture, bool, error) {
	if !texcontainer.Encoded(data) {
		if extension == Extension {
			return nil, true, errMagic
		}
		return nil, false, nil
	}
	tex, err := decodePayload(data, options)
	return tex, true, err
}

// Decode owns the payload so the resource package can be released immediately.
func Decode(data []byte, options graphics.TextureOptions) (*graphics.Texture, error) {
	tex, _, err := DecodeContainer(data, Extension, options)
	return tex, err
}

func decodePayload(data []byte, options graphics.TextureOptions) (*graphics.Texture, error) {
	image, err := readHeader(data)
	if err != nil {
		return nil, err
	}
	descriptor := image.descriptor()
	descriptor.Format = descriptor.Format.SRGBVariant(options.SRGB)
	descriptor.Mipmap = options.Mipmap
	descriptor.WrapU, descriptor.WrapV = options.WrapU, options.WrapV
	return graphics.TextureFromCompressed(descriptor, image.Data)
}
