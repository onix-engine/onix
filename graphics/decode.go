package graphics

import (
	"image"
	"image/color"

	"github.com/onix-engine/onix/render"
)

// TextureFromImage takes a snapshot, converting to the requested alpha mode.
func TextureFromImage(src image.Image, options TextureOptions) *Texture {
	return textureFromImage(src, options, false)
}

// TextureFromOwnedImage takes ownership of a decoded image. Tightly packed
// RGBA and NRGBA buffers are converted in place when the alpha mode changes.
func TextureFromOwnedImage(src image.Image, options TextureOptions) *Texture {
	return textureFromImage(src, options, true)
}

// TextureFromSharedImage borrows raw RGBA bytes already in the selected alpha
// mode. Synchronize writes with rendering and call UpdateRegions after edits.
// Images with padding or surrounding pixels are packed into a separate buffer.
func TextureFromSharedImage(src *image.RGBA, options TextureOptions) *Texture {
	if src == nil {
		return newTexture(0, 0, render.TextureFormatRGBA8, nil, options)
	}
	return rgbaTexture(src.Rect, src.Stride, src.Pix, options, true, options.PremultiplyAlpha)
}

func textureFromImage(src image.Image, options TextureOptions, owned bool) *Texture {
	switch im := src.(type) {
	case *image.RGBA:
		if im != nil {
			return rgbaTexture(im.Rect, im.Stride, im.Pix, options, owned, true)
		}
	case *image.NRGBA:
		if im != nil {
			return rgbaTexture(im.Rect, im.Stride, im.Pix, options, owned, false)
		}
	case nil:
	default:
		dst := decodedRGBA(src, options.PremultiplyAlpha)
		return newTexture(dst.Rect.Dx(), dst.Rect.Dy(), render.TextureFormatRGBA8, dst.Pix, options)
	}
	return newTexture(0, 0, render.TextureFormatRGBA8, nil, options)
}

func rgbaTexture(bounds image.Rectangle, stride int, source []byte, options TextureOptions, reusePixels, premultiplied bool) *Texture {
	width, height := bounds.Dx(), bounds.Dy()
	size := render.TextureFormatRGBA8.LevelSize(width, height)
	if size == 0 || stride < width*4 || len(source) < width*4 || height-1 > (len(source)-width*4)/stride {
		return newTexture(0, 0, render.TextureFormatRGBA8, nil, options)
	}
	pixels := source
	if !reusePixels || stride != width*4 || len(source) != size {
		pixels = make([]byte, size)
	} else if premultiplied == options.PremultiplyAlpha {
		return newTexture(width, height, render.TextureFormatRGBA8, pixels, options)
	}
	convertPixels(pixels, source, width, height, stride, premultiplied, options.PremultiplyAlpha)
	return newTexture(width, height, render.TextureFormatRGBA8, pixels, options)
}

// StraightRGBA8 copies a decoded image into a straight-alpha RGBA8 buffer.
// Build tooling uses it so a compressed texture is encoded from exactly the
// bytes the runtime would have uploaded for the same source.
func StraightRGBA8(src image.Image) *image.RGBA {
	return decodedRGBA(src, false)
}

// PremultipliedRGBA8 gives build tools the same pixel conversion as the
// premultiplied texture loader, including its rounding of partial alpha.
func PremultipliedRGBA8(src image.Image) *image.RGBA {
	return decodedRGBA(src, true)
}

func decodedRGBA(src image.Image, premultipliedAlpha bool) *image.RGBA {
	bounds := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	switch source := src.(type) {
	case *image.NRGBA:
		convertPixels(dst.Pix, source.Pix, bounds.Dx(), bounds.Dy(), source.Stride, false, premultipliedAlpha)
	case *image.RGBA:
		convertPixels(dst.Pix, source.Pix, bounds.Dx(), bounds.Dy(), source.Stride, true, premultipliedAlpha)
	case *image.Gray16:
		convertGray16(dst, source)
	case *image.Paletted:
		convertPaletted(dst, source, premultipliedAlpha)
	case *image.YCbCr:
		convertYCbCr(dst, source)
	default:
		convertImage(dst, src, premultipliedAlpha)
	}
	return dst
}

func convertPixels(dst, src []byte, width, height, stride int, fromPremultiplied, toPremultiplied bool) {
	rowSize := width * 4
	if fromPremultiplied == toPremultiplied && rowSize == stride {
		copy(dst, src)
		return
	}
	for y := range height {
		source := src[y*stride : y*stride+rowSize]
		target := dst[y*rowSize : (y+1)*rowSize]
		if fromPremultiplied == toPremultiplied {
			copy(target, source)
			continue
		}
		for x := range width {
			i := x * 4
			r, g, b, a := source[i], source[i+1], source[i+2], source[i+3]
			if toPremultiplied {
				writeNRGBA(target[i:], color.NRGBA{R: r, G: g, B: b, A: a}, true)
				continue
			}
			if a == 0 {
				clear(target[i : i+4])
				continue
			}
			if a != 255 {
				r, g, b = unpremultiply(r, a), unpremultiply(g, a), unpremultiply(b, a)
			}
			target[i], target[i+1], target[i+2], target[i+3] = r, g, b, a
		}
	}
}

func convertGray16(dst *image.RGBA, src *image.Gray16) {
	width := src.Rect.Dx()
	for y := range src.Rect.Dy() {
		rowStart := y * src.Stride
		target := dst.Pix[y*dst.Stride:]
		for x := range width {
			// Gray16 stores the high byte first and is always opaque.
			gray := src.Pix[rowStart+2*x]
			offset := 4 * x
			target[offset], target[offset+1], target[offset+2], target[offset+3] = gray, gray, gray, 255
		}
	}
}

func convertPaletted(dst *image.RGBA, src *image.Paletted, premultiply bool) {
	palette := make([]color.NRGBA, len(src.Palette))
	for index, value := range src.Palette {
		palette[index] = color.NRGBAModel.Convert(value).(color.NRGBA)
	}
	bounds := src.Bounds()
	for y := range bounds.Dy() {
		source := src.Pix[src.PixOffset(bounds.Min.X, bounds.Min.Y+y):]
		target := dst.Pix[y*dst.Stride:]
		for x := range bounds.Dx() {
			writeNRGBA(target[x*4:], palette[source[x]], premultiply)
		}
	}
}

func convertYCbCr(dst *image.RGBA, src *image.YCbCr) {
	bounds := src.Bounds()
	for y := range bounds.Dy() {
		target := dst.Pix[y*dst.Stride:]
		for x := range bounds.Dx() {
			sourceX, sourceY := bounds.Min.X+x, bounds.Min.Y+y
			r, g, b := color.YCbCrToRGB(src.Y[src.YOffset(sourceX, sourceY)], src.Cb[src.COffset(sourceX, sourceY)], src.Cr[src.COffset(sourceX, sourceY)])
			offset := x * 4
			target[offset], target[offset+1], target[offset+2], target[offset+3] = r, g, b, 255
		}
	}
}

func convertImage(dst *image.RGBA, src image.Image, premultiply bool) {
	bounds := src.Bounds()
	for y := range bounds.Dy() {
		for x := range bounds.Dx() {
			clr := color.NRGBAModel.Convert(src.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
			writeNRGBA(dst.Pix[y*dst.Stride+x*4:], clr, premultiply)
		}
	}
}

func writeNRGBA(target []byte, clr color.NRGBA, premultiply bool) {
	if premultiply {
		clr.R = uint8((uint16(clr.R)*uint16(clr.A) + 127) / 255)
		clr.G = uint8((uint16(clr.G)*uint16(clr.A) + 127) / 255)
		clr.B = uint8((uint16(clr.B)*uint16(clr.A) + 127) / 255)
	}
	target[0], target[1], target[2], target[3] = clr.R, clr.G, clr.B, clr.A
}

func unpremultiply(value, alpha uint8) uint8 {
	return uint8(min(255, (uint32(value)*255+uint32(alpha)/2)/uint32(alpha)))
}
