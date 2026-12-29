package graphics

import (
	"image/color"
	"strconv"
)

type ColorRGBA struct {
	R float32
	G float32
	B float32
	A float32
}

func ColorFromRGBA(r, g, b, a uint8) ColorRGBA {
	return ColorRGBA{
		R: float32(r) / 255,
		G: float32(g) / 255,
		B: float32(b) / 255,
		A: float32(a) / 255,
	}
}

func ColorFromRGB(r, g, b uint8) ColorRGBA {
	return ColorFromRGBA(r, g, b, 255)
}

// GoColor converts the color to a Go color.
func (clr ColorRGBA) GoColor() color.RGBA {
	return color.RGBA{
		R: uint8(clr.R * 255),
		G: uint8(clr.G * 255),
		B: uint8(clr.B * 255),
		A: uint8(clr.A * 255),
	}
}

// Int32 converts the color to an integer.
func (clr ColorRGBA) Int32() int {
	return packRGBA(clr.GoColor())
}

func packRGBA(c color.RGBA) int {
	return int(c.R)<<24 | int(c.G)<<16 | int(c.B)<<8 | int(c.A)
}

// AppendCSS appends the CSS rgba() representation of clr.
func (clr ColorRGBA) AppendCSS(dst []byte) []byte {
	dst = append(dst, "rgba("...)
	dst = strconv.AppendInt(dst, int64(int(clr.R*255)), 10)
	dst = strconv.AppendInt(append(dst, ','), int64(int(clr.G*255)), 10)
	dst = strconv.AppendInt(append(dst, ','), int64(int(clr.B*255)), 10)
	dst = strconv.AppendFloat(append(dst, ','), float64(clr.A), 'f', -1, 32)
	return append(dst, ')')
}

func (clr ColorRGBA) String() string {
	var buf [32]byte
	return string(clr.AppendCSS(buf[:0]))
}

var (
	White = ColorFromRGBA(255, 255, 255, 255)
	Black = ColorFromRGBA(0, 0, 0, 255)
)
