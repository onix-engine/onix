package svg

import (
	"bytes"
	"errors"

	"github.com/onix-engine/onix/graphics"
	onixsvg "github.com/onix-engine/onix/images/svg"
)

const Extension = ".svg"

func Decode(data []byte, renderOptions onixsvg.Options, options graphics.TextureOptions) (*graphics.Texture, error) {
	document, err := onixsvg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return renderDocument(document, renderOptions, options)
}

// RasterScale selects a physical resolution multiplier from intrinsic dimensions.
// The texture keeps the SVG's intrinsic size as its logical sprite size.
type RasterScale interface {
	SVGTextureRasterScale(width, height int) int
}

// DoubleRasterScale rasterizes SVG textures at twice their logical dimensions.
type DoubleRasterScale struct{}

func (DoubleRasterScale) SVGTextureRasterScale(_, _ int) int { return 2 }

// DecodeScaled chooses a physical resolution and enables mipmaps for minification.
func DecodeScaled[S RasterScale](data []byte, options graphics.TextureOptions) (*graphics.Texture, error) {
	document, err := onixsvg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var selector S
	return RenderScaled(document, selector, options)
}

// RenderScaled rasterizes a parsed SVG using the supplied scale selector.
// The mipmapped texture retains the document's intrinsic logical dimensions.
func RenderScaled[S RasterScale](document *onixsvg.Document, selector S, options graphics.TextureOptions) (*graphics.Texture, error) {
	if document == nil {
		return nil, errors.New("svg: document is nil")
	}
	width, height := int(document.Width+0.5), int(document.Height+0.5)
	scale := selector.SVGTextureRasterScale(width, height)
	if scale < 1 {
		return nil, errors.New("svg: raster scale must be at least 1")
	}
	options.Mipmap = true
	if scale == 1 {
		return renderDocument(document, onixsvg.Options{}, options)
	}
	texture, err := renderDocument(document, onixsvg.Options{Width: width * scale, Height: height * scale}, options)
	if err != nil {
		return nil, err
	}
	texture.SetLogicalSize(width, height)
	return texture, nil
}

func renderDocument(document *onixsvg.Document, renderOptions onixsvg.Options, options graphics.TextureOptions) (*graphics.Texture, error) {
	im, err := document.Render(renderOptions)
	if err != nil {
		return nil, err
	}
	if !options.PremultiplyAlpha {
		extendTransparentColors(im)
	}
	return graphics.TextureFromOwnedImage(im, options), nil
}
