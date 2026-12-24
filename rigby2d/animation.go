package rigby2d

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

type animation struct {
	timelines []timeline
	events    []Event
	duration  float64
}

type targetKind uint8

const (
	boneValues targetKind = iota
	boneMode
	slotColor
	slotImage
	deform
	sequence
	drawOrder
	constraintValues
	ikValues
)

// A timeline replaces a contiguous range of transform, color or constraint
// components. Discrete properties only change at half influence.
type timeline struct {
	att                  *attachment
	keys                 []key
	target, start, count int
	kind                 targetKind
}
type key struct {
	name        string
	curves      [][4]float64
	vertices    []float64
	order       []int
	v           values
	time, delay float64
	index       int
	flags       ikFlags
	stepped     bool
}

func (a *animation) compile(r *Resource, src *animationFile, events map[string]eventFile, absolute bool) error {
	for name, channels := range src.Bones {
		i, ok := r.bones[name]
		if !ok {
			return fmt.Errorf("unknown bone %q", name)
		}
		for _, kind := range []string{"rotate", "translate", "scale", "shear", "translatex", "translatey", "scalex", "scaley", "shearx", "sheary", "inherit", "transform"} {
			keys := channels[kind]
			if len(keys) == 0 {
				continue
			}
			t := timeline{target: i, kind: boneValues, count: 1}
			switch kind {
			case "translate":
				t.start, t.count = tx, 2
			case "translatex":
				t.start = tx
			case "translatey":
				t.start = ty
			case "scale":
				t.start, t.count = sx, 2
			case "scalex":
				t.start = sx
			case "scaley":
				t.start = sy
			case "shear":
				t.start, t.count = hy, 2
			case "shearx":
				t.start = hx
			case "sheary":
				t.start = hy
			case "inherit", "transform":
				t.kind = boneMode
			}
			def := 0.
			if t.start == sx || t.start == sy {
				def = 1
			}
			for _, k := range keys {
				v := values{fallback(k.Value.number, fallback(k.Angle, def))}
				if t.count == 2 {
					v[0], v[1] = fallback(k.X, def), fallback(k.Y, def)
				}
				frame := key{time: k.Time, v: v}
				if t.kind == boneMode {
					frame.index = int(inheritance(cmp.Or(k.Inherit, k.Value.text)))
				}
				t.keys = append(t.keys, frame)
			}
			a.add(t, keys, absolute)
		}
	}
	for name, channels := range src.Slots {
		i, ok := r.slots[name]
		if !ok {
			return fmt.Errorf("unknown slot %q", name)
		}
		for _, kind := range []string{"attachment", "color", "rgba", "rgb", "alpha", "twoColor", "rgba2", "rgb2"} {
			keys := channels[kind]
			if len(keys) == 0 {
				continue
			}
			t := timeline{kind: slotColor, target: i, count: 4}
			switch kind {
			case "attachment":
				t.kind = slotImage
			case "rgb":
				t.count = 3
			case "alpha":
				t.start, t.count = 3, 1
			case "twoColor", "rgba2":
				t.count = 7
			case "rgb2":
				t.count = 6
			}
			for _, k := range keys {
				v := color(cmp.Or(k.Color, k.Light), k.Dark)
				if kind == "alpha" {
					v[0] = fallback(k.Value.number, 0)
				}
				if kind == "rgb2" {
					copy(v[3:6], v[4:7])
				}
				t.keys = append(t.keys, key{time: k.Time, name: k.Name, v: v})
			}
			a.add(t, keys, absolute)
		}
	}
	for skin, slots := range src.Deform {
		for slot, atts := range slots {
			for name, keys := range atts {
				if err := a.attachmentTimeline(r, skin, slot, name, "deform", keys, absolute); err != nil {
					return err
				}
			}
		}
	}
	for skin, slots := range src.Attachments {
		for slot, atts := range slots {
			for name, channels := range atts {
				for kind, keys := range channels {
					if err := a.attachmentTimeline(r, skin, slot, name, kind, keys, absolute); err != nil {
						return err
					}
				}
			}
		}
	}
	if len(src.DrawOrder) > 0 {
		t := timeline{kind: drawOrder}
		for _, k := range src.DrawOrder {
			order := make([]int, len(r.slots))
			moved := make([]bool, len(order))
			for _, v := range k.Offsets {
				i, ok := r.slots[v.Slot]
				j := i + v.Offset
				if !ok || j < 0 || j >= len(order) || order[j] != 0 || moved[i] {
					return fmt.Errorf("invalid draw order at slot %q", v.Slot)
				}
				order[j] = i + 1
				moved[i] = true
			}
			next := 0
			for j := range order {
				if order[j] != 0 {
					order[j]--
					continue
				}
				for moved[next] {
					next++
				}
				order[j] = next
				next++
			}
			t.keys = append(t.keys, key{time: k.Time, order: order})
		}
		a.add(t, nil, absolute)
	}
	for _, k := range src.Events {
		d := events[k.Name]
		a.events = append(a.events, Event{Name: k.Name, Time: k.Time, Int: fallback(k.Int, fallback(d.Int, 0)), Float: fallback(k.Float, fallback(d.Float, 0)), String: fallback(k.String, fallback(d.String, "")), Audio: d.Audio, Volume: fallback(k.Volume, fallback(d.Volume, 1)), Balance: fallback(k.Balance, fallback(d.Balance, 0))})
		a.duration = max(a.duration, k.Time)
	}
	slices.SortStableFunc(a.events, func(l, r Event) int { return cmp.Compare(l.Time, r.Time) })
	a.constraintTimelines(r, src, absolute)
	return nil
}

func (a *animation) attachmentTimeline(r *Resource, skin, slot, name, kind string, keys []keyFile, absolute bool) error {
	if len(keys) == 0 {
		return nil
	}
	i, ok := r.slots[slot]
	if !ok {
		return fmt.Errorf("unknown slot %q", slot)
	}
	att := r.lookup(skin, i, name)
	if att == nil {
		return fmt.Errorf("unknown attachment %q", name)
	}
	t := timeline{target: i, att: att}
	switch kind {
	case "deform":
		if att.mesh == nil {
			return fmt.Errorf("cannot deform %q", name)
		}
		t.kind, t.start, t.count = deform, r.deformIndex(att), att.mesh.deformLength()
		for _, k := range keys {
			if k.Offset < 0 || k.Offset > t.count-len(k.Vertices) {
				return fmt.Errorf("invalid deform range on %q", name)
			}
			t.keys = append(t.keys, key{time: k.Time, vertices: k.Vertices, index: k.Offset})
		}
	case "sequence":
		if len(att.frames) == 0 {
			return fmt.Errorf("missing image sequence on %q", name)
		}
		t.kind = sequence
		delay := 0.
		for _, k := range keys {
			delay = fallback(k.Delay, delay)
			t.keys = append(t.keys, key{time: k.Time, name: k.Mode, index: k.Index, delay: delay})
		}
	default:
		return fmt.Errorf("unsupported attachment timeline %q", kind)
	}
	a.add(t, keys, absolute)
	return nil
}

func (a *animation) add(t timeline, src []keyFile, absolute bool) {
	if len(t.keys) == 0 {
		return
	}
	ordered := true
	for i := range t.keys {
		k := &t.keys[i]
		if i > 0 && k.time < t.keys[i-1].time {
			ordered = false
		}
		a.duration = max(a.duration, k.time)
		if i >= len(src)-1 || t.kind == ikValues {
			continue
		}
		raw := &src[i]
		k.stepped = raw.Curve.stepped
		cp := raw.Curve.points
		if raw.Curve.normalized {
			cp = []float64{cp[0], raw.C2, fallback(raw.C3, 1), fallback(raw.C4, 1)}
		}
		next := &t.keys[i+1]
		span := next.time - k.time
		if span <= 0 {
			continue
		}
		for j := 0; j+3 < len(cp) && j < 28; j += 4 {
			b := [4]float64(cp[j : j+4])
			if !raw.Curve.normalized && (absolute || len(cp) > 4) {
				v, d := k.v[j/4], next.v[j/4]-k.v[j/4]
				if t.kind == deform {
					v, d = 0, 1
				}
				b[0], b[2] = (b[0]-k.time)/span, (b[2]-k.time)/span
				if math.Abs(d) < 1e-9 {
					b[1], b[3] = 0, 1
				} else {
					b[1], b[3] = (b[1]-v)/d, (b[3]-v)/d
				}
				for z := range b {
					b[z] = math.Floor(b[z]*1e5+.5) / 1e5
				}
			}
			b[0], b[2] = clamp(b[0]), clamp(b[2])
			k.curves = append(k.curves, b)
		}
	}
	if !ordered {
		slices.SortStableFunc(t.keys, func(l, r key) int { return cmp.Compare(l.time, r.time) })
	}
	a.timelines = append(a.timelines, t)
}

func cubic(a, b, c, d, t float64) float64 {
	u := 1 - t
	return u*u*u*a + 3*u*u*t*b + 3*u*t*t*c + t*t*t*d
}
func derivative(a, b, c, d, t float64) float64 {
	u := 1 - t
	return 3*u*u*(b-a) + 6*u*t*(c-b) + 3*t*t*(d-c)
}
func (k *key) ease(t float64, i int) float64 {
	if k.stepped {
		return 0
	}
	if len(k.curves) == 0 || t == 0 {
		return t
	}
	if i >= len(k.curves) {
		i = 0
	}
	b := k.curves[i]
	u := t
	for range 8 {
		e := cubic(0, b[0], b[2], 1, u) - t
		if math.Abs(e) < 1e-5 {
			return cubic(0, b[1], b[3], 1, u)
		}
		d := derivative(0, b[0], b[2], 1, u)
		if math.Abs(d) < 1e-6 {
			break
		}
		u = clamp(u - e/d)
	}
	lo, hi := 0., 1.
	u = t
	for range 30 {
		v := cubic(0, b[0], b[2], 1, u)
		if math.Abs(v-t) < 1e-5 {
			break
		}
		if v < t {
			lo = u
		} else {
			hi = u
		}
		u = (lo + hi) * .5
	}
	return cubic(0, b[1], b[3], 1, u)
}

func (k *key) frame(time float64, count int) int {
	f := max(0, k.index)
	if count < 2 || k.name == "" || k.name == "hold" {
		return min(count-1, f)
	}
	if k.delay > 0 {
		f += int(math.Floor((time-k.time)/k.delay + 1e-6))
	}
	switch strings.TrimSuffix(k.name, "Reverse") {
	case "loop":
		f %= count
	case "pingpong":
		period := 2 * (count - 1)
		f %= period
		if f >= count {
			f = period - f
		}
	default:
		f = min(f, count-1)
	}
	if strings.HasSuffix(k.name, "Reverse") {
		return count - 1 - f
	}
	return f
}

func (p *Player) apply(a *animation, time, alpha float64, additive bool) {
	if alpha <= 0 {
		return
	}
	alpha = min(alpha, 1)
	hold := alpha >= .5
	for i := range a.timelines {
		t := &a.timelines[i]
		n := sort.Search(len(t.keys), func(i int) bool { return t.keys[i].time > time })
		var k, next *key
		var f float64
		if n != 0 {
			k = &t.keys[n-1]
			next = k
			if n < len(t.keys) {
				next = &t.keys[n]
				f = (time - k.time) / (next.time - k.time)
			}
		}
		id := t.target
		var setup, dst *values
		switch t.kind {
		case boneMode:
			if hold {
				mode := p.resource.setup[id].mode
				if k != nil {
					mode = uint8(k.index)
				}
				p.local[id].mode = mode
			}
			continue
		case slotImage:
			if hold {
				name := p.resource.slotData[id].attachment
				if k != nil {
					name = k.name
				}
				p.slots[id].name = name
			}
			continue
		case drawOrder:
			if hold {
				if k == nil {
					p.order = nil
				} else {
					p.order = k.order
				}
			}
			continue
		case sequence:
			if hold && k != nil && p.slots[id].name == t.att.name {
				p.slots[id].frame = k.frame(time, len(t.att.frames))
			}
			continue
		case deform:
			p.applyDeform(t, k, next, f, alpha, additive)
			continue
		case boneValues:
			setup, dst = &p.resource.setup[id].v, &p.local[id].v
		case slotColor:
			setup, dst = &p.resource.slotData[id].color, &p.slots[id].color
		case ikValues, constraintValues:
			c := &p.resource.constraints[id]
			setup, dst = &c.setup, &p.states[id].v
			if t.kind == ikValues && hold {
				p.states[id].flags = c.flags
				if k != nil {
					p.states[id].flags = k.flags
				}
			}
		}
		for j := range t.count {
			at := t.start + j
			if t.kind == slotColor && t.count == 6 && j >= 3 {
				at++
			}
			if t.kind == boneValues && t.count == 2 && t.start == hy {
				at = hx - j
			}
			v := setup[at]
			if k != nil {
				v = lerp(k.v[j], next.v[j], k.ease(f, j))
				if t.kind == boneValues {
					if at == sx || at == sy {
						v *= setup[at]
					} else {
						v += setup[at]
					}
				}
			}
			if additive && t.kind == boneValues {
				dst[at] += (v - setup[at]) * alpha
			} else {
				dst[at] = lerp(dst[at], v, alpha)
			}
		}
	}
}

func (p *Player) applyDeform(t *timeline, k, next *key, f, alpha float64, add bool) {
	dst := p.deform[t.start : t.start+t.count]
	// The first key on a mesh replaces whatever was left by the last
	// frame. Unused meshes need no per-frame clearing.
	if !p.deformed[t.start] {
		clear(dst)
		if !add {
			alpha = 1
		}
	} else if !add {
		for i := range dst {
			dst[i] *= 1 - alpha
		}
	}
	p.deformed[t.start] = true
	if k == nil {
		return
	}
	f = k.ease(f, 0)
	for i, v := range k.vertices {
		dst[k.index+i] += v * (1 - f) * alpha
	}
	if f != 0 {
		for i, v := range next.vertices {
			dst[next.index+i] += v * f * alpha
		}
	}
}
