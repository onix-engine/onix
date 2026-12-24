package rigby2d

import (
	"math"
	"sort"
)

const segments = 16

type pathCurve struct {
	x, y       [4]float64
	arc        [segments + 1]float64
	start, end float64
}

func (c *pathCurve) point(u float64) point {
	x, y := c.x, c.y
	return point{cubic(x[0], x[1], x[2], x[3], u), cubic(y[0], y[1], y[2], y[3], u)}
}
func (c *pathCurve) angle(u float64) float64 {
	x, y := c.x, c.y
	d := point{derivative(x[0], x[1], x[2], x[3], u), derivative(y[0], y[1], y[2], y[3], u)}
	if d.length() < 1e-5 {
		d = point{x[3] - x[0], y[3] - y[0]}
	}
	return d.angle()
}
func (p *Player) buildPath(m *mesh, v []point) float64 {
	p.path = p.path[:0]
	total := 0.
	count := len(v) / 3
	if !m.closed {
		count--
	}
	for i := range count {
		next := (i + 1) % (len(v) / 3) * 3
		a, b, c, d := v[3*i+1], v[3*i+2], v[next], v[next+1]
		curve := pathCurve{x: [4]float64{a.x, b.x, c.x, d.x}, y: [4]float64{a.y, b.y, c.y, d.y}, start: total}
		if m.constant || len(m.lengths) == 0 {
			prev := a
			for j := 1; j <= segments; j++ {
				q := curve.point(float64(j) / segments)
				curve.arc[j] = curve.arc[j-1] + q.sub(prev).length()
				prev = q
			}
			total += curve.arc[segments]
		} else if i < len(m.lengths) {
			total = m.lengths[i]
		}
		curve.end = total
		p.path = append(p.path, curve)
	}
	return total
}
func (p *Player) pathAt(d, length float64, closed bool) (point, float64) {
	if closed {
		d = mod(d, length)
	} else if d < 0 || d > length {
		i, u := 0, 0.
		if d > length {
			i, u, d = len(p.path)-1, 1, d-length
		}
		c := &p.path[i]
		a := c.angle(u)
		s, x := math.Sincos(a * deg)
		return c.point(u).add(point{x * d, s * d}), a
	}
	i := sort.Search(len(p.path)-1, func(i int) bool { return p.path[i].end >= d })
	c := &p.path[i]
	u := 0.
	if c.arc[segments] > 0 {
		target := d - c.start
		j := 1
		for j < segments && c.arc[j] < target {
			j++
		}
		u = float64(j - 1)
		if l := c.arc[j] - c.arc[j-1]; l > 1e-5 {
			u += (target - c.arc[j-1]) / l
		}
		u /= segments
	} else if c.end-c.start > 1e-5 {
		u = (d - c.start) / (c.end - c.start)
	}
	return c.point(u), c.angle(u)
}

func (p *Player) solvePath(c *constraint, v values) {
	att := p.attachment(c.target)
	if att == nil || att.kind != "path" {
		return
	}
	length := p.buildPath(att.mesh, p.vertices(c.target, att))
	if length < 1e-5 {
		return
	}
	d, spacing := v[3], v[4]
	if c.positionMode == "percent" {
		d *= length
	}
	tangent := c.rotateMode == "tangent"
	factor := 1.
	if c.spacingMode == "proportional" {
		sum := 0.
		for j, b := range c.bones {
			if !tangent || j < len(c.bones)-1 {
				sum += p.resource.lengths[b] * p.world[b].axis().length()
			}
		}
		if sum > 1e-5 {
			factor = length * (1 - min(1, spacing)) / sum
		}
	}
	pos, a := p.pathAt(d, length, att.mesh.closed)
	for _, b := range c.bones {
		m := p.world[b]
		l := p.resource.lengths[b] * m.axis().length()
		switch c.spacingMode {
		case "percent":
			d += spacing * length
		case "fixed":
			d += spacing
		case "proportional":
			d += l * factor
		default:
			if l >= 1e-5 {
				d += l + spacing
			}
		}
		next, angle := p.pathAt(d, length, att.mesh.closed)
		m.X, m.Y = lerp(m.X, pos.x, v[tx]), lerp(m.Y, pos.y, v[ty])
		if v[rot] > 0 {
			if !tangent {
				dir := next.sub(m.origin())
				if c.rotateMode == "chainScale" && l >= 1e-5 {
					scale := lerp(1, dir.length()/l, v[rot])
					m.A *= scale
					m.B *= scale
				}
				if dir.length() > 1e-5 {
					a = dir.angle()
				}
			}
			m.rotate(wrap(a-m.axis().angle()+c.offset[rot]*m.sign()) * v[rot])
		}
		p.world[b] = m
		pos, a = next, angle
	}
	p.commitTargets(c)
}
