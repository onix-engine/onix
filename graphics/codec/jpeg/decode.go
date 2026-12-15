package jpeg

import (
	stdjpeg "image/jpeg"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/internal/raster"
)

const Extension = ".jpg"

func Decode(data []byte, options graphics.TextureOptions) (*graphics.Texture, error) {
	return raster.Decode(data, options, stdjpeg.Decode)
}
