package rigby2d

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/render"
)

// Resource is shared by all players of an export. Textures remain caller-owned.
type Resource struct {
	bones, slots  map[string]int
	skins         map[string]*skin
	animations    map[string]*animation
	textures      []*graphics.Texture
	boneNames     []string
	parents       []int
	children      [][]int
	lengths       []float64
	setup         []transform
	slotData      []slot
	constraints   []constraint
	deformSize    int
	Width, Height float32
}

type slot struct {
	name, attachment string
	color            values
	bone             int
	blend            render.MeshBlendMode
}

type skin struct {
	constraints map[string]bool
	slots       []map[string]*attachment
}

type attachment struct {
	mesh               *mesh
	kind, name         string
	frames             []imageFrame
	color              values
	setup, end, deform int
	inverse            bool
}

type mesh struct {
	uv, lengths      []float64
	indices          []uint32
	vertices         []point
	counts           []int
	weights          []weight
	closed, constant bool
}

type weight struct {
	p      point
	factor float64
	bone   int
}

var blends = [...]string{"normal", "additive", "multiply", "screen"}

// Load accepts a Rigby2D .skel or skeleton JSON and its optional .atlas.
// Textures are keyed by atlas page filename, or by image path for loose images.
// Pass nil textures for CPU-only evaluation and geometry inspection.
func Load(skeleton, atlasData []byte, textures map[string]*graphics.Texture) (*Resource, error) {
	if textures == nil {
		return LoadWithTextures(skeleton, atlasData, nil)
	}
	return LoadWithTextures(skeleton, atlasData, func(page Page) (*graphics.Texture, error) {
		return textures[page.Name], nil
	})
}

// LoadWithTextures resolves each page or loose image once. The caller owns
// every returned texture, including when a later part of the load fails.
func LoadWithTextures(skeleton, atlasData []byte, load func(Page) (*graphics.Texture, error)) (*Resource, error) {
	f, a, err := decodeExport(skeleton, atlasData, load)
	if err != nil {
		return nil, err
	}
	return compileResource(f, a)
}

func compileResource(f *skeletonFile, a atlas) (*Resource, error) {
	r := &Resource{
		Width: float32(f.Skeleton.Width), Height: float32(f.Skeleton.Height),
		bones: make(map[string]int, len(f.Bones)), slots: make(map[string]int, len(f.Slots)),
		skins: make(map[string]*skin), animations: make(map[string]*animation, len(f.Animations)),
		children: make([][]int, len(f.Bones)),
	}
	for i, b := range f.Bones {
		if _, exists := r.bones[b.Name]; b.Name == "" || exists {
			return nil, fmt.Errorf("rigby2d: empty or duplicate bone %q", b.Name)
		}
		parent := -1
		if b.Parent != "" {
			var ok bool
			parent, ok = r.bones[b.Parent]
			if !ok {
				return nil, fmt.Errorf("rigby2d: bone %q has unknown parent %q", b.Name, b.Parent)
			}
			r.children[parent] = append(r.children[parent], i)
		}
		t := makeTransform(b.X, b.Y, b.Rotation, fallback(b.ScaleX, 1), fallback(b.ScaleY, 1), b.ShearX, b.ShearY)
		t.mode = inheritance(cmp.Or(b.Inherit, b.Transform))
		r.bones[b.Name] = i
		r.boneNames = append(r.boneNames, b.Name)
		r.parents = append(r.parents, parent)
		r.lengths = append(r.lengths, b.Length)
		r.setup = append(r.setup, t)
	}
	for i, s := range f.Slots {
		if _, exists := r.slots[s.Name]; s.Name == "" || exists {
			return nil, fmt.Errorf("rigby2d: empty or duplicate slot %q", s.Name)
		}
		bone, ok := r.bones[s.Bone]
		if !ok {
			return nil, fmt.Errorf("rigby2d: slot %q has unknown bone %q", s.Name, s.Bone)
		}
		blend := slices.Index(blends[:], cmp.Or(s.Blend, "normal"))
		if blend < 0 {
			return nil, fmt.Errorf("rigby2d: invalid blend %q", s.Blend)
		}
		r.slots[s.Name] = i
		r.slotData = append(r.slotData, slot{s.Name, s.Attachment, color(s.Color, s.Dark), bone, render.MeshBlendMode(blend)})
	}
	if err := r.compileSkins(f, a); err != nil {
		return nil, err
	}
	if len(a.textures) > 0 {
		r.textures = make([]*graphics.Texture, 0, len(a.textures))
		if len(a.Pages) > 0 {
			for _, page := range a.Pages {
				if tex := a.textures[page.Name]; tex != nil {
					r.textures = append(r.textures, tex)
				}
			}
		} else {
			for _, tex := range a.textures {
				r.textures = append(r.textures, tex)
			}
		}
	}
	for name, src := range f.Animations {
		if src == nil || name == "" {
			return nil, fmt.Errorf("rigby2d: invalid animation %q", name)
		}
		r.animations[name] = &animation{}
	}
	if err := r.compileConstraints(f); err != nil {
		return nil, err
	}
	for name, anim := range r.animations {
		if err := anim.compile(r, f.Animations[name], f.Events, strings.HasPrefix(f.Skeleton.Version, "4.")); err != nil {
			return nil, fmt.Errorf("rigby2d: animation %q: %w", name, err)
		}
	}
	return r, nil
}

func color(light, dark string) values {
	c := values{1, 1, 1, 1}
	if len(light) == 6 {
		light += "ff"
	}
	if v, err := strconv.ParseUint(light, 16, 32); err == nil && len(light) == 8 {
		for i := range 4 {
			c[i] = float64(byte(v>>(24-i*8))) / 255
		}
	}
	if v, err := strconv.ParseUint(dark, 16, 24); err == nil && len(dark) == 6 {
		for i := range 3 {
			c[4+i] = float64(byte(v>>(16-i*8))) / 255
		}
	}
	return c
}

func (r *Resource) compileSkins(f *skeletonFile, a atlas) error {
	type link struct {
		att  *attachment
		src  *attachmentFile
		slot int
	}
	var links []link
	for _, s := range f.Skins {
		if s.Name == "" || r.skins[s.Name] != nil {
			return fmt.Errorf("rigby2d: invalid skin %q", s.Name)
		}
		skin := &skin{slots: make([]map[string]*attachment, len(r.slots)), constraints: make(map[string]bool)}
		r.skins[s.Name] = skin
		for _, list := range [][]string{s.Constraints, s.IK, s.Transform, s.Path, s.Physics, s.Slider} {
			for _, name := range list {
				skin.constraints[name] = true
			}
		}
		for name, atts := range s.Attachments {
			i, ok := r.slots[name]
			if !ok {
				return fmt.Errorf("rigby2d: unknown slot %q in skin %q", name, s.Name)
			}
			skin.slots[i] = make(map[string]*attachment, len(atts))
			for key, src := range atts {
				if src == nil || key == "" {
					return fmt.Errorf("rigby2d: invalid attachment %q in %q", key, name)
				}
				att := &attachment{name: key, kind: cmp.Or(src.Type, "region"), color: color(src.Color, ""), end: -1, deform: -1, inverse: src.Inverse}
				skin.slots[i][key] = att
				switch att.kind {
				case "linkedmesh":
					links = append(links, link{att, src, i})
					continue
				case "clipping", "path", "boundingbox", "mesh":
					m, err := compileMesh(src, len(r.bones))
					if err != nil {
						return fmt.Errorf("rigby2d: attachment %q: %w", key, err)
					}
					att.mesh = m
					if src.End != "" {
						end, found := r.slots[src.End]
						if !found {
							return fmt.Errorf("rigby2d: unknown end slot %q", src.End)
						}
						if end != i {
							att.end = end
						}
					}
					if att.kind != "mesh" {
						continue
					}
				case "region":
				case "point":
					continue
				default:
					return fmt.Errorf("rigby2d: unsupported attachment type %q", att.kind)
				}
				if err := att.compileFrames(a, src); err != nil {
					return err
				}
			}
		}
	}
	if r.skins["default"] == nil {
		r.skins["default"] = &skin{slots: make([]map[string]*attachment, len(r.slots))}
	}
	for _, l := range links {
		src := l.src
		parent := r.lookup(cmp.Or(src.Skin, "default"), l.slot, cmp.Or(src.Parent, src.Source))
		if parent == nil || parent.kind != "mesh" {
			return fmt.Errorf("rigby2d: missing parent mesh for %q", l.att.name)
		}
		l.att.mesh = parent.mesh
		if fallback(src.Deform, fallback(src.Timelines, true)) {
			l.att.deform = r.deformIndex(parent)
		}
		if err := l.att.compileFrames(a, src); err != nil {
			return err
		}
	}
	return nil
}

func (r *Resource) lookup(skin string, slot int, name string) *attachment {
	if s := r.skins[skin]; s != nil {
		if att := s.slots[slot][name]; att != nil {
			return att
		}
	}
	return r.skins["default"].slots[slot][name]
}

func (r *Resource) deformIndex(att *attachment) int {
	if att.deform < 0 {
		att.deform = r.deformSize
		r.deformSize += att.mesh.deformLength()
	}
	return att.deform
}

func (a *attachment) compileFrames(at atlas, src *attachmentFile) error {
	base := cmp.Or(src.Path, src.Name, a.name)
	count := 1
	var names strings.Builder
	if s := src.Sequence; s != nil {
		if s.Count < 1 || s.Count > 65536 || s.Digits < 0 || s.Digits > 32 {
			return fmt.Errorf("rigby2d: invalid sequence %q", base)
		}
		count = s.Count
		a.setup = min(count-1, max(0, s.Setup))
		names.Grow(count * (min(len(base), 128) + max(s.Digits, 5)))
	}
	a.frames = make([]imageFrame, count)
	var regions []point
	if a.kind == "region" {
		regions = make([]point, count*4)
	}
	for i := range count {
		name := base
		if s := src.Sequence; s != nil {
			start := names.Len()
			names.WriteString(base)
			var buf [20]byte
			number := strconv.AppendInt(buf[:0], int64(fallback(s.Start, 1)+i), 10)
			if padding := s.Digits - len(number); padding > 0 {
				if number[0] == '-' {
					names.WriteByte('-')
					number = number[1:]
				}
				names.WriteString("00000000000000000000000000000000"[:padding])
			}
			names.Write(number)
			name = names.String()[start:]
		}
		frame := &a.frames[i]
		if regions != nil {
			frame.uv, regions = regions[:4:4], regions[4:]
		}
		if err := at.frame(frame, name, a, src); err != nil {
			return err
		}
	}
	return nil
}

func (m *mesh) deformLength() int { return 2 * max(len(m.vertices), len(m.weights)) }

func compileMesh(s *attachmentFile, bones int) (*mesh, error) {
	n := s.VertexCount
	if s.Type == "mesh" {
		n = len(s.UVs) / 2
		if len(s.UVs)%2 != 0 || len(s.Triangles)%3 != 0 || len(s.Triangles) == 0 {
			return nil, fmt.Errorf("invalid UVs or triangles")
		}
		for _, v := range s.Triangles {
			if uint64(v) >= uint64(n) {
				return nil, fmt.Errorf("vertex index %d out of range", v)
			}
		}
	}
	v := s.Vertices
	if n < 1 || n > len(v) {
		return nil, fmt.Errorf("invalid vertex count %d", n)
	}
	m := &mesh{uv: s.UVs, indices: s.Triangles, lengths: s.Lengths, closed: s.Closed, constant: fallback(s.ConstantSpeed, true)}
	if len(v) == 2*n {
		m.vertices = make([]point, n)
		for i := range n {
			m.vertices[i] = point{v[2*i], v[2*i+1]}
		}
		return m, nil
	}
	for range n {
		if len(v) == 0 || v[0] < 1 || v[0] > float64((len(v)-1)/4) || v[0] != float64(int(v[0])) {
			return nil, fmt.Errorf("invalid weight count")
		}
		count := int(v[0])
		v = v[1:]
		m.counts = append(m.counts, count)
		for range count {
			if v[0] < 0 || v[0] >= float64(bones) || float64(int(v[0])) != v[0] {
				return nil, fmt.Errorf("invalid weight bone %v", v[0])
			}
			m.weights = append(m.weights, weight{point{v[1], v[2]}, v[3], int(v[0])})
			v = v[4:]
		}
	}
	if len(v) != 0 {
		return nil, fmt.Errorf("extra vertex data")
	}
	return m, nil
}

func (r *Resource) Animations() []string { return slices.Sorted(maps.Keys(r.animations)) }
func (r *Resource) Skins() []string      { return slices.Sorted(maps.Keys(r.skins)) }
func (r *Resource) Bones() []string      { return slices.Clone(r.boneNames) }
func (r *Resource) Duration(name string) (float32, bool) {
	a := r.animations[name]
	if a == nil {
		return 0, false
	}
	return float32(a.duration), true
}

// Textures returns the read-only list of textures for upload and batching.
func (r *Resource) Textures() []*graphics.Texture { return r.textures }
