package rigby2d

import (
	"fmt"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

// Vertex is in Onix local space, with Y pointing down.
type Vertex struct{ X, Y, U, V float64 }

// Geometry is a read-only view, valid for the duration of the visit.
type Geometry struct {
	Texture                 *graphics.Texture
	Page                    *Page
	Slot, Attachment, Image string
	Vertices                []Vertex
	Indices                 []uint32
	Light                   [4]float32
	Dark                    [3]float32
	Blend                   render.MeshBlendMode
}

type workspace struct {
	batch    *render.MeshBatch3D
	points   []point
	vertices []Vertex
	clip     clipper
}

func (p *Player) attachment(slot int) *attachment {
	return p.resource.lookup(p.skin, slot, p.slots[slot].name)
}

func (p *Player) vertices(slot int, a *attachment) []point {
	m := a.mesh
	out := p.geometry.points[:0]
	var delta []float64
	if a.deform >= 0 && p.deformed[a.deform] {
		delta = p.deform[a.deform:]
	}
	if len(m.weights) > 0 {
		i := 0
		for _, count := range m.counts {
			var v point
			for range count {
				w := m.weights[i]
				pos := w.p
				if delta != nil {
					pos = pos.add(point{delta[2*i], delta[2*i+1]})
				}
				v = v.add(p.world[w.bone].apply(pos).mul(w.factor))
				i++
			}
			out = append(out, v)
		}
	} else {
		w := p.world[p.resource.slotData[slot].bone]
		for i, pos := range m.vertices {
			if delta != nil {
				pos = pos.add(point{delta[2*i], delta[2*i+1]})
			}
			out = append(out, w.apply(pos))
		}
	}
	p.geometry.points = out
	return out
}

var quadIndices = [...]uint32{0, 1, 2, 0, 2, 3}

// VisitGeometry emits visible attachments in draw order, with clipping, UVs
// and tint applied. Copy any slices that must outlive the callback.
func (p *Player) VisitGeometry(visit func(Geometry)) {
	if p.Alpha <= 0 {
		return
	}
	clip := &p.geometry.clip
	active, end := false, -1
	for j := range p.slots {
		i := j
		if p.order != nil {
			i = p.order[j]
		}
		a := p.attachment(i)
		if a != nil {
			switch {
			case a.kind == "clipping":
				clip.begin(p.vertices(i, a), a.inverse)
				active, end = true, a.end
			case len(a.frames) > 0:
				g := p.drawable(i, a)
				if active {
					g.Vertices, g.Indices = clip.apply(g.Vertices, g.Indices)
				}
				if len(g.Indices) > 0 {
					visit(g)
				}
			}
		}
		if i == end {
			active = false
		}
	}
}

func (p *Player) drawable(i int, a *attachment) Geometry {
	s := &p.slots[i]
	slot := &p.resource.slotData[i]
	idx := s.frame
	if idx < 0 {
		idx = a.setup
	}
	frame := &a.frames[min(idx, len(a.frames)-1)]
	g := Geometry{Texture: frame.texture, Page: frame.page, Image: frame.name, Slot: slot.name, Attachment: a.name, Blend: slot.blend}
	for k := range g.Light {
		g.Light[k] = float32(s.color[k] * a.color[k])
	}
	g.Light[3] *= p.Alpha
	for k := range g.Dark {
		g.Dark[k] = float32(s.color[4+k])
	}
	v := p.geometry.vertices[:0]
	if a.kind == "region" {
		m := p.world[slot.bone]
		for j, q := range frame.quad {
			pos, uv := m.apply(q), frame.uv[j]
			v = append(v, Vertex{pos.x, -pos.y, uv.x, uv.y})
		}
		g.Indices = quadIndices[:]
	} else {
		for j, pos := range p.vertices(i, a) {
			uv := frame.uv[j]
			v = append(v, Vertex{pos.x, -pos.y, uv.x, uv.y})
		}
		g.Indices = a.mesh.indices
	}
	p.geometry.vertices = v
	g.Vertices = v
	return g
}

type bounds struct {
	x0, y0, x1, y1 float32
	valid          bool
}

func (b *bounds) include(x, y float32) {
	if !b.valid {
		*b = bounds{x, y, x, y, true}
		return
	}
	b.x0, b.y0 = min(b.x0, x), min(b.y0, y)
	b.x1, b.y1 = max(b.x1, x), max(b.y1, y)
}
func (p *Player) Bounds() (minX, minY, maxX, maxY float32, valid bool) {
	var b bounds
	p.VisitGeometry(func(g Geometry) {
		for _, v := range g.Vertices {
			b.include(float32(v.X), float32(v.Y))
		}
	})
	return b.x0, b.y0, b.x1, b.y1, b.valid
}

func packRGB(r, g, b float32) float32 {
	pack := func(v float32) uint32 { return uint32(max(0, min(1, v))*255 + .5) }
	return float32(pack(r) | pack(g)<<8 | pack(b)<<16)
}

// Draw submits the current pose to canvas using its projection and view.
// The player retains batch storage for subsequent frames.
func (p *Player) Draw(canvas *graphics.Canvas2D, model mgl32.Mat4) error {
	if canvas == nil {
		return fmt.Errorf("rigby2d: nil canvas")
	}
	if p.geometry.batch == nil {
		p.geometry.batch = new(render.MeshBatch3D)
	}
	batch := p.geometry.batch
	if _, _, _, _, _, err := p.MeshBatchInto(canvas.Device(), batch, canvas.ProjectionMatrix(), canvas.ViewMatrix().Mul4(model)); err != nil {
		return err
	}
	return canvas.DrawMeshes(*batch)
}

func (p *Player) MeshBatch(device *render.Device, projection, model mgl32.Mat4) (render.MeshBatch3D, error) {
	var batch render.MeshBatch3D
	_, _, _, _, _, err := p.MeshBatchInto(device, &batch, projection, model)
	return batch, err
}

// MeshBatchInto reuses batch storage and computes local bounds in the same pass.
func (p *Player) MeshBatchInto(device *render.Device, batch *render.MeshBatch3D, projection, model mgl32.Mat4) (minX, minY, maxX, maxY float32, valid bool, err error) {
	if batch == nil {
		return 0, 0, 0, 0, false, fmt.Errorf("rigby2d: nil mesh batch")
	}
	*batch = render.MeshBatch3D{Vertices: batch.Vertices[:0], Indices: batch.Indices[:0], Instances: batch.Instances[:0], Draws: batch.Draws[:0]}
	return p.appendMesh(device, batch, projection, model, false)
}

// AppendMeshBatchInto bakes model into positions so consecutive players with
// the same projection, texture and blend mode can share a draw.
func (p *Player) AppendMeshBatchInto(device *render.Device, batch *render.MeshBatch3D, projection, model mgl32.Mat4) (minX, minY, maxX, maxY float32, valid bool, err error) {
	if batch == nil {
		return 0, 0, 0, 0, false, fmt.Errorf("rigby2d: nil mesh batch")
	}
	return p.appendMesh(device, batch, projection, model, true)
}

func (p *Player) appendMesh(device *render.Device, b *render.MeshBatch3D, projection, model mgl32.Mat4, bake bool) (minX, minY, maxX, maxY float32, valid bool, err error) {
	var box bounds
	var last *graphics.Texture
	var handle render.TextureHandle
	var instance uint32
	before := *b
	var lastCount uint32
	if n := len(b.Draws); n > 0 {
		lastCount = b.Draws[n-1].IndexCount
	}
	if len(b.Instances) == 0 {
		b.ViewProjection = projection
		b.CameraPosition = [4]float32{0, 0, 1, 1}
		b.AmbientLight = [4]float32{1, 1, 1, 1}
	} else if b.ViewProjection != projection {
		return 0, 0, 0, 0, false, fmt.Errorf("rigby2d: batch projection mismatch")
	}
	inst := render.Instance3D{Model: model, BaseColor: [4]float32{1, 1, 1, 1}, Material: [4]float32{-2, 0, 0, 2}, UVTransform: [4]float32{1, 1}}
	if bake {
		inst.Model = mgl32.Ident4()
	}
	p.VisitGeometry(func(g Geometry) {
		if err != nil {
			return
		}
		if g.Texture == nil {
			err = fmt.Errorf("rigby2d: no texture for page %q", g.Page.Name)
			return
		}
		if g.Texture != last {
			handle, err = g.Texture.RenderHandleFor(device)
			if err != nil {
				return
			}
			last = g.Texture
			inst.Custom[0][3] = 0
			if last.PremultipliedAlpha() {
				inst.Custom[0][3] = 1
			}
			n := len(b.Instances)
			if n == 0 || b.Instances[n-1] != inst {
				b.Instances = append(b.Instances, inst)
			}
			instance = uint32(len(b.Instances) - 1)
		}
		light := packRGB(g.Light[0], g.Light[1], g.Light[2])
		dark := packRGB(g.Dark[0], g.Dark[1], g.Dark[2])
		base := uint32(len(b.Vertices))
		for _, v := range g.Vertices {
			pos := mgl32.Vec4{float32(v.X), float32(v.Y), -1, 1}
			box.include(pos[0], pos[1])
			if bake {
				pos = model.Mul4x1(pos)
			}
			b.Vertices = append(b.Vertices, render.Vertex3D{Position: [3]float32{pos[0], pos[1], pos[2]}, Normal: [3]float32{light, g.Light[3], dark}, UV: [2]float32{float32(v.U), float32(v.V)}})
		}
		first := uint32(len(b.Indices))
		for _, idx := range g.Indices {
			b.Indices = append(b.Indices, base+idx)
		}
		count := uint32(len(g.Indices))
		if n := len(b.Draws); n != 0 {
			d := &b.Draws[n-1]
			if d.Texture == handle && d.BlendMode == g.Blend && d.FirstInstance == instance && d.FirstIndex+d.IndexCount == first {
				d.IndexCount += count
				return
			}
		}
		b.Draws = append(b.Draws, render.MeshDraw3D{Texture: handle, BlendMode: g.Blend, FirstInstance: instance, InstanceCount: 1, AlphaMode: 2, FirstIndex: first, IndexCount: count})
	})
	if err != nil {
		*b = before
		if n := len(b.Draws); n > 0 {
			b.Draws[n-1].IndexCount = lastCount
		}
		return 0, 0, 0, 0, false, err
	}
	return box.x0, box.y0, box.x1, box.y1, box.valid, nil
}
