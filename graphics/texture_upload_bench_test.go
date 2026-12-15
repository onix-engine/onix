package graphics

import (
	"testing"

	"github.com/onix-engine/onix/render"
)

func BenchmarkCompactTextureUpload(b *testing.B) {
	for _, format := range []render.TextureFormat{render.TextureFormatR8, render.TextureFormatRGBA8} {
		b.Run(format.Name(), func(b *testing.B) {
			driver := &textureTestDriver{}
			device, err := render.NewDevice(driver)
			if err != nil {
				b.Fatal(err)
			}
			defer device.Destroy()
			texture := CreateEmptyTexture(1024, 1024, format, TextureOptions{Usage: ResourceUsageDefault})
			defer texture.Dispose()
			texture.pix = []byte{173}
			if _, err := texture.RenderHandleFor(device); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if err := texture.destroyHandle(); err != nil {
					b.Fatal(err)
				}
				if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() {
					b.Fatal(uploadErr)
				}
			}
		})
	}
}
