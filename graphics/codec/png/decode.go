package png

import (
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/internal/raster"
	onixpng "github.com/onix-engine/onix/images/png"
)

const Extension = ".png"

func Decode(data []byte, options graphics.TextureOptions) (*graphics.Texture, error) {
	return raster.Decode(data, options, onixpng.Decode)
}
