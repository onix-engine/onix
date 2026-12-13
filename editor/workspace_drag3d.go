package editor

import (
	"math"

	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

type viewport3DTransformDrag struct {
	parent, inverse, delta mgl32.Mat4
	current                project.ModTransform
	center, x, y           mgl32.Vec2
	angle, lastAngle       float32
	tool                   viewport3DTool
	handle                 viewport3DHandle
}

func (a *ModuleEditor) beginViewport3DDrag(id, element string, x, y float32) {
	for index, item := range a.Preview.Items {
		if item.ID == id || a.Local != "" && a.editingModule.ID == id {
			if t, ok := a.viewport3DTargetAt(index, element); ok {
				a.startViewport3DDrag(t, id, element, x, y, &viewport3DGizmo{}, handleNone)
			}
			return
		}
	}
}

func (a *ModuleEditor) startViewport3DDrag(t viewport3DTarget, id, element string, x, y float32, g *viewport3DGizmo, handle viewport3DHandle) {
	if abs(t.parent.Det()) < 1e-8 {
		return
	}
	item := &a.Preview.Items[t.index]
	for parent := item.Parent; parent >= 0; parent = a.Preview.Items[parent].Parent {
		a.expandModule(workspaceModuleKey{Scene: a.Document.Active, ID: a.Preview.Items[parent].ID})
	}
	drag := workspacePlacementDrag{
		ID: id, Element: element, Mod: item.Mod, Index: t.index, End: t.index + 1, StartX: x, StartY: y,
		ThreeD: true, Definition: a.Local != "" || element != "", Version: a.canvasDrag.Version + 1,
		Transform: t.transform, Position: t.transform.Position, PlanePoint: t.pivot(), Inverse3D: t.parent.Inv(),
	}
	d := &drag.gizmo
	d.current, d.parent, d.tool, d.handle = t.transform, t.parent, g.tool, handle
	d.delta = mgl32.Ident4()
	if g.tool == viewport3DMove {
		camera := a.viewport3DCamera()
		drag.PlaneNormal = camera.Col(2).Vec3()
		if handle >= handleX && handle <= handleZ {
			// The plane contains the constrained axis and faces the camera.
			drag.PlaneNormal[handle-handleX] = 0
		}
		point, ok := a.viewport3DDragPoint(&drag, x, y)
		if !ok {
			return
		}
		drag.StartWorld = point
	} else {
		// Remove scale from the frame so even flat meshes have a valid inverse.
		frame := t.transform
		frame.Scale = [3]float32{1, 1, 1}
		d.inverse = t.parent.Mul4(previewTransformMatrix(frame, project.CoordinateSpaceWorld)).Inv()
		d.center = g.center
		if g.tool == viewport3DRotate {
			d.x, d.y = g.rotationDrag(int(handle - handleX))
			d.lastAngle = viewport3DAngle(mgl32.Vec2{x, y}.Sub(g.center), d.x, d.y)
		} else if handle == handleCenter {
			d.x = mgl32.Vec2{.008, -.008}
		} else {
			axis := g.axes[handle-handleX]
			d.x = axis.Mul(1 / axis.LenSqr())
		}
	}
	for drag.End < len(a.Preview.Items) && a.Preview.Items[drag.End].Parent >= int32(t.index) {
		drag.End++
	}
	a.canvasDrag = drag
	a.changedCanvas()
}

func (a *ModuleEditor) viewport3DDragPoint(drag *workspacePlacementDrag, x, y float32) (mgl32.Vec3, bool) {
	v, bounds := &a.viewport3D, a.canvasBounds()
	projection, _ := v.world.Get[scene.Projection](v.view.camera)
	camera := a.viewport3DCamera()
	ray, ok := preview3DScreenRay(bounds, x, y, projection, camera)
	if !ok {
		return mgl32.Vec3{}, false
	}
	denominator := ray.direction.Dot(drag.PlaneNormal)
	if abs(denominator) < 1e-6 {
		return mgl32.Vec3{}, false
	}
	distance := drag.PlanePoint.Sub(ray.origin).Dot(drag.PlaneNormal) / denominator
	return ray.origin.Add(ray.direction.Mul(distance)), distance >= 0
}

func snap3D(value, step float32) float32 {
	return float32(math.Round(float64(value/step))) * step
}

func (a *ModuleEditor) moveViewport3DDrag(drag *workspacePlacementDrag, pointer input.Pointer) {
	point, ok := a.viewport3DDragPoint(drag, pointer.X, pointer.Y)
	if !ok {
		return
	}
	d := &drag.gizmo
	worldDelta := point.Sub(drag.StartWorld)
	constrained := d.handle >= handleX && d.handle <= handleZ
	if constrained {
		axis := d.handle - handleX
		offset := worldDelta[axis]
		if a.settings.SnapToGrid {
			offset = snap3D(drag.PlanePoint[axis]+offset, a.viewport3DSnapStep()) - drag.PlanePoint[axis]
		}
		worldDelta = mgl32.Vec3{}
		worldDelta[axis] = offset
	}
	delta := drag.Inverse3D.Mul4x1(worldDelta.Vec4(0)).Vec3()
	if a.settings.SnapToGrid && !constrained {
		step := a.viewport3DSnapStep()
		for axis := range delta {
			delta[axis] = snap3D(drag.Position[axis]+delta[axis], step) - drag.Position[axis]
		}
		worldDelta = d.parent.Mul4x1(delta.Vec4(0)).Vec3()
	}
	d.current.Position = mgl32.Vec3(drag.Position).Add(delta)
	drag.WorldDelta, drag.Delta, drag.DeltaZ = worldDelta, [2]float32{delta[0], delta[1]}, delta[2]
	d.delta = mgl32.Translate3D(worldDelta[0], worldDelta[1], worldDelta[2])
}

func (d *viewport3DTransformDrag) transform(original project.ModTransform, pointer, offset mgl32.Vec2, snap bool) {
	axis := int(d.handle - handleX)
	frame := original
	frame.Scale = [3]float32{1, 1, 1}
	if d.tool == viewport3DRotate {
		if d.y == (mgl32.Vec2{}) {
			d.angle = offset.Dot(d.x)
		} else if p := pointer.Sub(d.center); p.LenSqr() > 4 {
			angle := viewport3DAngle(p, d.x, d.y)
			d.angle += float32(math.Remainder(float64(angle-d.lastAngle), 2*math.Pi))
			d.lastAngle = angle
		}
		rotation := d.angle
		if snap {
			rotation = snap3D(rotation, math.Pi/12)
		}
		d.current.Rotation[axis] = original.Rotation[axis] + rotation
		frame.Rotation = d.current.Rotation
	} else {
		factor := 1 + offset.Dot(d.x)
		if snap {
			factor = snap3D(factor, .1)
		}
		for i := range frame.Scale {
			if d.handle == handleCenter || i == axis {
				frame.Scale[i] = max(.01, factor)
				d.current.Scale[i] = original.Scale[i] * frame.Scale[i]
			}
		}
	}
	d.delta = d.parent.Mul4(previewTransformMatrix(frame, project.CoordinateSpaceWorld)).Mul4(d.inverse)
	if d.current == original {
		d.delta = mgl32.Ident4()
	}
}

func (a *ModuleEditor) updateViewport3DDrag(pointer input.Pointer) {
	drag := &a.canvasDrag
	if pointer.Down || pointer.Released {
		p := mgl32.Vec2{pointer.X, pointer.Y}
		offset := p.Sub(mgl32.Vec2{drag.StartX, drag.StartY})
		drag.Moved = drag.Moved || offset.LenSqr() > 16
		if drag.Moved {
			previous := drag.gizmo.current
			if drag.gizmo.tool == viewport3DMove {
				a.moveViewport3DDrag(drag, pointer)
			} else {
				drag.gizmo.transform(drag.Transform, p, offset, a.settings.SnapToGrid)
			}
			if previous != drag.gizmo.current {
				drag.Version++
				a.changedCanvas()
			}
		}
	}
	if pointer.Released {
		a.finishPlacementDrag()
	}
}
