package html

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"sync"
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/html/layout"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/render"
	uinode "github.com/onix-engine/onix/scene/node"
)

func TestHTMLRasterScratchBudgetAndIndependentBorrowers(t *testing.T) {
	first, second := acquireHTMLRasterScratch(), acquireHTMLRasterScratch()
	if first == second {
		t.Fatal("active paint operations share scratch")
	}
	releaseHTMLRasterScratch(second)
	first.mask = make([]float64, htmlRasterScratchByteLimit/8+1)
	first.paint = *image.NewRGBA(image.Rect(0, 0, 16, 16))
	releaseHTMLRasterScratch(first)
	if first.mask != nil || first.paint.Pix != nil {
		t.Fatal("oversized raster scratch was retained")
	}
}

func TestHTMLConcurrentRasterScratchDoesNotOverwriteResults(t *testing.T) {
	const count = 8
	var expected [count][]byte
	paint := func(index int) *image.RGBA {
		computed := &style.ComputedStyle{BackgroundColor: style.ColorValue(style.Color{R: byte(19 * index), G: 97, B: 231, A: 192}), Opacity: style.Number(.7)}
		computed.Filters = []style.Filter{{Kind: style.FilterBlur, Amount: float64(index%3 + 1)}}
		box := &layout.Box{Node: &uinode.Node{}, Style: computed, Content: layout.Rect{Width: float64(11 + index), Height: float64(8 + index)}}
		cache := htmlTextureCache{}
		return &updateHTMLOpacityRaster(&cache, box, true, false, false).image
	}
	for index := range count {
		expected[index] = bytes.Clone(paint(index).Pix)
	}
	var wait sync.WaitGroup
	for index := range count {
		wait.Go(func() {
			for range 8 {
				result := paint(index)
				// Another operation may immediately reuse this operation's scratch.
				_ = paint((index + 1) % count)
				if !bytes.Equal(result.Pix, expected[index]) {
					t.Errorf("paint %d changed after scratch reuse", index)
					return
				}
			}
		})
	}
	wait.Wait()
}

type sharedRasterDriver struct {
	updateErr error
	source    *byte
	pixels    []byte
	textureTestDriver
}

func (d *sharedRasterDriver) CreateTexture(descriptor render.TextureDescriptor, pixels []byte) (render.TextureHandle, error) {
	d.source = &pixels[0]
	d.pixels = append(d.pixels[:0], pixels...)
	return d.textureTestDriver.CreateTexture(descriptor, pixels)
}

func (d *sharedRasterDriver) UpdateTextures([]render.TextureUpdate) error { return d.updateErr }

func TestHTMLRasterRetriesFailedUpdates(t *testing.T) {
	driver := &sharedRasterDriver{}
	device := rendertest.Activate(t, driver)
	state := htmlRenderState{}
	defer state.Textures.dispose()
	computed := &style.ComputedStyle{
		BackgroundColor: style.ColorValue(style.Color{R: 231, A: 255}),
		Opacity:         style.Number(.5),
		BoxShadow:       []style.Shadow{{Color: style.Color{A: 128}}},
	}
	box := &layout.Box{Node: &uinode.Node{}, Style: computed, Content: layout.Rect{Width: 32, Height: 24}}
	for _, draw := range []func() *graphics.Texture{
		func() *graphics.Texture { return htmlPaintTextureFor(&state, box.Node, computed, 32, 24) },
		func() *graphics.Texture {
			return htmlBoxShadowTextureFor(&state, box.Node, computed, 0, 40, 32, 32, 24, 4)
		},
		func() *graphics.Texture { return htmlOpacityTextureMode(&state, box, false) },
	} {
		texture := draw()
		if _, err := texture.RenderHandleFor(device); err != nil {
			t.Fatal(err)
		}
		computed.BackgroundColor.Color.R--
		computed.BoxShadow[0].Color.A--
		driver.updateErr = errors.New("upload failed")
		if draw() != nil {
			t.Fatal("failed update returned stale texture")
		}
		revision := texture.ContentRevision()
		driver.updateErr = nil
		if draw() != texture || texture.ContentRevision() == revision {
			t.Fatal("failed raster update was not retried")
		}
	}
}

func TestHTMLRasterTextureSharesPixelsAndDetachesOnResize(t *testing.T) {
	driver := &sharedRasterDriver{}
	device := rendertest.Activate(t, driver)
	state := htmlRenderState{}
	defer state.Textures.dispose()
	computed := &style.ComputedStyle{BackgroundColor: style.ColorValue(style.Color{R: 231, A: 255}), Opacity: style.Number(.5)}
	box := &layout.Box{Node: &uinode.Node{}, Style: computed, Content: layout.Rect{Width: 32, Height: 24}}
	first := htmlOpacityTextureMode(&state, box, false)
	if gotHandle, uploadErr := first.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || driver.source != &state.Textures.rasters[box.Node].image.Pix[0] {
		t.Fatal("opacity texture copied its retained raster")
	}
	oldPixels := state.Textures.rasters[box.Node].image.Pix
	want := bytes.Clone(oldPixels)
	box.Content.Width, box.Content.Height = 8, 6
	computed.BackgroundColor.Color.R = 17
	second := htmlOpacityTextureMode(&state, box, false)
	if second == first || !bytes.Equal(oldPixels, want) {
		t.Fatal("resizing overwrote the old texture's CPU pixels")
	}
	if gotHandle, uploadErr := second.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || driver.source != &state.Textures.rasters[box.Node].image.Pix[0] || bytes.Equal(driver.pixels, want) {
		t.Fatal("replacement opacity texture lost its new pixels")
	}
	computed.Background.Image = "linear-gradient(red,blue)"
	for _, shadow := range []bool{false, true} {
		var variant htmlTextureVariant
		if shadow {
			variant = htmlTextureShadow
			computed.BoxShadow = []style.Shadow{{BlurRadius: style.LengthPx(8), Color: style.Color{A: 128}}}
		} else {
			variant = htmlTextureBackground
		}
		pixels := func() []byte {
			entry := state.Textures.entries[htmlTextureKey{node: box.Node, variant: variant}]
			if shadow {
				return entry.shadow.image.Pix
			}
			return entry.paint.image.Pix
		}
		paint := func(size float32) {
			var texture = htmlPaintTextureFor(&state, box.Node, computed, size, size)
			if shadow {
				texture = htmlBoxShadowTextureFor(&state, box.Node, computed, 0, size, size, size-8, size-8, 4)
			}
			if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || driver.source != &pixels()[0] {
				t.Fatal("paint texture copied its retained raster")
			}
		}
		paint(32)
		old := pixels()
		copyOfOld := bytes.Clone(old)
		paint(16)
		if !bytes.Equal(old, copyOfOld) {
			t.Fatal("paint resize overwrote the previous texture pixels")
		}
	}
}

func BenchmarkHTMLRasterPopulation(b *testing.B) {
	for _, count := range []int{1, 16} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			computed := &style.ComputedStyle{BackgroundColor: style.ColorValue(style.Color{R: 97, A: 255})}
			computed.BoxShadow = []style.Shadow{{BlurRadius: style.LengthPx(16), Color: style.Color{A: 128}}}
			nodes := make([]uinode.Node, count)
			b.ReportAllocs()
			for b.Loop() {
				state := htmlRenderState{}
				for index := range nodes {
					htmlBoxShadowTextureFor(&state, &nodes[index], computed, 0, 128, 128, 96, 96, 16)
				}
				state.Textures.dispose()
			}
		})
	}
}
