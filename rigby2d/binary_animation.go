package rigby2d

import "encoding/binary"

func (r *binaryReader) animation() *animationFile {
	a := &animationFile{
		Slots: make(map[string]channels), Bones: make(map[string]channels),
		IK: make(channels), Transform: make(channels),
		Attachments: make(map[string]map[string]map[string]channels),
	}
	r.uint() // total timeline count
	for range r.count() {
		name := r.slot()
		ch := make(channels)
		for range r.count() {
			kind := r.enum([]string{"attachment", "rgba", "", "rgba2"})
			ch[kind] = r.keys(kind)
		}
		a.Slots[name] = ch
	}
	for range r.count() {
		name := r.bone()
		ch := make(channels)
		for range r.count() {
			kind := r.enum([]string{"rotate", "translate", "translatex", "translatey", "scale", "scalex", "scaley", "shear", "shearx", "sheary"})
			ch[kind] = r.keys(kind)
		}
		a.Bones[name] = ch
	}
	constraints := r.f.Constraints
	for range r.count() {
		name := constraints[r.index(len(constraints))].Name
		a.IK[name] = r.keys("ik")
	}
	if r.v42 {
		r.zero("4.2 transform keys")
		r.zero("4.2 path keys")
		r.zero("4.2 physics keys")
	} else {
		for range r.count() {
			name := constraints[r.index(len(constraints))].Name
			a.Transform[name] = r.keys("transform")
		}
		a.Path = r.constraintKeys([]string{"position"}, false)
		a.Physics = r.constraintKeys([]string{"inertia", "strength", "damping", "", "mass", "wind", "gravity", "mix"}, true)
		a.Slider = r.constraintKeys([]string{"", "mix"}, false)
	}
	for range r.count() {
		name := r.f.Skins[r.index(len(r.f.Skins))].Name
		slots := make(map[string]map[string]channels)
		for range r.count() {
			slot := r.slot()
			atts := make(map[string]channels)
			for range r.count() {
				att := r.ref()
				kind := r.enum([]string{"deform", "sequence"})
				if atts[att] == nil {
					atts[att] = make(channels)
				}
				atts[att][kind] = r.keys(kind)
			}
			slots[slot] = atts
		}
		a.Attachments[name] = slots
	}
	for range r.count() {
		order := orderFile{Time: r.float()}
		for range r.count() {
			order.Offsets = append(order.Offsets, slotOffset{r.slot(), int(int32(r.uint()))})
		}
		a.DrawOrder = append(a.DrawOrder, order)
	}
	if !r.v42 {
		r.zero("animation section")
	}
	for range r.count() {
		e := eventFile{Time: r.float(), Name: r.events[r.index(len(r.events))], Int: r.signed(), Float: r.num()}
		if r.byte() != 0 {
			e.String = new(r.str())
		}
		if r.f.Events[e.Name].Audio != "" {
			e.Volume, e.Balance = r.num(), r.num()
		}
		a.Events = append(a.Events, e)
	}
	if !r.v42 && r.extra {
		r.take(4)
	}
	return a
}

func (r *binaryReader) constraintKeys(kinds []string, global bool) map[string]channels {
	n := r.count()
	if n == 0 {
		return nil
	}
	out := make(map[string]channels)
	constraints := r.f.Constraints
	for range n {
		var name string
		if global {
			if i := r.index(len(constraints) + 1); i != 0 {
				name = constraints[i-1].Name
			}
		} else {
			name = constraints[r.index(len(constraints))].Name
		}
		ch := make(channels)
		for range r.count() {
			kind := r.enum(kinds)
			ch[kind] = r.keys(kind)
		}
		out[name] = ch
	}
	return out
}

func (r *binaryReader) curve(components int) curveFile {
	switch r.byte() {
	case 0:
		return curveFile{}
	case 1:
		return curveFile{Stepped: true}
	case 2:
		return curveFile{Points: r.floats(components * 4)}
	default:
		panic(binaryError("invalid interpolation"))
	}
}

// A segment's control points are stored with its second key. Deform keys
// place them before the sparse vertices, other numeric keys after the values.
func (r *binaryReader) keys(kind string) []keyFile {
	n := r.count()
	if kind != "sequence" && kind != "attachment" {
		r.uint()
	}
	var keys []keyFile
	for i := range n {
		var k keyFile
		var flags byte
		if kind == "ik" {
			flags = r.byte()
		}
		k.Time = r.float()
		components := 1
		switch kind {
		case "attachment":
			k.Name = r.ref()
			components = 0
		case "rgba":
			k.Color = r.color(4)
			components = 4
		case "rgba2":
			k.Light, k.Dark = r.color(4), r.color(3)
			components = 7
		case "translate", "scale", "shear":
			k.X, k.Y = r.num(), r.num()
			components = 2
		case "ik":
			k.Mix = r.mix(flags)
			if flags&4 != 0 {
				k.Softness = r.float()
			}
			k.BendPositive, k.Compress, k.Stretch = new(flags&8 != 0), flags&16 != 0, flags&32 != 0
			if flags&64 != 0 && i != 0 {
				keys[i-1].Curve.Stepped = true
			} else if flags&128 != 0 {
				cp := r.floats(8)
				if i != 0 {
					keys[i-1].Curve.Points = cp
				}
			}
			components = 0
		case "transform":
			k.ConstraintMix = r.mixes(63)
			components = 6
		case "deform":
			if i != 0 {
				keys[i-1].Curve = r.curve(1)
			}
			if size := r.count(); size != 0 {
				k.Offset = r.uint()
				k.Vertices = r.floats(size)
			}
			components = 0
		case "sequence":
			code := binary.BigEndian.Uint32(r.take(4))
			modes := [...]string{"hold", "once", "loop", "pingpong", "onceReverse", "loopReverse", "pingpongReverse"}
			if code&15 >= uint32(len(modes)) {
				panic(binaryError("invalid sequence mode"))
			}
			k.Mode, k.Index, k.Delay = modes[code&15], int(code>>4), r.num()
			components = 0
		default:
			k.Value.Number = r.num()
		}
		if i != 0 && components > 0 {
			keys[i-1].Curve = r.curve(components)
		}
		keys = append(keys, k)
	}
	return keys
}
