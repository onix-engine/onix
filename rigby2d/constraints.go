package rigby2d

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

type ikFlags struct{ positive, compress, stretch bool }
type constraintState struct {
	v     values
	sim   simulation
	flags ikFlags
}
type mapping struct {
	from, to                     int
	origin, offset, scale, limit float64
}
type affectedBone struct {
	index    int
	targeted bool
}

type constraint struct {
	slider                                                         *animation
	name, kind, positionMode, spacingMode, rotateMode, scaleY      string
	bones                                                          []int
	mapping                                                        []mapping
	affected                                                       []affectedBone
	setup, offset                                                  values
	target, order, property                                        int
	scale, shift, limit, fps                                       float64
	global                                                         [7]bool
	flags                                                          ikFlags
	skin, uniform, localSource, localTarget, additive, clamp, loop bool
}

var properties = [...]string{"rotate", "x", "y", "scaleX", "scaleY", "shearY"}
var physicsFields = [...]string{"inertia", "strength", "damping", "mass", "wind", "gravity", "mix"}

func (r *Resource) compileConstraints(f *skeletonFile) error {
	for _, group := range []struct {
		kind string
		list []constraintFile
	}{
		{"", f.Constraints}, {"ik", f.IK}, {"transform", f.Transform}, {"path", f.Path}, {"physics", f.Physics},
	} {
		for i, d := range group.list {
			c := constraint{name: d.Name, kind: cmp.Or(group.kind, d.Type), order: fallback(d.Order, i), skin: d.Skin, uniform: d.Uniform, additive: d.Additive || d.Relative, target: -1}
			for _, name := range d.Bones {
				b, ok := r.bones[name]
				if !ok {
					return fmt.Errorf("rigby2d: constraint %q has unknown bone %q", d.Name, name)
				}
				c.bones = append(c.bones, b)
			}
			var ok bool
			switch c.kind {
			case "ik":
				c.target, ok = r.bones[d.Target]
				if len(c.bones) > 2 {
					return fmt.Errorf("rigby2d: IK %q requires one or two bones", c.name)
				}
				c.setup = values{fallback(d.Mix, 1), d.Softness}
				c.flags = ikFlags{fallback(d.BendPositive, true), d.Compress, d.Stretch}
			case "transform":
				c.target, ok = r.bones[cmp.Or(d.Source, d.Target)]
				c.localSource, c.localTarget = fallback(d.LocalSource, d.Local), fallback(d.LocalTarget, d.Local)
				c.setup = d.values()
				c.offset = values{d.Rotation, d.X, d.Y, d.ScaleX, fallback(d.ScaleY.Number, 0), d.ShearY}
				c.clamp = d.Clamp
				for from, key := range properties {
					if d.Properties == nil {
						c.mapping = append(c.mapping, mapping{from, from, 0, 0, 1, 1})
						continue
					}
					prop := d.Properties[key]
					for to, name := range properties {
						if link, exists := prop.To[name]; exists {
							c.mapping = append(c.mapping, mapping{from, to, prop.Offset, link.Offset, fallback(link.Scale, 1), fallback(link.Max, 1)})
						}
					}
				}
			case "path":
				c.target, ok = r.slots[cmp.Or(d.Slot, d.Target)]
				c.positionMode, c.spacingMode, c.rotateMode = cmp.Or(d.PositionMode, "percent"), cmp.Or(d.SpacingMode, "length"), cmp.Or(d.RotateMode, "tangent")
				c.offset[rot] = d.Rotation
				c.setup = d.values()
				c.setup[3], c.setup[4] = d.Position, d.Spacing
			case "physics":
				c.target, ok = r.bones[d.Bone]
				c.setup = values{fallback(d.Inertia, .5), fallback(d.Strength, 100), fallback(d.Damping, .85), fallback(d.Mass, 1), d.Wind, d.Gravity, fallback(d.Mix, 1)}
				c.offset = values{d.Rotate, d.X, d.Y, d.ScaleX, 0, 0, d.ShearX}
				c.scaleY = d.ScaleY.Text
				c.fps = min(1000, max(1, fallback(d.FPS, 60)))
				c.limit = max(0, fallback(d.Limit, 5000))
				c.global = [7]bool{d.InertiaGlobal, d.StrengthGlobal, d.DampingGlobal, d.MassGlobal, d.WindGlobal, d.GravityGlobal, d.MixGlobal}
			case "slider":
				ok = true
				if d.Bone != "" {
					c.target, ok = r.bones[d.Bone]
				}
				c.slider = r.animations[d.Animation]
				ok = ok && c.slider != nil
				c.property = max(0, slices.Index(properties[:], d.Property))
				c.scale, c.shift, c.localSource, c.loop = fallback(d.Scale, 1), d.Offset, d.Local, d.Loop
				c.setup = values{d.Time, fallback(d.Mix, 1)}
			default:
				return fmt.Errorf("rigby2d: unknown constraint type %q", c.kind)
			}
			if !ok || len(c.bones) == 0 && c.kind != "physics" && c.kind != "slider" {
				return fmt.Errorf("rigby2d: invalid bones or target in constraint %q", d.Name)
			}
			if c.kind == "transform" || c.kind == "path" {
				// A target can itself be a descendant of another target.
				// Commit all changed branches once, in parent-first order.
				marked := make([]bool, len(r.setup))
				for _, b := range c.bones {
					marked[b] = true
				}
				for b, parent := range r.parents {
					if marked[b] || parent >= 0 && marked[parent] {
						c.affected = append(c.affected, affectedBone{b, marked[b]})
						marked[b] = true
					}
				}
			}
			r.constraints = append(r.constraints, c)
		}
	}
	slices.SortStableFunc(r.constraints, func(a, b constraint) int { return cmp.Compare(a.order, b.order) })
	return nil
}

func (a *animation) constraintTimelines(r *Resource, src *animationFile, absolute bool) {
	for i := range r.constraints {
		c := &r.constraints[i]
		add := func(keys []keyFile, start, count int, def float64) {
			if len(keys) == 0 {
				return
			}
			t := timeline{kind: constraintValues, target: i, start: start, count: count}
			for _, k := range keys {
				frame := key{time: k.Time}
				switch {
				case c.kind == "ik":
					t.kind = ikValues
					frame.flags = ikFlags{fallback(k.BendPositive, true), k.Compress, k.Stretch}
					frame.v = values{fallback(k.Mix, 1), k.Softness}
				case count > 1:
					frame.v = k.values()
				default:
					frame.v[0] = fallback(k.Value.Number, fallback(k.Position, fallback(k.Spacing, def)))
				}
				t.keys = append(t.keys, frame)
			}
			a.add(t, keys, absolute)
		}
		switch c.kind {
		case "ik":
			add(src.IK[c.name], 0, 2, 0)
		case "transform":
			add(src.Transform[c.name], 0, 6, 0)
		case "path":
			keys := src.Path[c.name]
			add(keys["position"], 3, 1, 0)
			add(keys["spacing"], 4, 1, 0)
			add(keys["mix"], 0, 3, 0)
		case "physics":
			for j, name := range physicsFields {
				add(src.Physics[c.name][name], j, 1, 0)
				if c.global[j] {
					add(src.Physics[""][name], j, 1, 0)
				}
			}
		case "slider":
			add(src.Slider[c.name]["time"], 0, 1, 0)
			add(src.Slider[c.name]["mix"], 1, 1, 1)
		}
	}
}

func (p *Player) solve(dt float64) {
	for i := range p.resource.constraints {
		c := &p.resource.constraints[i]
		if c.skin && !p.resource.skins[p.skin].constraints[c.name] {
			continue
		}
		s := &p.states[i]
		switch c.kind {
		case "ik":
			p.solveIK(c, s)
		case "transform":
			p.follow(c, s.v)
		case "physics":
			p.physics(c, s, dt)
		case "path":
			p.solvePath(c, s.v)
		case "slider":
			if s.v[1] <= 0 {
				continue
			}
			t, d := s.v[0], c.slider.duration
			if c.target >= 0 {
				v := p.local[c.target].v
				if !c.localSource {
					v = p.world[c.target].properties()
				}
				t = v[c.property]*c.scale + c.shift
			}
			if c.loop && d > 0 {
				t = mod(t, d)
			} else {
				t = min(d, max(0, t))
			}
			p.apply(c.slider, t, s.v[1], c.additive)
			p.computeWorld()
		}
	}
}

func (p *Player) turn(i int, angle, mix float64) {
	if parent := p.resource.parents[i]; parent >= 0 {
		mix *= p.world[parent].sign()
	}
	p.local[i].v[rot] += wrap(angle) * mix
}

func (p *Player) solveIK(c *constraint, s *constraintState) {
	mix, soft := s.v[0], s.v[1]
	if mix <= 0 {
		return
	}
	target := p.world[c.target].origin()
	b := c.bones[0]
	w := p.world[b]
	dir := target.sub(w.origin())
	d := dir.length()
	stretch := func(total float64) {
		scale := lerp(1, d/total, mix)
		p.local[b].v[sx] *= scale
		if c.uniform {
			p.local[b].v[sy] *= scale
		}
	}
	if len(c.bones) == 1 {
		p.turn(b, dir.angle()-w.axis().angle(), mix)
		l := p.resource.lengths[b] * w.axis().length()
		if l > 1e-4 && (s.flags.compress && d < l || s.flags.stretch && d > l) {
			stretch(l)
		}
		p.branch(b)
		return
	}
	ch := c.bones[1]
	if soft == 0 && !s.flags.stretch && p.solveScaledIK(b, ch, target, mix, s.flags.positive) {
		return
	}
	arm := p.world[ch].origin().sub(w.origin())
	l1, l2 := arm.length(), p.world[ch].axis().length()*math.Abs(p.resource.lengths[ch])
	if l1 < 1e-4 || l2 < 1e-4 {
		if l1 == 0 {
			arm = w.axis()
		}
		p.turn(b, dir.angle()-arm.angle(), mix)
		p.branch(b)
		return
	}
	total := l1 + l2
	extend := s.flags.stretch && d > total
	delta := dir.angle() - arm.angle()
	if !extend {
		if soft > 0 && d > total-soft {
			d = total - soft*math.Exp(-(d-total+soft)/soft)
		}
		d = min(total-1e-6, max(math.Abs(l1-l2)+1e-6, d))
		cos := (l1*l1 + d*d - l2*l2) / (2 * l1 * d)
		angle := math.Acos(max(-1, min(1, cos))) / deg * w.sign()
		if !s.flags.positive {
			angle = -angle
		}
		delta -= angle
	}
	p.turn(b, delta, mix)
	p.branch(b)
	child := p.world[ch]
	p.turn(ch, target.sub(child.origin()).angle()-child.axis().angle(), mix)
	if extend {
		stretch(total)
		p.branch(b)
	} else {
		p.branch(ch)
	}
}

// The tip of a two-bone chain traces an ellipse when the upper bone
// has different X and Y scales. Solve in its parent's coordinate space.
func (p *Player) solveScaledIK(b, ch int, target point, mix float64, positive bool) bool {
	upper, lower := &p.local[b], &p.local[ch]
	x, y := upper.v[sx], upper.v[sy]
	if math.Abs(math.Abs(x)-math.Abs(y)) < 1e-5 || upper.mode != 0 || lower.mode != 0 ||
		upper.v[hx] != 0 || upper.v[hy] != 0 || p.resource.parents[ch] != b {
		return false
	}
	length := lower.v[sx] * p.resource.lengths[ch]
	start := x * lower.v[tx]
	l, rx, ry := math.Abs(start), math.Abs(x*length), math.Abs(y*length)
	if min(l, rx, ry) < 1e-6 {
		return false
	}
	if parent := p.resource.parents[b]; parent >= 0 {
		target = p.world[parent].inverse().apply(target)
	}
	goal := target.sub(point{upper.v[tx], upper.v[ty]})
	// With u = cos(elbow), distance² = (l + rx*u)² + ry²*(1-u²).
	a, h := rx*rx-ry*ry, l*rx
	c := l*l + ry*ry - goal.x*goal.x - goal.y*goal.y
	discriminant := h*h - a*c
	u := -h / a
	if discriminant >= 0 {
		u = -c / (h + math.Sqrt(discriminant))
	}
	u = min(1, max(-1, u))
	v := math.Sqrt(1 - u*u)
	if !positive {
		v = -v
	}
	axis := math.Copysign(1, start)
	elbow := point{u * math.Copysign(1, start*x*length), v * math.Copysign(1, start*y*length)}
	shoulder := goal.angle() - (point{start + axis*rx*u, y*lower.v[ty] + axis*ry*v}).angle()
	upper.v[rot] += mix * wrap(shoulder-upper.v[rot])
	lower.v[rot] += mix * wrap(elbow.angle()-lower.v[hx]-lower.v[rot])
	p.branch(b)
	return true
}

func (p *Player) commitTargets(c *constraint) {
	for _, bone := range c.affected {
		if bone.targeted && !c.localTarget {
			p.updateLocal(bone.index)
		} else {
			p.updateBone(bone.index)
		}
	}
}

func (p *Player) follow(c *constraint, mix values) {
	w := p.world[c.target]
	src := p.local[c.target].v
	if !c.localSource {
		src = w.properties()
		src[tx], src[ty] = w.Apply(c.offset[tx], c.offset[ty])
	}
	var dst, amount values
	for _, m := range c.mapping {
		v := (src[m.from]-m.origin)*m.scale + m.offset
		if c.clamp {
			v = min(max(m.offset, m.limit), max(min(m.offset, m.limit), v))
		}
		offset := c.offset[m.to]
		if !c.localSource {
			if (m.to == tx || m.to == ty) && (m.from == tx || m.from == ty) {
				offset = 0
			}
			if m.to == rot || m.to == hy {
				offset *= w.sign()
			}
		}
		dst[m.to] += v + offset
		amount[m.to] = mix[m.to]
	}
	if amount == (values{}) {
		return
	}
	for _, b := range c.bones {
		m := p.world[b]
		v := p.local[b].v
		if !c.localTarget {
			v = m.properties()
		}
		for j, alpha := range amount {
			if alpha == 0 {
				continue
			}
			if c.additive {
				if j == sx || j == sy {
					v[j] *= lerp(1, dst[j], alpha)
				} else {
					v[j] += dst[j] * alpha
				}
			} else if j == rot || j == hy {
				v[j] += wrap(dst[j]-v[j]) * alpha
			} else {
				v[j] = lerp(v[j], dst[j], alpha)
			}
		}
		if c.localTarget {
			p.local[b].v = v
		} else {
			p.world[b] = transform{v: v}.matrix()
		}
	}
	p.commitTargets(c)
}

type spring struct{ pos, vel, last point }
type simulation struct {
	origin, tip spring
	rest        float64
	ready       bool
}

func (s *spring) step(now point, n int, dt, mass, keep, limit float64, v values) {
	s.pos = s.pos.sub(now.sub(s.last).mul(v[0]))
	s.last = now
	force := point{v[4] * 100, -v[5] * 100}
	for range n {
		s.vel = s.vel.add(force.sub(s.pos.mul(v[1])).mul(dt / mass)).mul(keep)
		if speed := s.vel.length(); speed > limit {
			s.vel = s.vel.mul(limit / speed)
		}
		s.pos = s.pos.add(s.vel.mul(dt))
	}
}
func (p *Player) physics(c *constraint, s *constraintState, dt float64) {
	i := c.target
	w := p.world[i]
	axis := w.axis().length()
	if axis == 0 {
		axis = 1
	}
	l := max(10, p.resource.lengths[i]*axis)
	from := w.axis().mul(l / axis)
	tip := w.origin().add(from)
	sim, v := &s.sim, s.v
	if !sim.ready {
		sim.ready = true
		sim.origin.last, sim.tip.last = w.origin(), tip
	}
	if dt > 0 {
		step := 1 / c.fps
		sim.rest += dt
		steps := math.Floor(sim.rest / step)
		sim.rest -= steps * step
		if steps >= 1 {
			mass := v[3]
			if mass <= 0 {
				mass = 1
			}
			keep := math.Pow(clamp(v[2]), 60*step)
			n := int(min(steps, c.fps))
			sim.origin.step(w.origin(), n, step, mass, keep, c.limit, v)
			sim.tip.step(tip, n, step, mass, keep, c.limit, v)
		}
	}
	mix := v[6]
	if mix == 0 {
		return
	}
	w.X += sim.origin.pos.x * c.offset[tx] * mix
	w.Y += sim.origin.pos.y * c.offset[ty] * mix
	to := from.add(sim.tip.pos)
	angle := wrap(to.angle()-from.angle()) * mix
	w.rotate(angle * c.offset[rot])
	if c.offset[hx] != 0 {
		sn, cs := math.Sincos(angle * c.offset[hx] * deg)
		w.A, w.B = w.A*cs-w.B*sn, w.A*sn+w.B*cs
	}
	if c.offset[sx] != 0 {
		scale := lerp(1, to.length()/l, c.offset[sx]*mix)
		w.A *= scale
		w.B *= scale
		switch c.scaleY {
		case "uniform":
			w.C *= scale
			w.D *= scale
		case "volume":
			x := math.Abs(scale)
			k := 4 - 3.67347*x
			if x >= .7 {
				k = 1 / x
			}
			w.C *= k
			w.D *= k
		}
	}
	p.world[i] = w
	p.updateLocal(i)
	p.children(i)
}
