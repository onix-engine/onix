package hexcolor

import (
	"image/color"
	"testing"
)

func TestParse(t *testing.T) {
	for _, test := range []struct {
		digits string
		want   color.NRGBA
	}{
		{"0aF", color.NRGBA{G: 170, B: 255, A: 255}},
		{"AbC0", color.NRGBA{R: 170, G: 187, B: 204}},
		{"123456", color.NRGBA{R: 18, G: 52, B: 86, A: 255}},
		{"12345678", color.NRGBA{R: 18, G: 52, B: 86, A: 120}},
	} {
		if got, ok := Parse(test.digits); !ok || got != test.want {
			t.Fatalf("Parse(%q) = %+v, %v", test.digits, got, ok)
		}
	}
	for i := range 256 {
		c := byte(i)
		valid := c >= '0' && c <= '9' || c >= 'A' && c <= 'F' || c >= 'a' && c <= 'f'
		if _, ok := Parse(string([]byte{'0', c, '0'})); ok != valid {
			t.Fatalf("digit %#x accepted=%v", c, ok)
		}
	}
}
