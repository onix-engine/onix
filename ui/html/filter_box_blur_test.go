package html

import (
	"image"
	"image/color"
	"math"
	"testing"
)

// referenceBoxBlurRGBA runs the same three box passes without streaming.
func referenceBoxBlurRGBA(src *image.RGBA, radii [3]int) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	current := make([]referencePixel, w*h)
	for y := range h {
		for x := range w {
			pixel := src.RGBAAt(src.Rect.Min.X+x, src.Rect.Min.Y+y)
			alpha := float64(pixel.A) / 255
			current[y*w+x] = referencePixel{float64(pixel.R) * alpha, float64(pixel.G) * alpha, float64(pixel.B) * alpha, alpha}
		}
	}
	for _, radius := range radii {
		weight := 1 / float64(2*radius+1)
		for _, vertical := range []bool{false, true} {
			next := make([]referencePixel, len(current))
			for y := range h {
				for x := range w {
					var sum referencePixel
					for offset := -radius; offset <= radius; offset++ {
						sx, sy := x+offset, y
						if vertical {
							sx, sy = x, y+offset
						}
						if sx >= 0 && sx < w && sy >= 0 && sy < h {
							sum = addReferencePixel(sum, current[sy*w+sx])
						}
					}
					next[y*w+x] = scaleReferencePixel(sum, weight)
				}
			}
			current = next
		}
	}
	out := image.NewRGBA(src.Rect)
	for y := range h {
		for x := range w {
			value := current[y*w+x]
			alpha := uint8(math.Round(value[3] * 255))
			if alpha == 0 {
				continue
			}
			scale := 1 / value[3]
			out.SetRGBA(src.Rect.Min.X+x, src.Rect.Min.Y+y, color.RGBA{
				R: uint8(math.Round(min(255, value[0]*scale))),
				G: uint8(math.Round(min(255, value[1]*scale))),
				B: uint8(math.Round(min(255, value[2]*scale))),
				A: alpha,
			})
		}
	}
	return out
}

func TestHTMLBoxBlurMatchesFullImagePasses(t *testing.T) {
	// Cover images smaller than the kernel, single rows and columns, and
	// subimages with an offset and a wider stride.
	var scratch htmlFilterScratch
	for _, size := range []image.Point{{1, 65}, {65, 1}, {19, 7}, {31, 97}, {64, 64}} {
		for _, sigma := range []float64{4, 5, 8.5, 17.5} {
			base := image.NewRGBA(image.Rect(-5, 3, size.X+8, size.Y+12))
			for index := range base.Pix {
				base.Pix[index] = byte(index*37 + index/11*17)
			}
			dst := base.SubImage(image.Rect(-2, 7, size.X-2, size.Y+7)).(*image.RGBA)
			want := referenceBoxBlurRGBA(dst, htmlBoxBlurRadii(sigma))
			before := append([]byte(nil), base.Pix...)
			htmlGaussianBlur(dst, sigma, &scratch)
			for y := dst.Rect.Min.Y; y < dst.Rect.Max.Y; y++ {
				for x := dst.Rect.Min.X; x < dst.Rect.Max.X; x++ {
					got, expected := dst.RGBAAt(x, y), want.RGBAAt(x, y)
					for _, pair := range [][2]uint8{{got.R, expected.R}, {got.G, expected.G}, {got.B, expected.B}, {got.A, expected.A}} {
						if math.Abs(float64(pair[0])-float64(pair[1])) > 1 {
							t.Fatalf("%dx%d sigma %g at %d,%d: got %v, want %v", size.X, size.Y, sigma, x, y, got, expected)
						}
					}
				}
			}
			// Pixels outside the destination must stay untouched.
			outside := base.Bounds()
			for y := outside.Min.Y; y < outside.Max.Y; y++ {
				for x := outside.Min.X; x < outside.Max.X; x++ {
					if image.Pt(x, y).In(dst.Rect) {
						continue
					}
					offset := base.PixOffset(x, y)
					if string(base.Pix[offset:offset+4]) != string(before[offset:offset+4]) {
						t.Fatalf("%dx%d sigma %g wrote outside the destination at %d,%d", size.X, size.Y, sigma, x, y)
					}
				}
			}
		}
	}
}

func TestHTMLBoxBlurApproximatesGaussian(t *testing.T) {
	ink := color.RGBA{R: 37, G: 121, B: 213, A: 180}
	for _, sigma := range []float64{4, 5, 12, 24} {
		got := image.NewRGBA(image.Rect(0, 0, 97, 89))
		want := image.NewRGBA(got.Rect)
		for y := 25; y < 64; y++ {
			for x := 27; x < 70; x++ {
				got.SetRGBA(x, y, ink)
				want.SetRGBA(x, y, ink)
			}
		}
		var fast, reference htmlFilterScratch
		htmlGaussianBlur(got, sigma, &fast)
		htmlGaussianBlurExact(want, sigma, &reference)
		for y := range got.Rect.Dy() {
			for x := range got.Rect.Dx() {
				actual, expected := got.RGBAAt(x, y), want.RGBAAt(x, y)
				if math.Abs(float64(actual.A)-float64(expected.A)) > 4 {
					t.Fatalf("sigma %g at %d,%d: alpha %d, Gaussian %d", sigma, x, y, actual.A, expected.A)
				}
				if actual.A != 0 && (math.Abs(float64(actual.R)-float64(ink.R)) > 1 || math.Abs(float64(actual.G)-float64(ink.G)) > 1 || math.Abs(float64(actual.B)-float64(ink.B)) > 1) {
					t.Fatalf("sigma %g changed color at %d,%d: %v", sigma, x, y, actual)
				}
			}
		}
	}
}

func TestHTMLBoxBlurReusesBuffers(t *testing.T) {
	dst := image.NewRGBA(image.Rect(0, 0, 80, 72))
	var scratch htmlFilterScratch
	paint := func() {
		clear(dst.Pix)
		dst.SetRGBA(40, 36, color.RGBA{R: 255, A: 255})
		htmlGaussianBlur(dst, 8, &scratch)
	}
	paint()
	if allocations := testing.AllocsPerRun(50, paint); allocations != 0 {
		t.Fatalf("warm box blur allocations = %g, want 0", allocations)
	}
	clear(dst.Pix)
	htmlGaussianBlur(dst, 8, &scratch)
	for index := 3; index < len(dst.Pix); index += 4 {
		if dst.Pix[index] != 0 {
			t.Fatal("reused scratch retained a previous blur")
		}
	}
}

// The reference keeps double precision to bound the error of the float32 passes.
type referencePixel = [4]float64

func addReferencePixel(a, b referencePixel) referencePixel {
	return referencePixel{a[0] + b[0], a[1] + b[1], a[2] + b[2], a[3] + b[3]}
}

func scaleReferencePixel(a referencePixel, weight float64) referencePixel {
	return referencePixel{a[0] * weight, a[1] * weight, a[2] * weight, a[3] * weight}
}
