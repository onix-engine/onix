package graphics

import (
	"bytes"
	"errors"
	"strconv"

	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/texcompress"
	"github.com/onix-engine/onix/render"
)

// CompressedTextureDescriptor describes a payload that is already in the texel
// layout the device samples. The build produces these; nothing at runtime
// re-encodes them.
type CompressedTextureDescriptor struct {
	Width, Height int
	// Levels is the mip depth carried by the payload. Compressed textures
	// always ship a chain because a device cannot generate mips for block data.
	Levels int
	Format render.TextureFormat
	// Mipmap controls sampler filtering independently from the carried chain.
	Mipmap bool
	// HasASTCVariant appends an ASTC 4x4 chain after a BC1 or BC3 chain.
	HasASTCVariant bool
	// Premultiplied reports colour channels already scaled by alpha, which the
	// encoder baked in and the runtime cannot recover.
	Premultiplied bool
	WrapU, WrapV  render.TextureAddressMode
}

// Validate checks a complete mip payload, including an optional ASTC chain.
func (d CompressedTextureDescriptor) Validate(pixels []byte) error {
	if !d.Format.Valid() || !d.Format.Compressed() {
		return errors.New("graphics: " + d.Format.Name() + " is not a block-compressed format")
	}
	if d.Width <= 0 || d.Height <= 0 {
		return errors.New("graphics: invalid compressed texture size " + strconv.Itoa(d.Width) + "x" + strconv.Itoa(d.Height))
	}
	if d.Levels <= 0 || d.Levels > render.MipLevels(d.Width, d.Height) {
		return errors.New("graphics: " + strconv.Itoa(d.Width) + "x" + strconv.Itoa(d.Height) + " supports " + strconv.Itoa(render.MipLevels(d.Width, d.Height)) + " mip levels, got " + strconv.Itoa(d.Levels))
	}
	if d.HasASTCVariant && !d.Format.WebVariantBase() {
		return errutil.String("graphics: invalid Web texture variant ", d.Format.Name())
	}
	expected := d.Format.PayloadSize(d.Width, d.Height, d.Levels, d.HasASTCVariant)
	if expected == 0 {
		return errors.New("graphics: texture payload size overflows int")
	}
	if len(pixels) != expected {
		return errors.New("graphics: " + d.Format.Name() + " " + strconv.Itoa(d.Width) + "x" + strconv.Itoa(d.Height) + " with " + strconv.Itoa(d.Levels) + " levels needs " + strconv.Itoa(expected) + " bytes, got " + strconv.Itoa(len(pixels)))
	}
	return nil
}

// TextureFromCompressed copies a validated block-compressed payload from a
// borrowed resource buffer. The resource can be released before GPU upload.
func TextureFromCompressed(descriptor CompressedTextureDescriptor, pixels []byte) (*Texture, error) {
	if err := descriptor.Validate(pixels); err != nil {
		return nil, err
	}
	return descriptor.texture(bytes.Clone(pixels)), nil
}

// TextureFromOwnedCompressed adopts a prebuilt block-compressed payload. The caller
// transfers ownership of pixels, which must hold the complete mip chain.
//
// The texture is created GPU-only: compressed blocks cannot be read back or
// partially updated, so retaining a CPU copy would only waste memory.
func TextureFromOwnedCompressed(descriptor CompressedTextureDescriptor, pixels []byte) (*Texture, error) {
	if err := descriptor.Validate(pixels); err != nil {
		return nil, err
	}
	return descriptor.texture(pixels), nil
}

func (descriptor CompressedTextureDescriptor) texture(pixels []byte) *Texture {
	texture := newTexture(descriptor.Width, descriptor.Height, descriptor.Format, pixels, TextureOptions{
		Usage: ResourceUsageGPU, Mipmap: descriptor.Mipmap, PremultiplyAlpha: descriptor.Premultiplied,
		WrapU: descriptor.WrapU, WrapV: descriptor.WrapV,
	})
	texture.hasASTCVariant = descriptor.HasASTCVariant
	texture.mipLevels = descriptor.Levels
	return texture
}

// Select a Web package's resident representation on the device that will
// sample it. The two source chains stay available until upload succeeds.
func (t *Texture) selectTextureVariant(driver render.Driver, descriptor *render.TextureDescriptor) []byte {
	supported, ok := driver.(render.CompressedTextureSupport)
	n := t.format.ChainSize(t.Width, t.Height, descriptor.Levels)
	bc := t.pix[:n]
	if !ok || supported.SupportsCompressedTexture(t.format, t.Width, t.Height) {
		return bc
	}
	astc := render.TextureFormatASTC4x4.SRGBVariant(t.format.SRGB())
	if supported.SupportsCompressedTexture(astc, t.Width, t.Height) {
		descriptor.Format = astc
		return t.pix[n:]
	}
	source := *descriptor
	descriptor.Format = render.TextureFormatRGBA8.SRGBVariant(t.format.SRGB())
	rgba := make([]byte, descriptor.Format.ChainSize(t.Width, t.Height, descriptor.Levels))
	offset := 0
	for _, mip := range source.MipChain {
		texcompress.DecodeBCLevel(rgba[offset:], bc[mip.Offset:mip.Offset+mip.Bytes], mip.Width, mip.Height, source.Format)
		offset += mip.Width * mip.Height * 4
	}
	return rgba
}
