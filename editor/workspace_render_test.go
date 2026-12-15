package editor

import (
	"testing"

	"github.com/onix-engine/onix/render"
)

type viewport3DTestDriver struct {
	clears    []render.RenderTargetClear
	shapes    []render.ShapeInstance2D
	meshDraws int
	viewport  render.Rect
	nextID    uint32
}

func (*viewport3DTestDriver) RendererInfo() render.RendererInfo { return render.RendererInfo{} }
func (*viewport3DTestDriver) BeginFrame(render.Color) error     { return nil }
func (d *viewport3DTestDriver) SetViewport(r render.Rect)       { d.viewport = r }
func (d *viewport3DTestDriver) Viewport() render.Rect           { return d.viewport }
func (*viewport3DTestDriver) SetBlend(render.BlendState) error  { return nil }
func (*viewport3DTestDriver) SetScissor(*render.Rect)           {}
func (d *viewport3DTestDriver) CreateTexture(render.TextureDescriptor, []byte) (render.TextureHandle, error) {
	d.nextID++
	return render.NewHandle[render.TextureResource](d.nextID, 1), nil
}
func (*viewport3DTestDriver) UpdateTextures([]render.TextureUpdate) error { return nil }
func (*viewport3DTestDriver) DestroyTexture(render.TextureHandle) error   { return nil }
func (*viewport3DTestDriver) DrawSprites(render.SpriteBatch) error        { return nil }
func (d *viewport3DTestDriver) DrawShapes(batch render.ShapeBatch) error {
	d.shapes = append(d.shapes, batch.Instances...)
	return nil
}

// Recover the authored contour from the quad expanded for antialiasing.
func shapeContourModel(shape render.ShapeInstance2D) [6]float32 {
	m, l := shape.Model, shape.LocalModel
	det := l[0]*l[4] - l[1]*l[3]
	inv := [6]float32{l[4] / det, -l[1] / det, (l[1]*l[5] - l[4]*l[2]) / det,
		-l[3] / det, l[0] / det, (l[3]*l[2] - l[0]*l[5]) / det}
	return [6]float32{
		m[0]*inv[0] + m[1]*inv[3], m[0]*inv[1] + m[1]*inv[4], m[0]*inv[2] + m[1]*inv[5] + m[2],
		m[3]*inv[0] + m[4]*inv[3], m[3]*inv[1] + m[4]*inv[4], m[3]*inv[2] + m[4]*inv[5] + m[5],
	}
}
func (*viewport3DTestDriver) Present() error               { return nil }
func (*viewport3DTestDriver) ResizeSurface(int, int) error { return nil }
func (*viewport3DTestDriver) SetVSync(bool)                {}
func (*viewport3DTestDriver) Destroy()                     {}
func (d *viewport3DTestDriver) CreateMesh([]render.Vertex3D, []uint32) (render.MeshHandle, error) {
	d.nextID++
	return render.NewHandle[render.MeshResource](d.nextID, 1), nil
}
func (*viewport3DTestDriver) DestroyMesh(render.MeshHandle) error { return nil }
func (d *viewport3DTestDriver) DrawMeshes(batch render.MeshBatch3D) error {
	for _, draw := range batch.Draws {
		if draw.Mesh.Valid() {
			d.meshDraws++
		}
	}
	return nil
}
func (d *viewport3DTestDriver) CreateRenderTarget(render.RenderTargetDescriptor) (render.RenderTargetHandle, render.TextureHandle, error) {
	d.nextID += 2
	return render.NewHandle[render.RenderTargetResource](d.nextID-1, 1), render.NewHandle[render.TextureResource](d.nextID, 1), nil
}
func (d *viewport3DTestDriver) ResizeRenderTarget(render.RenderTargetHandle, render.RenderTargetDescriptor) (render.TextureHandle, error) {
	d.nextID++
	return render.NewHandle[render.TextureResource](d.nextID, 1), nil
}
func (*viewport3DTestDriver) DestroyRenderTarget(render.RenderTargetHandle) error { return nil }
func (d *viewport3DTestDriver) BeginRenderTarget(_ render.RenderTargetHandle, clear render.RenderTargetClear) error {
	d.clears = append(d.clears, clear)
	return nil
}
func (*viewport3DTestDriver) EndRenderTarget() error { return nil }

func TestViewportTargetUsesExplicitDevice(t *testing.T) {
	first, second := &viewport3DTestDriver{}, &viewport3DTestDriver{}
	device, _ := render.NewDevice(first)
	other, _ := render.NewDevice(second)
	defer device.Destroy()
	defer other.Destroy()
	other.Activate()
	var target editorRenderTarget
	defer target.disposeTarget()
	if ok, err := target.ensureTarget(device, 100, 80, 1); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if first.nextID != 0 || second.nextID != 0 {
		t.Fatal("CPU target construction invoked a render driver")
	}
	if gotHandle, uploadErr := target.colorTexture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || first.nextID != 2 || second.nextID != 0 {
		t.Fatal("target was not realized exclusively on its explicit device")
	}
	if ok, err := target.ensureTarget(device, 200, 160, 1); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if gotHandle, uploadErr := target.colorTexture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || first.nextID != 3 || second.nextID != 0 {
		t.Fatal("target resize used the global device")
	}
}
