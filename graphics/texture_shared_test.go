package graphics

import (
	"bytes"
	"image"
	"testing"

	"github.com/onix-engine/onix/render"
)

type sharedImageDriver struct {
	updated []byte
	textureTestDriver
	lastHandle render.TextureHandle
}

func (d *sharedImageDriver) UpdateTextures(updates []render.TextureUpdate) error {
	for _, update := range updates {
		d.lastHandle = update.Texture
		d.updated = append(d.updated[:0], update.Pixels...)
	}
	return nil
}

func TestSharedImageUpdatesEveryDeviceAndRestoresPixels(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 8, 4))
	texture := TextureFromSharedImage(im, TextureOptions{Usage: ResourceUsageDefault})
	defer texture.Dispose()
	if &texture.pix[0] != &im.Pix[0] {
		t.Fatal("shared image copied its CPU shadow")
	}
	var drivers [3]sharedImageDriver
	for index := range 2 {
		drivers[index].next = uint32(index)
		device, err := render.NewDevice(&drivers[index])
		if err != nil {
			t.Fatal(err)
		}
		defer device.Destroy()
		if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() {
			t.Fatal("initial shared image upload failed")
		}
	}
	for index := range im.Pix {
		im.Pix[index] = byte(index*37 + 1)
	}
	updates := []TextureRegionUpdate{{Width: 8, Height: 4, Pixels: im.Pix}}
	if err := texture.UpdateRegions(updates); err != nil {
		t.Fatal(err)
	}
	for index := range 2 {
		if drivers[index].lastHandle != render.NewHandle[render.TextureResource](uint32(index+1), 1) {
			t.Fatalf("update used the wrong handle for device %d", index)
		}
		if !bytes.Equal(drivers[index].updated, im.Pix) {
			t.Fatal("shared image did not update every resident device")
		}
	}
	device, err := render.NewDevice(&drivers[2])
	if err != nil {
		t.Fatal(err)
	}
	defer device.Destroy()
	if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || !bytes.Equal(drivers[2].createdPixels, im.Pix) {
		t.Fatal("replacement device did not restore current shared pixels")
	}
	if allocs := testing.AllocsPerRun(100, func() { texture.UpdateRegions(updates) }); allocs != 0 {
		t.Fatalf("warm shared image update allocated %g times", allocs)
	}
}

func TestSharedImageNormalizesSubimagesAndPreservesSnapshotConstructor(t *testing.T) {
	base := image.NewRGBA(image.Rect(-3, 4, 13, 14))
	for index := range base.Pix {
		base.Pix[index] = byte(index)
	}
	im := base.SubImage(image.Rect(0, 6, 8, 10)).(*image.RGBA)
	texture := TextureFromSharedImage(im, TextureOptions{Usage: ResourceUsageDefault})
	defer texture.Dispose()
	for y := range im.Rect.Dy() {
		offset := im.PixOffset(im.Rect.Min.X, im.Rect.Min.Y+y)
		if !bytes.Equal(texture.pix[y*32:(y+1)*32], im.Pix[offset:offset+32]) {
			t.Fatal("subimage upload included surrounding pixels or padding")
		}
	}
	im = image.NewRGBA(image.Rect(0, 0, 2, 2))
	snapshot := TextureFromImage(im, TextureOptions{Usage: ResourceUsageDefault})
	defer snapshot.Dispose()
	im.Pix[0] = 231
	if snapshot.pix[0] != 0 {
		t.Fatal("snapshot constructor began sharing caller memory")
	}
}
