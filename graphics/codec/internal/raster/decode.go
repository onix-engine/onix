// Package raster adapts an individual image decoder without linking other formats.
package raster

import (
	"bytes"
	"image"
	"io"

	"github.com/onix-engine/onix/graphics"
)

func Decode(data []byte, options graphics.TextureOptions, decode func(io.Reader) (image.Image, error)) (*graphics.Texture, error) {
	im, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return graphics.TextureFromOwnedImage(im, options), nil
}
