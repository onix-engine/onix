package editor

import (
	"math"
	"testing"

	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/project/compiler"
	"github.com/onix-engine/onix/scene"
)

func TestWorkspace3DGizmoEdits(t *testing.T) {
	for _, test := range []struct {
		tool   viewport3DTool
		handle viewport3DHandle
		local  bool
	}{
		{viewport3DMove, handleX, false},
		{viewport3DRotate, handleZ, false},
		{viewport3DScale, handleCenter, false},
		{viewport3DScale, handleY, true},
		{viewport3DRotate, handleZ, true},
	} {
		t.Run(test.tool.label(), func(t *testing.T) {
			a, ctx := workspace3DEditorFixture(t, nil)
			if err := a.Document.EditScene(a.Document.Active, "Scene", func(spec *compiler.SceneSpec) error {
				spec.Transform.Rotation = []float32{.1, .2, .3}
				spec.Transform.Scale = []float32{2, 1.5, 1}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if test.local {
				a.enterModuleEdit(a.Document.Active, "model")
				a.selectElement("model", "parent")
			} else {
				a.selectInstance("model")
			}
			syncView := func() {
				t.Helper()
				if err := a.sync(ctx); err != nil {
					t.Fatal(err)
				}
			}
			syncView()
			a.focusViewport3D()
			a.settings.SnapToGrid = true
			a.settings.Viewport3D.SnapStep = .5
			in := input.NewState()
			ctx.World.InsertResource(in)
			frame := func() {
				t.Helper()
				if err := a.update(ctx); err != nil {
					t.Fatal(err)
				}
				in.EndFrame()
				syncView()
			}
			target, ok := a.viewport3DTarget()
			if !ok {
				t.Fatal("missing target")
			}
			matrix := func() mgl32.Mat4 {
				v := &a.viewport3D
				return v.world.GetRef[scene.GlobalTransform](v.rows[target.index].parts[2].entity).Matrix
			}
			original := matrix()
			history := len(a.Document.undo)
			revision := a.Document.Revision
			key := [...]input.KeyCode{input.KeyW, input.KeyQ, input.KeyE, input.KeyR}[test.tool]
			bounds := a.canvasBounds()
			in.MoveMouse(float64(bounds.X+bounds.W/2), float64(bounds.Y+bounds.H/2))
			in.PressKey(key)
			frame()
			in.ReleaseKey(key)
			g, ok := a.viewport3DGizmo(target, a.viewport3DCamera())
			if !ok || g.tool != test.tool {
				t.Fatal("missing gizmo", g.tool)
			}
			var from, to mgl32.Vec2
			switch {
			case test.tool == viewport3DRotate:
				from, to = g.rings[2][3], g.rings[2][7]
			case test.handle == handleCenter:
				from, to = g.center, g.center.Add(mgl32.Vec2{50, -25})
			default:
				axis := g.axes[test.handle-handleX]
				from, to = g.center.Add(axis), g.center.Add(axis.Mul(1.6))
			}
			start := func() {
				t.Helper()
				in.PressMouse(input.MouseLeft, float64(from.X()), float64(from.Y()))
				frame()
				if a.canvasDrag.ID == "" || a.canvasDrag.gizmo.handle != test.handle {
					t.Fatal("wrong handle", a.canvasDrag.gizmo.handle)
				}
				in.MoveMouse(float64(to.X()), float64(to.Y()))
				frame()
			}
			start()
			if matrix() == original || a.Document.Revision != revision {
				t.Fatal("preview did not stay private")
			}
			in.PressKey(input.KeyEscape)
			frame()
			if matrix() != original || a.canvasDrag.ID != "" || len(a.Document.undo) != history {
				t.Fatal("Esc failed to restore the selection")
			}
			in.ReleaseKey(input.KeyEscape)
			in.ReleaseMouse(input.MouseLeft, float64(to.X()), float64(to.Y()))
			frame()
			start()
			preview := matrix()
			change := a.canvasDrag.gizmo.current
			switch test.tool {
			case viewport3DMove:
				delta := a.canvasDrag.WorldDelta
				if delta.X() == 0 || delta.Y() != 0 || delta.Z() != 0 || abs(delta.X()*2-float32(math.Round(float64(delta.X()*2)))) > .001 {
					t.Fatal("movement escaped snapped world axis", delta)
				}
			case viewport3DRotate:
				if abs(change.Rotation[2]-math.Pi/4) > .001 {
					t.Fatal("rotation failed", change)
				}
			case viewport3DScale:
				if abs(change.Scale[1]-1.6) > .001 || (change.Scale[0] == 1) != (test.handle == handleY) {
					t.Fatal("scale failed", change)
				}
			}
			in.ReleaseMouse(input.MouseLeft, float64(to.X()), float64(to.Y()))
			frame()
			if len(a.Document.undo) != history+1 {
				t.Fatal("expected one undo entry")
			}
			for i, v := range matrix() {
				if abs(v-preview[i]) > .0001 {
					t.Fatal("preview differed from commit", preview, matrix())
				}
			}
			if err := a.Document.Undo(); err != nil {
				t.Fatal(err)
			}
			a.changed()
			syncView()
			if matrix() != original {
				t.Fatal("undo lost the initial transform")
			}
		})
	}
}

func TestWorkspace3DToolbar(t *testing.T) {
	a, _ := workspace3DEditorFixture(t, nil)
	for _, width := range []float32{850, 1024, 1600} {
		a.width = width
		bounds := a.canvasBounds()
		bar := viewport3DToolbarLayout(bounds)
		compass := a.preview3DOrientationRect()
		for i, b := range viewport3DButtons {
			r := bar.button(i)
			x, y := r.X+r.W/2, r.Y+r.H/2
			if !viewport3DContains(bounds, x, y) || bar.hit(x, y) != b.action || viewport3DContains(compass, x, y) {
				t.Fatalf("button %s conflicts with viewport at %g", b.hint, width)
			}
		}
	}
	in := input.NewState()
	revision := a.Document.Revision
	for i, b := range viewport3DButtons {
		r := viewport3DToolbarLayout(a.canvasBounds()).button(i)
		x, y := float64(r.X+r.W/2), float64(r.Y+r.H/2)
		in.PressMouse(input.MouseLeft, x, y)
		a.updateViewport3DInput(in)
		in.EndFrame()
		in.ReleaseMouse(input.MouseLeft, x, y)
		a.updateViewport3DInput(in)
		in.EndFrame()
		if a.canvasDrag.ID != "" || a.Document.Revision != revision {
			t.Fatal("toolbar edited the scene", b.hint)
		}
	}
	v := &a.viewport3D.view
	if !v.settingsOpen || !v.hideHelpers || !a.settings.Viewport3D.HideGrid || v.tool != viewport3DScale {
		t.Fatal("toolbar actions did not reach viewport")
	}
	in.PressKey(input.KeyEscape)
	a.updateViewport3DInput(in)
	if v.settingsOpen {
		t.Fatal("settings stayed open")
	}
}
