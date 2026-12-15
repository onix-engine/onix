// Package codec groups the built-in raster formats for tools and projects
// that enable all of them. Generated applications import individual codecs.
package codec

import (
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/gif"
	"github.com/onix-engine/onix/graphics/codec/jpeg"
	"github.com/onix-engine/onix/graphics/codec/png"
	"github.com/onix-engine/onix/graphics/codec/webp"
)

type RasterDecoder struct{}

func (RasterDecoder) DecodeImage(data []byte, name string, options graphics.TextureOptions) (*graphics.Texture, error) {
	return DecodeRaster(data, graphics.ImageExtension(name), options)
}

func DecodeRaster(data []byte, extension string, options graphics.TextureOptions) (*graphics.Texture, error) {
	switch extension {
	case gif.Extension:
		return gif.Decode(data, options)
	case jpeg.Extension, ".jpeg":
		return jpeg.Decode(data, options)
	case png.Extension:
		return png.Decode(data, options)
	case webp.Extension:
		return webp.Decode(data, options)
	}
	return nil, graphics.UnsupportedImageFormat(extension)
}
