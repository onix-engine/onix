package project

import (
	"fmt"

	"github.com/onix-engine/onix/audio"
	"github.com/onix-engine/onix/graphics"
	graphicsgif "github.com/onix-engine/onix/graphics/codec/gif"
	graphicsjpeg "github.com/onix-engine/onix/graphics/codec/jpeg"
	graphicspng "github.com/onix-engine/onix/graphics/codec/png"
	graphicssvg "github.com/onix-engine/onix/graphics/codec/svg"
)

type testResourceFeature struct{}

func (testResourceFeature) ConfigureResources(context ResourceLoadContext, entries ResourceEntries) error {
	context.SetImageDecoder(graphics.ImageDecoderSet[
		graphicssvg.Decoder,
		graphicsgif.Decoder,
		graphicsjpeg.Decoder,
		graphicspng.Decoder,
		graphics.NoImageDecoder,
	]{})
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
