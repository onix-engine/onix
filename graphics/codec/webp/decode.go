package webp

import (
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/internal/raster"
	"github.com/onix-engine/onix/images/webp"
)

const Extension = ".webp"

func Decode(data []byte, options graphics.TextureOptions) (*graphics.Texture, error) {
	return raster.Decode(data, options, webp.Decode)
}
