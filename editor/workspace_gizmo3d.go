package editor

import (
	"math"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

type viewport3DTool uint8

const (
	viewport3DMove viewport3DTool = iota
	viewport3DSelect
	viewport3DRotate
	viewport3DScale
)

func (tool viewport3DTool) label() string {
	return [...]string{"Move", "Select", "Rotate", "Scale"}[tool]
}

type viewport3DHandle uint8

const (
	handleNone viewport3DHandle = iota
	handleX
	handleY
	handleZ
	handleCenter
)

type viewport3DTarget struct {
	index     int
	parent    mgl32.Mat4
	transform project.ModTransform
}

func (a *ModuleEditor) viewport3DTargetAt(index int, element string) (viewport3DTarget, bool) {
	row, item := &a.viewport3D.rows[index], &a.Preview.Items[index]
	if !item.Visible || len(row.parts) == 0 {
		return viewport3DTarget{}, false
	}
	doc := a.previewDocument()
	mod := doc.Mods[item.Mod]
	t := viewport3DTarget{index: index, parent: mgl32.Ident4(), transform: mod.Compiled.Transform}
	if element != "" {
		for i, part := range mod.Compiled.Elements {
			if part.ID != element {
				continue
			}
			t.transform, t.parent = part.Transform, item.Content
			if part.Parent >= 0 {
				t.parent = t.parent.Mul4(row.parts[part.Parent+1].matrix)
			}
			return t, row.parts[i+1].visible
		}
		return t, false
	}
	if a.Local == "" {
		compiled := doc.Scene().Compiled
		t.transform = compiled.Instances[index].Placement
		t.parent = previewTransformMatrix(compiled.Transform, project.CoordinateSpaceWorld)
		if ancestor := compiled.Instances[index].PlacementParent; ancestor >= 0 {
			t.parent = a.Preview.Items[ancestor].Placement
		}
	}
	return t, true
}

func (a *ModuleEditor) viewport3DTarget() (viewport3DTarget, bool) {
	if a.Selected != "" && a.selectedResource == "" && a.selectedSlot == "" && !a.slotCreating {
		for i := range a.viewport3D.rows {
			if a.viewport3D.rows[i].id == a.Selected || a.Local != "" && a.Selected == a.editingModule.ID {
				return a.viewport3DTargetAt(i, a.selectedElement)
			}
		}
	}
	return viewport3DTarget{}, false
}

func (t *viewport3DTarget) pivot() mgl32.Vec3 {
	return t.parent.Mul4x1(mgl32.Vec3(t.transform.Position).Vec4(1)).Vec3()
}

// Use the same projected handles for drawing and picking. Rotation follows the
// authored Z-Y-X Euler order, scale follows the object's final local basis.
type viewport3DGizmo struct {
	center mgl32.Vec2
	axes   [3]mgl32.Vec2
	rings  [3][len(preview3DHelperCircle)]mgl32.Vec2
	tool   viewport3DTool
}

func (a *ModuleEditor) viewport3DGizmo(t viewport3DTarget, camera mgl32.Mat4) (viewport3DGizmo, bool) {
	v, bounds := &a.viewport3D, a.canvasBounds()
	g := viewport3DGizmo{tool: v.view.tool}
	if g.tool == viewport3DSelect || abs(t.parent.Det()) < 1e-8 {
		return g, false
	}
	if d := &a.canvasDrag; d.ID != "" && d.ThreeD && d.Index == t.index {
		t.transform = d.gizmo.current
	}
	projection := v.world.GetRef[scene.Projection](v.view.camera)
	clip := projection.Matrix(bounds.W, bounds.H).Mul4(camera.Inv())
	pivot := t.pivot()
	point, _, visible := preview3DProjectHelperLine(clip, bounds, [2]mgl32.Vec3{pivot, pivot})
	if !visible {
		return g, false
	}
	g.center = point.Vec2()
	basis := mgl32.Ident4()
	if g.tool == viewport3DScale {
		t.transform.Scale = [3]float32{1, 1, 1}
		basis = t.parent.Mul4(previewTransformMatrix(t.transform, project.CoordinateSpaceWorld))
	} else if g.tool == viewport3DRotate {
		basis = t.parent
	}
	size := clamp(min(bounds.W, bounds.H)*.17, 46, 94)
	right, up := camera.Col(0).Vec3(), camera.Col(1).Vec3()
	project := func(axis mgl32.Vec3) mgl32.Vec2 {
		return mgl32.Vec2{axis.Dot(right), -axis.Dot(up)}.Mul(size)
	}
	for i := 2; i >= 0; i-- {
		if g.tool != viewport3DRotate {
			g.axes[i] = project(basis.Col(i).Vec3().Normalize())
			continue
		}
		// A non-uniformly scaled parent can turn a circle into an ellipse.
		u, w := basis.Col((i+1)%3).Vec3(), basis.Col((i+2)%3).Vec3()
		scale := .84 / max(u.Len(), w.Len())
		x, y := project(u.Mul(scale)), project(w.Mul(scale))
		for k, p := range preview3DHelperCircle {
			g.rings[i][k] = g.center.Add(x.Mul(p.X())).Add(y.Mul(p.Y()))
		}
		if i == 2 {
			basis = basis.Mul4(mgl32.HomogRotate3DZ(t.transform.Rotation[i]))
		} else if i == 1 {
			basis = basis.Mul4(mgl32.HomogRotate3DY(t.transform.Rotation[i]))
		}
	}
	return g, true
}

func viewport3DLineDistanceSquared(p, start, end mgl32.Vec2) (float32, float32) {
	delta := end.Sub(start)
	t := float32(0)
	if length := delta.LenSqr(); length > 1e-6 {
		t = clamp(p.Sub(start).Dot(delta)/length, 0, 1)
	}
	return p.Sub(start.Add(delta.Mul(t))).LenSqr(), t
}

func (g *viewport3DGizmo) hit(p mgl32.Vec2) viewport3DHandle {
	if g.tool != viewport3DRotate && p.Sub(g.center).LenSqr() <= 81 {
		return handleCenter
	}
	best, handle := float32(49), handleNone
	for i, axis := range g.axes {
		if g.tool == viewport3DRotate {
			ring := &g.rings[i]
			for k, start := range ring {
				if d, _ := viewport3DLineDistanceSquared(p, start, ring[(k+1)%len(ring)]); d < best {
					best, handle = d, handleX+viewport3DHandle(i)
				}
			}
		} else if axis.LenSqr() > 16*16 {
			if d, _ := viewport3DLineDistanceSquared(p, g.center, g.center.Add(axis)); d < best {
				best, handle = d, handleX+viewport3DHandle(i)
			}
		}
	}
	return handle
}

func (g *viewport3DGizmo) draw(c *graphics.Canvas2D, active viewport3DHandle) {
	outline, highlight := rgba(17, 20, 25, 196), rgba(255, 212, 81, 255)
	for i, color := range [...]graphics.ColorRGBA{rgba(255, 91, 92, 255), rgba(103, 219, 117, 255), rgba(84, 158, 255, 255)} {
		width := float32(2.5)
		if active == handleX+viewport3DHandle(i) {
			color, width = highlight, 3.5
		}
		if g.tool == viewport3DRotate {
			ring := &g.rings[i]
			for k, start := range ring {
				drawPreview3DScreenLine(c, start, ring[(k+1)%len(ring)], width, color)
			}
			continue
		}
		axis := g.axes[i]
		if axis.LenSqr() <= 16*16 {
			continue
		}
		tip := g.center.Add(axis)
		drawPreview3DScreenLine(c, g.center, tip, width+2, outline)
		drawPreview3DScreenLine(c, g.center, tip, width, color)
		if g.tool == viewport3DScale {
			drawPreview3DOrientationShape(c, rect{X: tip.X() - 5, Y: tip.Y() - 5, W: 10, H: 10}, 2, color, outline, 1)
		} else {
			back := axis.Mul(-1 / axis.Len())
			side := mgl32.Vec2{-back.Y(), back.X()}
			for j := float32(1); j <= 12; j += 1.5 {
				head := tip.Add(back.Mul(j))
				drawPreview3DScreenLine(c, head.Sub(side.Mul(j*.4)), head.Add(side.Mul(j*.4)), 2, color)
			}
		}
	}
	if g.tool != viewport3DRotate {
		fill := editorTheme.text
		if active == handleCenter {
			fill = highlight
		}
		radius := float32(6)
		if g.tool == viewport3DScale {
			radius = 2
		}
		drawPreview3DOrientationShape(c, rect{X: g.center.X() - 6, Y: g.center.Y() - 6, W: 12, H: 12}, radius, fill, outline, 1.5)
	}
}

// Recover angular motion from the projected ring. Edge-on rings use a linear
// drag along the visible diameter instead of inverting a singular projection.
func (g *viewport3DGizmo) rotationDrag(axis int) (mgl32.Vec2, mgl32.Vec2) {
	ring := &g.rings[axis]
	x, y := ring[0].Sub(g.center), ring[len(ring)/4].Sub(g.center)
	det := x.X()*y.Y() - x.Y()*y.X()
	if abs(det) < .1*max(x.LenSqr(), y.LenSqr()) {
		if y.LenSqr() > x.LenSqr() {
			x = y
		}
		return x.Mul(1 / max(1, x.LenSqr())), mgl32.Vec2{}
	}
	return mgl32.Vec2{y.Y(), -y.X()}.Mul(1 / det), mgl32.Vec2{-x.Y(), x.X()}.Mul(1 / det)
}

func viewport3DAngle(p, x, y mgl32.Vec2) float32 {
	return float32(math.Atan2(float64(p.Dot(y)), float64(p.Dot(x))))
}
