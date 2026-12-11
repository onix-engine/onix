package html

import (
	"image"
	"math"
	"slices"
)

// htmlBlurPixel holds premultiplied color in 0..255 and alpha in 0..1. Single
// precision halves the memory traffic that dominates these passes, and the
// running sums stay far below the 8-bit rounding step.
type htmlBlurPixel = [4]float32

// Wide blurs approximate the Gaussian with three box passes. This keeps the
// cost independent of sigma, as Filter Effects permits and Chromium does.
const htmlBoxBlurMinSigma = 4

// htmlBoxBlurRadii chooses odd box widths whose combined variance matches
// sigma squared.
func htmlBoxBlurRadii(sigma float64) [3]int {
	lower := int(math.Floor(math.Sqrt(4*sigma*sigma + 1)))
	if lower%2 == 0 {
		lower--
	}
	lower = max(lower, 1)
	count := int(math.Round((12*sigma*sigma - float64(3*lower*lower+12*lower+9)) / float64(-4*lower-4)))
	var radii [3]int
	for pass := range radii {
		radii[pass] = (lower - 1) / 2
		if pass >= count {
			radii[pass]++
		}
	}
	return radii
}

func htmlGaussianBlur(dst *image.RGBA, sigma float64, scratch *htmlFilterScratch) {
	if sigma < htmlBoxBlurMinSigma {
		htmlGaussianBlurExact(dst, sigma, scratch)
		return
	}
	if dst.Rect.Empty() {
		return
	}
	htmlBoxBlurRGBA(dst, htmlBoxBlurRadii(sigma), scratch)
}

// A pass consumes one row at a time and emits its output radius rows later, so
// its running vertical sums cover both sides of the output row. Outside pixels
// are transparent.
type htmlBoxPass struct {
	window []htmlBlurPixel
	sums   []htmlBlurPixel
	slots  int
	radius int
	weight float32
}

func htmlBoxBlurRGBA(dst *image.RGBA, radii [3]int, scratch *htmlFilterScratch) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	var passes [3]htmlBoxPass
	total := w
	for i, radius := range radii {
		slots := min(2*radius+1, h)
		passes[i] = htmlBoxPass{slots: slots, radius: radius, weight: 1 / float32(2*radius+1)}
		total += (slots + 1) * w
	}
	scratch.boxRows = slices.Grow(scratch.boxRows[:0], total)[:total]
	row, storage := scratch.boxRows[:w], scratch.boxRows[w:]
	for i := range passes {
		size := passes[i].slots * w
		passes[i].window, passes[i].sums = storage[:size], storage[size:size+w]
		clear(passes[i].sums)
		storage = storage[size+w:]
	}
	for input := range h + radii[0] + radii[1] + radii[2] {
		if input < h {
			inputRow := dst.Pix[input*dst.Stride:][:w*4]
			for x := range row {
				source := inputRow[x*4:][:4]
				alpha := float32(source[3]) / 255
				row[x] = htmlBlurPixel{float32(source[0]) * alpha, float32(source[1]) * alpha, float32(source[2]) * alpha, alpha}
			}
		}
		y := input
		for i := range passes {
			if y = passes[i].push(row, y, h); y < 0 {
				break
			}
		}
		if y < 0 || y >= h {
			continue
		}
		output := dst.Pix[y*dst.Stride:][:w*4]
		for x, value := range row {
			pixel := output[x*4:][:4]
			alpha := uint8(math.Round(float64(value[3]) * 255))
			if alpha == 0 {
				clear(pixel)
				continue
			}
			scale := 1 / value[3]
			pixel[0] = uint8(math.Round(float64(min(255, value[0]*scale))))
			pixel[1] = uint8(math.Round(float64(min(255, value[1]*scale))))
			pixel[2] = uint8(math.Round(float64(min(255, value[2]*scale))))
			pixel[3] = alpha
		}
	}
}

// push replaces row with this pass's output and returns that output's row, or
// a negative or past-the-end index while the window fills or drains.
func (pass *htmlBoxPass) push(row []htmlBlurPixel, y, height int) int {
	width := len(row)
	if y < height {
		target := pass.window[y%pass.slots*width:][:width]
		var sum htmlBlurPixel
		for _, value := range row[:min(pass.radius+1, width)] {
			sum = addBlurPixel(sum, value)
		}
		for x := range row {
			blurred := scaleBlurPixel(sum, pass.weight)
			target[x] = blurred
			pass.sums[x] = addBlurPixel(pass.sums[x], blurred)
			if x >= pass.radius {
				sum = subBlurPixel(sum, row[x-pass.radius])
			}
			if next := x + pass.radius + 1; next < width {
				sum = addBlurPixel(sum, row[next])
			}
		}
	}
	output := y - pass.radius
	if output >= 0 && output < height {
		for x, sum := range pass.sums {
			row[x] = scaleBlurPixel(sum, pass.weight)
		}
		if leaving := output - pass.radius; leaving >= 0 {
			for x, value := range pass.window[leaving%pass.slots*width:][:width] {
				pass.sums[x] = subBlurPixel(pass.sums[x], value)
			}
		}
	}
	return output
}

func addBlurPixel(a, b htmlBlurPixel) htmlBlurPixel {
	return htmlBlurPixel{a[0] + b[0], a[1] + b[1], a[2] + b[2], a[3] + b[3]}
}

func subBlurPixel(a, b htmlBlurPixel) htmlBlurPixel {
	return htmlBlurPixel{a[0] - b[0], a[1] - b[1], a[2] - b[2], a[3] - b[3]}
}

func scaleBlurPixel(a htmlBlurPixel, weight float32) htmlBlurPixel {
	return htmlBlurPixel{a[0] * weight, a[1] * weight, a[2] * weight, a[3] * weight}
}
