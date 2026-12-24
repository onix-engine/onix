package graphics

import (
	"math"

	"github.com/onix-engine/onix/mgl32"
)

// The distance shader shades both sides of the contour. Give it a half-pixel
// fringe outside the quad too; otherwise triangle rasterization discards the
// outer half of the coverage ramp, producing stair steps on rotated edges.
func (c *Canvas2D) shapeCoverageQuad(model, local [6]float32, clip [4]float32) ([6]float32, [6]float32) {
	// LocalModel describes the surviving rectangle after geometric clipping.
	// Never expand an edge introduced by clipping.
	if local[1] != 0 || local[3] != 0 || local[0] <= 0 || local[4] <= 0 || c.width <= 0 || c.height <= 0 {
		return model, local
	}
	// Viewport, projection and canvas dimensions stay fixed within a batch.
	sx, sy := c.shapeScale[0], c.shapeScale[1]
	if sx == 0 || len(c.shapes) == 0 || c.projected {
		driver := c.device.Driver()
		if driver == nil {
			return model, local
		}
		viewport := driver.Viewport()
		sx, sy = float64(viewport.Width)/float64(c.width), float64(viewport.Height)/float64(c.height)
		if c.projected {
			sx, sy = float64(viewport.Width)*.5, float64(viewport.Height)*.5
		} else {
			c.shapeScale = [2]float64{sx, sy}
		}
	}
	a, b := float64(model[0])*sx, float64(model[1])*sx
	d, e := float64(model[3])*sy, float64(model[4])*sy
	if c.projected {
		p := c.projection
		// Canvas shapes use affine projections; a varying homogeneous W cannot
		// be represented by a single screen-space pixel footprint.
		if p[3] != 0 || p[7] != 0 || p[15] == 0 {
			return model, local
		}
		sx, sy = sx/float64(p[15]), sy/float64(p[15])
		a = (float64(p[0])*float64(model[0]) + float64(p[4])*float64(model[3])) * sx
		b = (float64(p[0])*float64(model[1]) + float64(p[4])*float64(model[4])) * sx
		d = (float64(p[1])*float64(model[0]) + float64(p[5])*float64(model[3])) * sy
		e = (float64(p[1])*float64(model[1]) + float64(p[5])*float64(model[4])) * sy
	}
	det := math.Abs(a*e - b*d)
	if det == 0 {
		return model, local
	}
	// Inverse screen Jacobian maps a pixel square into normalized quad space.
	// Its row sums also handle skew, reflections, zoom and nonuniform scaling.
	px, py := (math.Abs(e)+math.Abs(b))*.5/det, (math.Abs(a)+math.Abs(d))*.5/det
	if math.IsNaN(px) || math.IsNaN(py) || px > math.MaxFloat32 || py > math.MaxFloat32 {
		return model, local
	}
	if model[1] == 0 && model[3] == 0 && local == ([6]float32{1, 0, 0, 0, 1, 0}) && clip == ([4]float32{}) {
		x, y := float32(px), float32(py)
		local = [6]float32{1 + x + x, 0, -x, 0, 1 + y + y, -y}
		model[2] -= model[0] * x
		model[5] -= model[4] * y
		model[0] *= local[0]
		model[4] *= local[4]
		return model, local
	}
	var left, top, right, bottom float32
	if local[2] == 0 {
		left = float32(px)
	}
	if local[5] == 0 {
		top = float32(py)
	}
	if local[2]+local[0] == 1 {
		right = float32(px)
	}
	if local[5]+local[4] == 1 {
		bottom = float32(py)
	}
	// An edge exactly on the clip can still have a full local range.
	// Keep the half-pixel expansion on the inside of that boundary.
	if clip != ([4]float32{}) && model[1] == 0 && model[3] == 0 && c.viewMatrix == mgl32.Ident4() {
		left, right = limitFringe(model[2], model[0], clip[0], clip[2], left, right)
		top, bottom = limitFringe(model[5], model[4], clip[1], clip[3], top, bottom)
	}
	fringe := [6]float32{1 + left + right, 0, -left, 0, 1 + top + bottom, -top}
	return multiplyAffine(model, fringe), multiplyAffine(local, fringe)
}

func limitFringe(origin, extent, lo, hi, before, after float32) (float32, float32) {
	if extent < 0 {
		lo, hi = hi, lo
	}
	return min(before, max(0, (origin-lo)/extent)), min(after, max(0, (hi-origin-extent)/extent))
}
