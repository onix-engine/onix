package onix

import (
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/launchimage"
)

func decodeLaunchLogo() (*graphics.Texture, error) {
	pixels, err := launchimage.Unpack(packedLaunchLogo)
	if err != nil {
		return nil, err
	}
	return graphics.TextureFromSharedImage(pixels, graphics.TextureOptions{Usage: graphics.ResourceUsageDefault, PremultiplyAlpha: true}), nil
}
