// Package launchimage stores small, flat logos as runs of premultiplied RGBA
// pixels. The game can upload them without linking a general image decoder.
package launchimage

import (
	"encoding/binary"
	"errors"
	"image"
)

const MaxSide = 512

// Pack takes tightly packed pixels. Stop as soon as the original artwork and
// its decoder would be cheaper than the runs.
func Pack(img *image.RGBA, limit int) string {
	if img == nil || limit < 9 {
		return ""
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w <= 0 || h <= 0 || w > MaxSide || h > MaxSide || img.Stride != w*4 || len(img.Pix) < w*h*4 {
		return ""
	}
	out := make([]byte, 4, max(4, min(limit, w*h)))
	binary.LittleEndian.PutUint16(out, uint16(w))
	binary.LittleEndian.PutUint16(out[2:], uint16(h))
	for p := img.Pix[:w*h*4]; len(p) != 0; {
		if len(out)+5 > limit {
			return ""
		}
		color := [4]byte(p)
		n := 1
		for n < 256 && n*4 < len(p) && [4]byte(p[n*4:]) == color {
			n++
		}
		out = append(out, byte(n-1), color[0], color[1], color[2], color[3])
		p = p[n*4:]
	}
	return string(out)
}

func Unpack(data string) (*image.RGBA, error) {
	if len(data) < 9 || (len(data)-4)%5 != 0 {
		return nil, errInvalid
	}
	w, h := int(data[0])|int(data[1])<<8, int(data[2])|int(data[3])<<8
	if w == 0 || h == 0 || w > MaxSide || h > MaxSide {
		return nil, errInvalid
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	dst := img.Pix
	for i := 4; i < len(data); i += 5 {
		n := (int(data[i]) + 1) * 4
		if n > len(dst) {
			return nil, errInvalid
		}
		color := [4]byte{data[i+1], data[i+2], data[i+3], data[i+4]}
		for j := 0; j < n; j += 4 {
			*(*[4]byte)(dst[j:]) = color
		}
		dst = dst[n:]
	}
	if len(dst) != 0 {
		return nil, errInvalid
	}
	return img, nil
}

var errInvalid = errors.New("invalid launch logo")
