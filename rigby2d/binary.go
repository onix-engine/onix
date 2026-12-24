package rigby2d

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The binary format interleaves variable-length integers, string table
// references, flags and big-endian floats. Only decoder errors are recovered.
type binaryError string
type binaryReader struct {
	f                        *skeletonFile
	links                    map[*attachmentFile]int
	data                     []byte
	refs, events, animations []string
	pos                      int
	v42, extra               bool
}

func readBinary(data []byte, f *skeletonFile) (err error) {
	r := binaryReader{data: data, f: f, pos: 8, links: make(map[*attachmentFile]int)}
	defer func() {
		if cause := recover(); cause != nil {
			if msg, ok := cause.(binaryError); ok {
				err = fmt.Errorf("rigby2d: .skel at byte %d: %s", r.pos, msg)
			} else {
				panic(cause)
			}
		}
	}()
	version := r.str()
	r.v42 = strings.HasPrefix(version, "4.2")
	if !r.v42 && !strings.HasPrefix(version, "4.3") {
		panic(binaryError("unsupported binary version"))
	}
	r.take(8) // origin
	f.Skeleton = &header{version, r.float(), r.float()}
	r.take(4) // reference scale
	r.extra = r.byte() != 0
	if r.extra {
		r.take(4)
		r.str()
		r.str()
	}
	for range r.count() {
		r.refs = append(r.refs, r.str())
	}
	for i := range r.count() {
		b := boneFile{Name: r.str()}
		if i != 0 {
			b.Parent = r.bone()
		}
		b.Rotation, b.X, b.Y = r.float(), r.float(), r.float()
		b.ScaleX, b.ScaleY = r.num(), r.num()
		b.ShearX, b.ShearY = r.float(), r.float()
		if r.v42 {
			b.Length = r.float()
		}
		b.Inherit = r.enum(modes[:])
		if !r.v42 {
			b.Length = r.float()
		}
		b.Skin = r.byte() != 0
		if r.extra {
			r.take(4)
			r.str()
			if !r.v42 {
				r.take(8)
			}
			r.byte()
		}
		f.Bones = append(f.Bones, b)
	}
	for range r.count() {
		s := slotFile{Name: r.str(), Bone: r.bone(), Color: r.color(4)}
		if dark := r.color(4); dark != "ffffffff" {
			s.Dark = dark[2:]
		}
		s.Attachment, s.Blend = r.ref(), r.enum(blends[:])
		if r.extra {
			r.byte()
		}
		f.Slots = append(f.Slots, s)
	}
	if r.v42 {
		for _, kind := range []string{"ik", "transform", "path"} {
			for range r.count() {
				f.Constraints = append(f.Constraints, r.constraint(kind))
			}
		}
		r.zero("physics in 4.2")
	} else {
		for range r.count() {
			f.Constraints = append(f.Constraints, r.constraint(""))
		}
	}
	f.Skins = append(f.Skins, r.skin("default"))
	n := r.count()
	if r.v42 && n != 0 {
		panic(binaryError("unsupported named skins in 4.2"))
	}
	for range n {
		name := r.str()
		if r.extra {
			r.take(4)
		}
		for range r.count() {
			r.bone()
		}
		var names []string
		for range r.count() {
			names = append(names, f.Constraints[r.index(len(f.Constraints))].Name)
		}
		s := r.skin(name)
		s.Constraints = names
		f.Skins = append(f.Skins, s)
	}
	for a, i := range r.links {
		if i < 0 || i >= len(f.Skins) {
			panic(binaryError("invalid linked mesh skin"))
		}
		a.Skin = f.Skins[i].Name
	}
	f.Events = make(map[string]eventFile)
	n = r.count()
	if r.v42 && n != 0 {
		panic(binaryError("unsupported events in 4.2"))
	}
	for range n {
		name := r.str()
		e := eventFile{Int: r.signed(), Float: r.num(), String: new(r.str())}
		if size := r.uint(); size != 0 {
			e.Audio = string(r.take(size - 1))
			e.Volume, e.Balance = r.num(), r.num()
		}
		f.Events[name] = e
		r.events = append(r.events, name)
	}
	f.Animations = make(map[string]*animationFile)
	for range r.count() {
		name := r.str()
		r.animations = append(r.animations, name)
		f.Animations[name] = r.animation()
	}
	for i := range f.Constraints {
		c := &f.Constraints[i]
		if c.Type == "slider" {
			c.Animation = r.animations[r.index(len(r.animations))]
		}
	}
	// Optional extension blocks follow the skeleton. A track player can skip them.
	for r.pos < len(data) {
		if string(r.take(4)) != "RGBY" {
			panic(binaryError("invalid extension block"))
		}
		r.byte()
		r.take(r.uint())
	}
	return nil
}

func (r *binaryReader) take(n int) []byte {
	if n < 0 || n > len(r.data)-r.pos {
		panic(binaryError("unexpected end of data"))
	}
	start := r.pos
	r.pos += n
	return r.data[start:r.pos]
}
func (r *binaryReader) byte() byte { return r.take(1)[0] }
func (r *binaryReader) uint() int {
	var v uint32
	for shift := 0; shift <= 28; shift += 7 {
		b := r.byte()
		if shift == 28 && b > 15 {
			panic(binaryError("varint overflow"))
		}
		v |= uint32(b&127) << shift
		if b < 128 {
			return int(v)
		}
	}
	panic(binaryError("unterminated varint"))
}
func (r *binaryReader) signed() *int { v := uint32(r.uint()); return new(int(v>>1) ^ -int(v&1)) }
func (r *binaryReader) zero(what string) {
	if r.uint() != 0 {
		panic(binaryError("unsupported " + what))
	}
}
func (r *binaryReader) count() int {
	n := r.uint()
	if n < 0 || n > len(r.data)-r.pos {
		panic(binaryError("invalid count"))
	}
	return n
}
func (r *binaryReader) index(n int) int {
	i := r.uint()
	if i < 0 || i >= n {
		panic(binaryError("index out of range"))
	}
	return i
}
func (r *binaryReader) enum(options []string) string {
	i := r.byte()
	if int(i) >= len(options) || options[i] == "" {
		panic(binaryError(fmt.Sprintf("unsupported code %d", i)))
	}
	return options[i]
}
func (r *binaryReader) str() string {
	n := r.uint()
	if n == 0 {
		return ""
	}
	return string(r.take(n - 1))
}
func (r *binaryReader) ref() string {
	n := r.index(len(r.refs) + 1)
	if n == 0 {
		return ""
	}
	return r.refs[n-1]
}
func (r *binaryReader) bone() string       { return r.f.Bones[r.index(len(r.f.Bones))].Name }
func (r *binaryReader) slot() string       { return r.f.Slots[r.index(len(r.f.Slots))].Name }
func (r *binaryReader) color(n int) string { return hex.EncodeToString(r.take(n)) }
func (r *binaryReader) float() float64 {
	f := float64(math.Float32frombits(binary.BigEndian.Uint32(r.take(4))))
	if !finite(f) {
		panic(binaryError("non-finite float"))
	}
	// Recover the shortest decimal spelling of the encoded float. Keeping
	// widened float32 noise here can move an IK chain across its reach limit.
	if f == math.Trunc(f) {
		return f
	}
	var buf [24]byte
	v, _ := strconv.ParseFloat(string(strconv.AppendFloat(buf[:0], f, 'g', -1, 32)), 64)
	return v
}
func (r *binaryReader) num() *float64 { return new(r.float()) }
func (r *binaryReader) floats(n int) []float64 {
	if n < 0 || n > (len(r.data)-r.pos)/4 {
		panic(binaryError("invalid float count"))
	}
	v := make([]float64, n)
	for i := range v {
		v[i] = r.float()
	}
	return v
}
func (r *binaryReader) mix(flags byte) *float64 {
	if flags&1 == 0 {
		return new(0.)
	}
	if flags&2 == 0 {
		return new(1.)
	}
	return r.num()
}

func (r *binaryReader) constraint(kind string) constraintFile {
	c := constraintFile{Name: r.str()}
	if r.v42 {
		c.Order = new(r.uint())
		if kind == "path" {
			c.Skin = r.byte() != 0
		}
	} else {
		kind = r.enum([]string{"ik", "path", "transform", "physics", "slider"})
	}
	c.Type = kind
	if kind != "physics" && kind != "slider" {
		for range r.count() {
			c.Bones = append(c.Bones, r.bone())
		}
	}
	switch kind {
	case "ik":
		c.Target = r.bone()
		flags := r.byte()
		if r.v42 {
			if flags&^2 != 32 {
				panic(binaryError("unsupported 4.2 IK flags"))
			}
			c.BendPositive = new(flags&2 != 0)
		} else {
			if flags&^0x65 != 0 {
				panic(binaryError("unsupported IK flags"))
			}
			c.Skin = flags&1 != 0
			c.BendPositive = new(flags&4 == 0)
			c.Mix = r.mix(flags >> 5)
		}
	case "path":
		c.Target = r.slot()
		flags := r.byte()
		if !r.v42 {
			c.Skin = flags&1 != 0
			flags >>= 1
		}
		if flags>>3 > 2 {
			panic(binaryError("invalid path mode"))
		}
		c.PositionMode = []string{"fixed", "percent"}[flags&1]
		c.SpacingMode = []string{"length", "fixed", "percent", "proportional"}[(flags>>1)&3]
		c.RotateMode = []string{"tangent", "chain", "chainScale"}[flags>>3]
		c.Position, c.Spacing = r.float(), r.float()
		c.MixRotate, c.MixX, c.MixY = r.num(), r.num(), r.num()
	case "transform":
		c.Target = r.bone()
		flags := r.byte()
		if r.v42 {
			if flags&7 != 0 {
				panic(binaryError("unsupported transform flags in 4.2"))
			}
			flags >>= 3
		} else {
			c.Skin, c.LocalSource, c.LocalTarget = flags&1 != 0, new(flags&2 != 0), new(flags&4 != 0)
			c.Additive, c.Clamp = flags&8 != 0, flags&16 != 0
			c.Properties = make(map[string]propertyFile)
			for range flags >> 5 {
				from := r.enum(properties[:])
				prop := propertyFile{Offset: r.float(), To: make(map[string]mappingFile)}
				for range r.count() {
					to := r.enum(properties[:])
					prop.To[to] = mappingFile{Offset: r.float(), Max: r.num(), Scale: r.num()}
				}
				c.Properties[from] = prop
			}
			flags = r.byte()
		}
		var y float64
		for i, dst := range []*float64{&c.Rotation, &c.X, &c.Y, &c.ScaleX, &y, &c.ShearY} {
			if flags&(1<<i) != 0 {
				*dst = r.float()
			}
		}
		c.ScaleY.Number = &y
		flags = r.byte()
		if r.v42 {
			if flags&1 != 0 {
				c.ShearY = r.float()
			}
			flags >>= 1
		}
		c.ConstraintMix = r.mixes(flags)
		if !r.v42 {
			// The binary file stores zero for unused properties. A Y mix
			// equal to the recorded X mix inherits X's effective default.
			var mapped [6]bool
			for _, property := range c.Properties {
				for i, name := range properties {
					if _, ok := property.To[name]; ok {
						mapped[i] = true
					}
				}
			}
			if *c.MixY == *c.MixX {
				c.MixY = nil
			}
			if *c.MixScaleY == *c.MixScaleX {
				c.MixScaleY = nil
			}
			if !mapped[tx] {
				c.MixX = nil
			}
			if !mapped[sx] {
				c.MixScaleX = nil
			}
		}
	case "physics":
		c.Bone = r.bone()
		flags := r.byte()
		c.Skin = flags&1 != 0
		for i, dst := range []*float64{&c.X, &c.Y, &c.Rotate, &c.ScaleX, &c.ShearX} {
			if flags&(2<<i) != 0 {
				*dst = r.float()
			}
		}
		if c.ScaleX < -2 {
			c.ScaleX, c.ScaleY.Text = -2-c.ScaleX, "volume"
		} else if c.ScaleX < 0 {
			c.ScaleX, c.ScaleY.Text = -1-c.ScaleX, "uniform"
		}
		if flags&64 != 0 {
			c.Limit = r.num()
		}
		c.FPS = new(float64(r.byte()))
		c.Inertia, c.Strength, c.Damping = r.num(), r.num(), r.num()
		if flags&128 != 0 {
			mass := r.float()
			if mass == 0 {
				panic(binaryError("invalid inverse mass"))
			}
			c.Mass = new(1 / mass)
		}
		c.Wind, c.Gravity = r.float(), r.float()
		global := r.byte()
		if global&128 != 0 {
			panic(binaryError("unsupported physics flags"))
		}
		for i, dst := range []*bool{&c.InertiaGlobal, &c.StrengthGlobal, &c.DampingGlobal, &c.MassGlobal, &c.WindGlobal, &c.GravityGlobal, &c.MixGlobal} {
			*dst = global&(1<<i) != 0
		}
	case "slider":
		flags := r.byte()
		c.Skin, c.Loop, c.Additive, c.Local = flags&1 != 0, flags&2 != 0, flags&4 != 0, flags&128 != 0
		if flags&8 != 0 {
			c.Time = r.float()
		}
		c.Mix = r.mix(flags >> 4)
		if flags&64 != 0 {
			c.Bone = r.bone()
			c.Property = r.enum(properties[:])
			if r.float() != 0 || r.float() != 0 {
				panic(binaryError("unsupported slider offsets"))
			}
			c.Scale = r.num()
		}
	}
	return c
}

func (r *binaryReader) mixes(flags byte) ConstraintMix {
	var m ConstraintMix
	for i, dst := range []**float64{&m.MixRotate, &m.MixX, &m.MixY, &m.MixScaleX, &m.MixScaleY, &m.MixShearY} {
		if flags&(1<<i) != 0 {
			*dst = r.num()
		} else {
			*dst = new(0.)
		}
	}
	return m
}

func (r *binaryReader) skin(name string) skinFile {
	skin := skinFile{Name: name, Attachments: make(map[string]map[string]*attachmentFile)}
	for range r.count() {
		slot := r.slot()
		atts := make(map[string]*attachmentFile)
		for range r.count() {
			key := r.ref()
			atts[key] = r.attachment()
		}
		skin.Attachments[slot] = atts
	}
	return skin
}
func (r *binaryReader) attachment() *attachmentFile {
	flags := r.byte()
	a := &attachmentFile{}
	kind := flags & 7
	if flags&8 != 0 {
		a.Name = r.ref()
	}
	switch kind {
	case 1, 4, 6:
		weighted := flags&16 != 0
		switch kind {
		case 1:
			a.Type = "boundingbox"
		case 6:
			a.Type = "clipping"
			a.End = r.slot()
			a.Inverse = flags&64 != 0
		case 4:
			a.Type = "path"
			a.Closed, a.ConstantSpeed = flags&16 != 0, new(flags&32 != 0)
			weighted = flags&64 != 0
		}
		r.vertices(a, weighted)
		if kind == 4 {
			a.Lengths = r.floats(a.VertexCount / 3)
		}
		if r.extra {
			r.take(4)
		}
	case 3:
		if flags&0x70 != 0 {
			panic(binaryError("unsupported linked mesh flags"))
		}
		a.Type = "linkedmesh"
		r.slot()
		r.links[a] = r.uint()
		a.Source = r.ref()
		a.Timelines = new(flags&128 != 0)
		if r.extra {
			r.take(8)
		}
	case 0, 2:
		if flags&16 != 0 {
			a.Path = r.ref()
		}
		if flags&32 != 0 {
			a.Color = r.color(4)
		}
		if flags&64 != 0 {
			a.Sequence = &sequenceFile{Count: r.uint(), Start: new(r.uint()), Digits: r.uint(), Setup: r.uint()}
		}
		if kind == 0 {
			if flags&128 != 0 {
				a.Rotation = r.float()
			}
			a.X, a.Y = r.float(), r.float()
			a.ScaleX, a.ScaleY = r.num(), r.num()
			a.Width, a.Height = r.float(), r.float()
			return a
		}
		a.Type = "mesh"
		hull := r.uint()
		r.vertices(a, flags&128 != 0)
		a.UVs = r.floats(a.VertexCount * 2)
		if hull < 0 || hull > a.VertexCount {
			panic(binaryError("invalid mesh hull"))
		}
		for range 3 * (2*a.VertexCount - hull - 2) {
			a.Triangles = append(a.Triangles, uint32(r.uint()))
		}
		if !r.v42 && r.byte() != 0 {
			panic(binaryError("unsupported mesh options"))
		}
		if r.extra {
			for range r.count() {
				r.uint()
			}
			r.take(8)
		}
	default:
		panic(binaryError("unsupported attachment type"))
	}
	return a
}
func (r *binaryReader) vertices(a *attachmentFile, weighted bool) {
	a.VertexCount = r.count()
	if !weighted {
		a.Vertices = r.floats(2 * a.VertexCount)
		return
	}
	if !r.v42 {
		r.uint()
	} // size hint
	for range a.VertexCount {
		n := r.count()
		a.Vertices = append(a.Vertices, float64(n))
		for range n {
			a.Vertices = append(a.Vertices, float64(r.uint()), r.float(), r.float(), r.float())
		}
	}
}
