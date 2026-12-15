package graphics

import (
	"path"
	"strings"

	"github.com/onix-engine/onix/internal/errutil"
)

// ImageDecoder decodes scene images. Generated implementations import only
// the codecs required by their project.
type ImageDecoder interface {
	DecodeImage([]byte, string, TextureOptions) (*Texture, error)
}

// ImageExtension normalizes the source name once for static dispatch.
func ImageExtension(name string) string {
	return strings.ToLower(path.Ext(name))
}

func UnsupportedImageFormat(extension string) error {
	return errutil.Quoted("unsupported image format ", extension)
}
