package editor

import (
	"math"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene/render3d"
)

func (v *workspaceViewport3D) measurePart(part *workspace3DPart) {
	mesh := v.world.GetRef[render3d.Mesh](part.entity)
	if mesh == nil || mesh.Mesh == nil {
		return
	}
	part.low, part.high = mgl32.Vec3{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}, mgl32.Vec3{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	for _, vertex := range mesh.Mesh.Vertices {
		for axis, value := range vertex.Position {
			part.low[axis], part.high[axis] = min(part.low[axis], value), max(part.high[axis], value)
		}
	}
}

func (part *workspace3DPart) corners(model mgl32.Mat4) [8]mgl32.Vec3 {
	var corners [8]mgl32.Vec3
	for i := range corners {
		point := part.low
		for axis := range point {
			if i&(1<<axis) != 0 {
				point[axis] = part.high[axis]
			}
		}
		corners[i] = model.Mul4x1(point.Vec4(1)).Vec3()
	}
	return corners
}

func (g *preview3DHelperGeometry) selectionBox(part *workspace3DPart, model mgl32.Mat4) {
	g.count = 0
	corners := part.corners(model)
	for i := range corners {
		for axis := range 3 {
			if i&(1<<axis) != 0 {
				g.line(corners[i^(1<<axis)], corners[i])
			}
		}
	}
}

func (a *ModuleEditor) setViewport3DTool(tool viewport3DTool) {
	v := &a.viewport3D.view
	v.tool, v.settingsOpen = tool, false
	a.changedCanvas()
}

func (a *ModuleEditor) hoverViewport3DHandle(handle viewport3DHandle) {
	v := &a.viewport3D.view
	if handle != v.hoverHandle {
		v.hoverHandle = handle
		a.changedCanvas()
	}
}

func (a *ModuleEditor) handleViewport3DGizmo(x, y float32, pressed bool) bool {
	handle := handleNone
	if t, ok := a.viewport3DTarget(); ok {
		if g, visible := a.viewport3DGizmo(t, a.viewport3DCamera()); visible {
			handle = g.hit(mgl32.Vec2{x, y})
			if pressed && handle != handleNone {
				a.startViewport3DDrag(t, a.Selected, a.selectedElement, x, y, &g, handle)
			}
		}
	}
	a.hoverViewport3DHandle(handle)
	return handle != handleNone
}

func (a *ModuleEditor) drawViewport3DGizmo(c *graphics.Canvas2D, camera mgl32.Mat4) {
	if t, ok := a.viewport3DTarget(); ok {
		if g, visible := a.viewport3DGizmo(t, camera); visible {
			handle := a.viewport3D.view.hoverHandle
			if a.canvasDrag.ID != "" {
				handle = a.canvasDrag.gizmo.handle
			}
			g.draw(c, handle)
		}
	}
}

func (a *ModuleEditor) pressViewport3D(x, y float32) {
	if a.Document == nil || a.viewport3D.world == nil || a.hasDrafts() || a.modalVisible() || a.workspaceMenuOpen() {
		return
	}
	id, element := a.pickViewport3DTarget(x, y)
	if id != "" {
		a.beginCanvasDrag(id, element, x, y)
	} else {
		a.selectInstance("")
	}
}
