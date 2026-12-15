package render

import "math"

func (d TextureDescriptor) nativeMipLevels() int {
	if d.Format.Compressed() {
		return d.MipLevels()
	}
	if d.Filter == TextureFilterLinearMipmapLinear {
		return MipLevels(d.Width, d.Height)
	}
	return 1
}

func validTextureSize(width, height int) bool {
	return width > 0 && height > 0 && width <= math.MaxInt32 && height <= math.MaxInt32
}

func (region TextureRegion) valid() bool {
	return region.X >= 0 && region.Y >= 0 && region.Width > 0 && region.Height > 0 && region.X <= math.MaxInt32-region.Width && region.Y <= math.MaxInt32-region.Height
}

func (region TextureRegion) validBytes(bytesPerPixel, length int) bool {
	return region.valid() && bytesPerPixel > 0 && uint64(region.Width)*uint64(region.Height)*uint64(bytesPerPixel) == uint64(length)
}

// packTexturePixels copies a validated batch using the total size accumulated
// while building native update descriptors. Allocate once instead of growing
// the pixel array for each update; repeated uploads reuse the same storage.
func packTexturePixels(buffer []byte, updates []TextureUpdate, length int) []byte {
	if cap(buffer) < length {
		// Keep growth headroom for varying batches without copying old pixels.
		buffer = make([]byte, length, max(length, cap(buffer)+cap(buffer)/2))
	} else {
		buffer = buffer[:length]
	}
	offset := 0
	for _, update := range updates {
		offset += copy(buffer[offset:], update.Pixels)
	}
	return buffer
}
