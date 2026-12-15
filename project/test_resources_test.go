package project

import (
	"fmt"

	"github.com/onix-engine/onix/audio"
	"github.com/onix-engine/onix/graphics"
	imagecodec "github.com/onix-engine/onix/graphics/codec"
	graphicssvg "github.com/onix-engine/onix/graphics/codec/svg"
)

type testResourceFeature struct{}

func (testResourceFeature) ConfigureResources(context ResourceLoadContext, entries ResourceEntries) error {
	context.SetImageDecoder(testResourceFeature{})
	for _, entry := range entries.Audio {
		if _, err := audio.FormatFromPath(entry.Path); err != nil {
			return err
		}
		entry := entry
		if err := context.RegisterNamedResource("test-audio", entry.ID, ResourceRegistration[string]{
			Load: func() (string, error) {
				data, err := context.ReadFile(entry.Path)
				if err != nil {
					return "", err
				}
				return string(data), nil
			},
		}); err != nil {
			return fmt.Errorf("register audio %q: %w", entry.ID, err)
		}
	}
	return nil
}

func (testResourceFeature) DecodeImage(data []byte, name string, options graphics.TextureOptions) (*graphics.Texture, error) {
	extension := graphics.ImageExtension(name)
	if extension == graphicssvg.Extension {
		return graphicssvg.DecodeScaled[graphicssvg.DoubleRasterScale](data, options)
	}
	return imagecodec.DecodeRaster(data, extension, options)
}
