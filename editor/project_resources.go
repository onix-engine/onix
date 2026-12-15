package editor

import (
	"github.com/onix-engine/onix/audio/codec"
	"github.com/onix-engine/onix/font"
	fontwoff2 "github.com/onix-engine/onix/font/codec/woff2"
	"github.com/onix-engine/onix/graphics"
	imagecodec "github.com/onix-engine/onix/graphics/codec"
	"github.com/onix-engine/onix/graphics/codec/ontex"
	graphicssvg "github.com/onix-engine/onix/graphics/codec/svg"
	onixsvg "github.com/onix-engine/onix/images/svg"
	projectassets "github.com/onix-engine/onix/project/assets"
)

type editorResourceFeature = projectassets.Feature[
	editorImageDecoder,
	font.DecoderSet[font.SFNTDecoder, fontwoff2.Decoder],
	codec.DefaultDecoder,
]

type editorImageDecoder struct{}

func (editorImageDecoder) DecodeImage(data []byte, imagePath string, options graphics.TextureOptions) (*graphics.Texture, error) {
	extension := graphics.ImageExtension(imagePath)
	if t, claimed, err := ontex.DecodeContainer(data, extension, options); claimed {
		return t, err
	}
	if extension == graphicssvg.Extension {
		return graphicssvg.Decode(data, onixsvg.Options{}, options)
	}
	return imagecodec.DecodeRaster(data, extension, options)
}
