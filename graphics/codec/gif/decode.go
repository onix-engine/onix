package gif

import (
	stdgif "image/gif"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/internal/raster"
)

const Extension = ".gif"

func Decode(data []byte, options graphics.TextureOptions) (*graphics.Texture, error) {
	return raster.Decode(data, options, stdgif.Decode)
}
