package assets

import (
	"github.com/onix-engine/onix/audio/codec"
	"github.com/onix-engine/onix/font"
	fontwoff2 "github.com/onix-engine/onix/font/codec/woff2"
	imagecodec "github.com/onix-engine/onix/graphics/codec"
)

// DefaultResourceFeature is the standard decoder bundle used by projects
// whose resource packages use the built-in asset formats.
type DefaultResourceFeature = Feature[
	imagecodec.RasterDecoder,
	font.DecoderSet[font.SFNTDecoder, fontwoff2.Decoder],
	codec.DefaultDecoder,
]
