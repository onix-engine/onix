// Package hexcolor decodes hexadecimal RGB and RGBA components.
package hexcolor

import "image/color"

// Parse accepts three, four, six or eight digits without a leading '#'.
func Parse(digits string) (color.NRGBA, bool) {
	switch len(digits) {
	case 3, 4, 6, 8:
	default:
		return color.NRGBA{}, false
	}
	var rgba uint32
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		n := c - '0'
		if n > 9 {
			n = (c | 0x20) - 'a'
			if n > 5 {
				return color.NRGBA{}, false
			}
			n += 10
		}
		if len(digits) <= 4 {
			rgba = rgba<<8 | uint32(n)*17
		} else {
			rgba = rgba<<4 | uint32(n)
		}
	}
	if len(digits) == 3 || len(digits) == 6 {
		rgba = rgba<<8 | 255
	}
	return color.NRGBA{R: uint8(rgba >> 24), G: uint8(rgba >> 16), B: uint8(rgba >> 8), A: uint8(rgba)}, true
}
