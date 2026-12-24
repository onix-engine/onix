package rigby2d

import (
	"math"
	"slices"
)

const deg = math.Pi / 180
const (
	rot = iota
	tx
	ty
	sx
	sy
	hy
	hx
)

type values [7]float64
type transform struct {
	v    values
	mode uint8
}

var modes = [...]string{"normal", "onlyTranslation", "noRotationOrReflection", "noScale", "noScaleOrReflection"}

func inheritance(s string) uint8 { return uint8(max(0, slices.Index(modes[:], s))) }
func makeTransform(x, y, rotation, scaleX, scaleY, shearX, shearY float64) transform {
	return transform{v: values{rotation, x, y, scaleX, scaleY, shearY, shearX}}
}
func (t transform) matrix() Affine {
	v := t.v
	sn, cs := math.Sincos((v[rot] + v[hx]) * deg)
	s, c := math.Sincos((v[rot] + 90 + v[hy]) * deg)
	return Affine{cs * v[sx], sn * v[sx], c * v[sy], s * v[sy], v[tx], v[ty]}
}

func finite(x float64) bool        { return !math.IsNaN(x) && !math.IsInf(x, 0) }
func lerp(a, b, t float64) float64 { return a + (b-a)*t }
func clamp(t float64) float64      { return min(1, max(0, t)) }
func mod(t, d float64) float64 {
	v := math.Mod(t, d)
	if v < 0 {
		v += d
	}
	return v
}
func wrap(d float64) float64 {
	d = math.Remainder(d, 360)
	if math.Abs(d) > 180-1e-9 {
		return 180
	}
	return d
}

type point struct{ x, y float64 }

func (p point) add(q point) point   { return point{p.x + q.x, p.y + q.y} }
func (p point) sub(q point) point   { return point{p.x - q.x, p.y - q.y} }
func (p point) mul(s float64) point { return point{p.x * s, p.y * s} }
func (p point) length() float64     { return math.Hypot(p.x, p.y) }
func (p point) angle() float64      { return math.Atan2(p.y, p.x) / deg }

// Affine maps (x,y) to (A*x+C*y+X, B*x+D*y+Y) in Y-up skeleton space.
type Affine struct{ A, B, C, D, X, Y float64 }

func (m Affine) Apply(x, y float64) (float64, float64) {
	return m.A*x + m.C*y + m.X, m.B*x + m.D*y + m.Y
}
func (m Affine) apply(v point) point { x, y := m.Apply(v.x, v.y); return point{x, y} }
func (m Affine) origin() point       { return point{m.X, m.Y} }
func (m Affine) axis() point         { return point{m.A, m.B} }
func (m Affine) det() float64        { return m.A*m.D - m.B*m.C }
func (m Affine) sign() float64 {
	if m.det() < 0 {
		return -1
	}
	return 1
}
func (m Affine) inverse() Affine {
	det := m.det()
	if math.Abs(det) < 1e-12 {
		return Affine{A: 1, D: 1}
	}
	return Affine{m.D / det, -m.B / det, -m.C / det, m.A / det, (m.C*m.Y - m.D*m.X) / det, (m.B*m.X - m.A*m.Y) / det}
}
func (m *Affine) rotate(angle float64) {
	s, c := math.Sincos(angle * deg)
	m.A, m.B = m.A*c-m.B*s, m.A*s+m.B*c
	m.C, m.D = m.C*c-m.D*s, m.C*s+m.D*c
}
func (m Affine) properties() values {
	a := m.axis().angle()
	return values{a, m.X, m.Y, math.Hypot(m.A, m.B), math.Hypot(m.C, m.D), wrap(math.Atan2(m.D, m.C)/deg - a - 90)}
}
func (m Affine) inherit(mode uint8) Affine {
	switch mode {
	case 1:
		return Affine{A: 1, D: 1}
	case 2:
		x := m.axis().length()
		y := 0.
		if x > 1e-12 {
			y = math.Abs(m.det()) / x
		}
		return Affine{A: x, D: y}
	case 3, 4:
		x, y := 1., 0.
		if l := m.axis().length(); l > 1e-12 {
			x, y = m.A/l, m.B/l
		}
		sign := 1.
		if mode == 3 {
			sign = m.sign()
		}
		return Affine{x, y, -y * sign, x * sign, 0, 0}
	}
	return m
}
func (m Affine) linear(l Affine) Affine {
	l.A, l.B = m.A*l.A+m.C*l.B, m.B*l.A+m.D*l.B
	l.C, l.D = m.A*l.C+m.C*l.D, m.B*l.C+m.D*l.D
	return l
}

// BoneWorld returns the current bone matrix before converting to Onix axes.
func (p *Player) BoneWorld(name string) (Affine, bool) {
	i, ok := p.resource.bones[name]
	if !ok {
		return Affine{}, false
	}
	return p.world[i], true
}

// BoneTransform uses Onix local coordinates (Y down) and radians.
type BoneTransform struct{ X, Y, Rotation, ScaleX, ScaleY float32 }

func (p *Player) BoneTransform(name string) (BoneTransform, bool) {
	w, ok := p.BoneWorld(name)
	if !ok {
		return BoneTransform{}, false
	}
	scale := w.axis().length()
	y := w.det()
	if scale != 0 {
		y /= scale
	}
	return BoneTransform{float32(w.X), float32(-w.Y), float32(math.Atan2(-w.B, w.A)), float32(scale), float32(y)}, true
}

func (p *Player) computeWorld() {
	for i := range p.local {
		p.updateBone(i)
	}
}
func (p *Player) updateBone(i int) {
	t := p.local[i]
	m := t.matrix()
	if parent := p.resource.parents[i]; parent >= 0 {
		w := p.world[parent]
		m.X, m.Y = w.Apply(m.X, m.Y)
		m = w.inherit(t.mode).linear(m)
	}
	p.world[i] = m
}
func (p *Player) branch(i int) {
	p.updateBone(i)
	p.children(i)
}
func (p *Player) children(i int) {
	for _, child := range p.resource.children[i] {
		p.branch(child)
	}
}

// Keep the applied local transform consistent for later constraints.
func (p *Player) updateLocal(i int) {
	w := p.world[i]
	t := &p.local[i]
	if parent := p.resource.parents[i]; parent >= 0 {
		m := p.world[parent]
		w.X, w.Y = m.inverse().Apply(w.X, w.Y)
		w = m.inherit(t.mode).inverse().linear(w)
	}
	v := w.properties()
	if v[sx] < 1e-12 {
		v = values{0, w.X, w.Y}
	} else if w.det() < 0 {
		v[sy] *= -1
		v[hy] = wrap(v[hy] + 180)
	}
	t.v = v
}
