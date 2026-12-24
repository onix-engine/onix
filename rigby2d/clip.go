package rigby2d

import "slices"

type triangle [3]point
type polygons struct {
	vertices []Vertex
	ends     []int
}

func (p *polygons) reset() { p.vertices = p.vertices[:0]; p.ends = p.ends[:0] }
func (p *polygons) add(poly []Vertex) {
	if len(poly) < 3 {
		return
	}
	p.vertices = append(p.vertices, poly...)
	p.ends = append(p.ends, len(p.vertices))
}

type clipper struct {
	parts    [2]polygons
	inside   [2][]Vertex
	outside  []Vertex
	ears     []int
	mask     []triangle
	vertices []Vertex
	indices  []uint32
	inverse  bool
}

func cross(a, b, c point) float64 { return (b.x-a.x)*(c.y-a.y) - (b.y-a.y)*(c.x-a.x) }

// Ear clipping keeps the mask valid for animated concave polygons of either winding.
func (c *clipper) begin(v []point, inverse bool) {
	c.inverse = inverse
	c.mask = c.mask[:0]
	ids := c.ears[:0]
	area := 0.
	for i, a := range v {
		b := v[(i+1)%len(v)]
		area += a.x*b.y - b.x*a.y
		ids = append(ids, i)
	}
	c.ears = ids
	if area < 0 {
		slices.Reverse(ids)
	}
	for len(ids) >= 3 {
		found := false
		for j, k := range ids {
			prev, next := ids[(j+len(ids)-1)%len(ids)], ids[(j+1)%len(ids)]
			a, b, d := v[prev], v[k], v[next]
			if cross(a, b, d) <= 0 {
				continue
			}
			blocked := false
			for _, n := range ids {
				if n != k && n != prev && n != next && cross(a, b, v[n]) >= 0 && cross(b, d, v[n]) >= 0 && cross(d, a, v[n]) >= 0 {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
			if len(ids) == 3 {
				c.mask = append(c.mask, triangle{v[ids[0]], v[ids[1]], v[ids[2]]})
				return
			}
			c.mask = append(c.mask, triangle{a, b, d})
			ids = slices.Delete(ids, j, j+1)
			found = true
			break
		}
		if !found {
			break
		}
	}
}

func (c *clipper) cut(poly []Vertex, mask triangle, rest *polygons) []Vertex {
	for j, a := range mask {
		if len(poly) < 3 {
			break
		}
		b := mask[(j+1)%3]
		in, out := c.inside[j%2][:0], c.outside[:0]
		for i, p := range poly {
			q := poly[(i+1)%len(poly)]
			dp := cross(a, b, point{p.X, -p.Y})
			dq := cross(a, b, point{q.X, -q.Y})
			if dp >= 0 {
				in = append(in, p)
			} else if rest != nil {
				out = append(out, p)
			}
			if (dp >= 0) != (dq >= 0) {
				t := dp / (dp - dq)
				v := Vertex{lerp(p.X, q.X, t), lerp(p.Y, q.Y, t), lerp(p.U, q.U, t), lerp(p.V, q.V, t)}
				in = append(in, v)
				if rest != nil {
					out = append(out, v)
				}
			}
		}
		if rest != nil {
			rest.add(out)
		}
		c.inside[j%2], c.outside = in, out
		poly = in
	}
	return poly
}
func (c *clipper) emit(poly []Vertex) {
	if len(poly) < 3 {
		return
	}
	base := uint32(len(c.vertices))
	c.vertices = append(c.vertices, poly...)
	for i := uint32(2); i < uint32(len(poly)); i++ {
		c.indices = append(c.indices, base, base+i-1, base+i)
	}
}

func (c *clipper) apply(v []Vertex, idx []uint32) ([]Vertex, []uint32) {
	c.vertices, c.indices = c.vertices[:0], c.indices[:0]
	for i := 0; i < len(idx); i += 3 {
		tri := [3]Vertex{v[idx[i]], v[idx[i+1]], v[idx[i+2]]}
		a, b, d := tri[0], tri[1], tri[2]
		if (b.X-a.X)*(d.Y-a.Y) > (b.Y-a.Y)*(d.X-a.X) {
			tri[1], tri[2] = tri[2], tri[1]
		}
		if !c.inverse {
			for _, mask := range c.mask {
				c.emit(c.cut(tri[:], mask, nil))
			}
			continue
		}
		// Subtract each mask triangle from the disjoint pieces left by the last.
		current, next := &c.parts[0], &c.parts[1]
		current.reset()
		current.add(tri[:])
		for _, mask := range c.mask {
			next.reset()
			start := 0
			for _, end := range current.ends {
				c.cut(current.vertices[start:end], mask, next)
				start = end
			}
			current, next = next, current
		}
		start := 0
		for _, end := range current.ends {
			c.emit(current.vertices[start:end])
			start = end
		}
	}
	return c.vertices, c.indices
}
