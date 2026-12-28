package editor

import (
	"math"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/project/compiler"
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func workspace3DCanvasPoint(t *testing.T, a *ModuleEditor, entity ecs.Entity) (float32, float32) {
	t.Helper()
	v, bounds := &a.viewport3D, a.canvasBounds()
	projection, _ := v.world.Get[scene.Projection](v.view.camera)
	camera := preview3DCameraTransformAround(v.view.target, v.view.yaw, v.view.pitch, v.view.distance/a.zoom).LocalMatrix()
	global, _ := v.world.Get[scene.GlobalTransform](entity)
	point := projection.Matrix(bounds.W, bounds.H).Mul4(camera.Inv()).Mul4x1(global.Matrix.Col(3))
	x, y := bounds.X+(point[0]/point[3]+1)*bounds.W*.5, bounds.Y+(1-point[1]/point[3])*bounds.H*.5
	if point[3] <= 0 || !viewportContains(bounds, x, y) {
		t.Fatal("test node is outside the canvas", point)
	}
	return x, y
}

func TestWorkspaceCanvasSelectsFrontModuleAndRevealsTree(t *testing.T) {
	a := workspaceEditorFixture(t)
	if err := a.Document.MoveInstance("again", "start", 0); err != nil {
		t.Fatal(err)
	}
	if err := a.Document.EditInstance("again", "Overlap modules", func(value *compiler.ModInstanceSpec) error {
		value.Placement.Position = []float32{0, 0}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.selectInstance("start")
	a.collapsedScenes = map[project.SceneID]bool{a.Document.Active: true}
	a.collapsedModules = map[workspaceModuleKey]bool{{Scene: a.Document.Active, ID: "start"}: true}
	context := &ecs.SystemContext{World: ecs.NewWorld()}
	syncWorkspaceTest(t, a, context.World)
	revision, history := a.Document.Revision, len(a.Document.undo)
	bounds, frame := a.canvasBounds(), a.viewport2D.frame
	x, y := bounds.X+frame.X+60*a.canvasScale, bounds.Y+frame.Y+80*a.canvasScale
	a.pressViewport2D(x, y)
	if a.Selected != "again" || a.canvasDrag.ID != "again" || a.collapsedScenes[a.Document.Active] || a.collapsedModules[workspaceModuleKey{Scene: a.Document.Active, ID: "start"}] {
		t.Fatal("current selection blocked the front module or left its tree collapsed", a.Selected)
	}
	a.updatePlacementDrag(input.Pointer{X: x, Y: y, Released: true})
	syncWorkspaceTest(t, a, context.World)
	if _, ok := htmlui.ControlByID(context.World, a.shell, "select:again"); !ok {
		t.Fatal("canvas-selected node is not visible in the tree")
	}
	if a.Document.Revision != revision || len(a.Document.undo) != history {
		t.Fatal("canvas selection authored a movement")
	}
}

func TestWorkspaceCanvasSwitchesElementModuleAndBlankSelection(t *testing.T) {
	a, context := workspaceElementDragFixture(t, nil)
	group := a.treeRowControlID(workspaceTreeRow{Scene: a.Document.Active, ID: "start", Group: "elements"})
	a.collapsedModules = map[workspaceModuleKey]bool{{Scene: a.Document.Active, ID: "start"}: true}
	a.sectionsCollapsed[group] = true
	syncWorkspaceTest(t, a, context.World)
	revision, history := a.Document.Revision, len(a.Document.undo)
	click := func(x, y float32, want string) {
		t.Helper()
		a.pressViewport2D(x, y)
		a.updatePlacementDrag(input.Pointer{X: x, Y: y, Released: true})
		syncWorkspaceTest(t, a, context.World)
		if a.selectedElement != want || a.canvasDrag.ID != "" {
			t.Fatal("canvas did not select the actual hit element", a.selectedElement, want)
		}
	}
	for _, id := range []string{"child", "leaf"} {
		entity := a.viewport2D.rows[0].targets[id]
		box, _ := a.viewport2DContentBounds(entity, a.viewport2DView(), false)
		canvas := a.canvasBounds()
		click(canvas.X+box.X+box.W/2, canvas.Y+box.Y+box.H/2, id)
		control := a.treeRowControlID(workspaceTreeRow{Scene: a.Document.Active, ID: "start", Element: id})
		if _, ok := htmlui.ControlByID(context.World, a.shell, control); !ok || a.sectionsCollapsed[group] {
			t.Fatal("canvas selection did not reveal the element in the tree", id)
		}
	}
	canvas, frame := a.canvasBounds(), a.viewport2D.frame
	click(canvas.X+frame.X+80*a.canvasScale, canvas.Y+frame.Y+20*a.canvasScale, "")
	if a.Selected != "start" {
		t.Fatal("clicking the module root did not select the module")
	}
	// This point is inside the module selection rectangle but between its visuals.
	click(canvas.X+frame.X+100*a.canvasScale, canvas.Y+frame.Y+80*a.canvasScale, "")
	if a.Selected != "" || a.Local != "button" {
		t.Fatal("empty canvas did not clear selection while retaining module editing")
	}
	if a.Document.Revision != revision || len(a.Document.undo) != history {
		t.Fatal("selection-only clicks changed authored content")
	}
	if allocs := testing.AllocsPerRun(100, func() { a.pickViewport2DTarget(canvas.X+frame.X+80*a.canvasScale, canvas.Y+frame.Y+20*a.canvasScale) }); allocs != 0 {
		t.Fatalf("2D picking allocated %g", allocs)
	}
}

func TestWorkspaceCanvasDragsSelectedElementThroughOverlappingContent(t *testing.T) {
	for _, front := range []string{"icon", "overlay"} {
		t.Run(front, func(t *testing.T) {
			a := workspaceEditorFixture(t)
			if err := a.Document.EditMod("button", "Overlap button content", func(mod *compiler.ModSpec) error {
				mod.Elements = []compiler.ModElementSpec{
					{ID: "sound", Transform: compiler.ModTransformSpec{Position: []float32{40, 60}}},
					{ID: "icon", Parent: "sound", Components: project.ModComponents{Size: []float32{80, 80}, Sprite: &project.ModSpriteSpec{Texture: &project.TextureSpec{Color: "#ffffff"}}}},
				}
				if front == "overlay" {
					mod.Elements = append(mod.Elements, compiler.ModElementSpec{ID: front, Components: project.ModComponents{Size: []float32{200, 200}, Sprite: &project.ModSpriteSpec{Texture: &project.TextureSpec{Color: "#ffffff"}}}})
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			a.enterModuleEdit(a.Document.Active, "start")
			a.handleEvent(htmlui.Event{ID: "element:main.json/start/sound", Kind: htmlui.EventClick})
			world := ecs.NewWorld()
			syncWorkspaceTest(t, a, world)
			icon := a.viewport2D.rows[0].targets["icon"]
			box, _ := a.viewport2DContentBounds(icon, a.viewport2DView(), false)
			canvas := a.canvasBounds()
			x, y := canvas.X+box.X+box.W/2, canvas.Y+box.Y+box.H/2
			history := len(a.Document.undo)
			if allocs := testing.AllocsPerRun(100, func() { a.pickViewport2DTarget(x, y) }); allocs != 0 {
				t.Fatalf("overlap picking allocated %g", allocs)
			}
			a.pressViewport2D(x, y)
			if a.selectedElement != "sound" || a.canvasDrag.Element != "sound" {
				t.Fatal("press stole the tree selection", a.selectedElement, a.canvasDrag.Element)
			}
			a.updatePlacementDrag(input.Pointer{X: x + 20, Y: y + 10, Down: true})
			syncWorkspaceTest(t, a, world)
			moved, _ := a.viewport2DContentBounds(icon, a.viewport2DView(), false)
			if abs(moved.X-box.X-20) > .001 || abs(moved.Y-box.Y-10) > .001 {
				t.Fatal("child did not move with its selected parent", box, moved)
			}
			a.updatePlacementDrag(input.Pointer{X: x + 20, Y: y + 10, Released: true})
			elements := a.Document.Mods["button"].Compiled.Elements
			if a.selectedElement != "sound" || len(a.Document.undo) != history+1 || abs(elements[0].Transform.Position[0]-40-20/a.canvasScale) > .001 {
				t.Fatal("drag did not commit to the selected parent", a.selectedElement, elements[0].Transform.Position)
			}
			for _, child := range elements[1:] {
				if child.Transform.Position != [3]float32{} {
					t.Fatal("drag changed another element", child.ID)
				}
			}
			syncWorkspaceTest(t, a, world)
			a.pressViewport2D(x+20, y+10)
			in := input.NewState()
			in.PressKey(input.KeyEscape)
			a.updateOutlinerMenu(in)
			a.updatePlacementDrag(input.Pointer{X: x + 20, Y: y + 10, Released: true})
			if a.selectedElement != "sound" || a.canvasDrag.ID != "" {
				t.Fatal("Escape applied the pending click", a.selectedElement)
			}
			a.pressViewport2D(x+20, y+10)
			a.updatePlacementDrag(input.Pointer{X: x + 21, Y: y + 10, Released: true})
			if a.selectedElement != front || a.canvasDrag.ID != "" || len(a.Document.undo) != history+1 {
				t.Fatal("plain click did not select the front element without moving it", a.selectedElement)
			}
		})
	}
}

func TestWorkspaceCanvasGroupDoesNotCaptureGapsBetweenChildren(t *testing.T) {
	a, _ := workspaceElementDragFixture(t, nil)
	a.selectElement("start", "group")
	row, view := &a.viewport2D.rows[0], a.viewport2DView()
	child, _ := a.viewport2DContentBounds(row.targets["child"], view, false)
	leaf, _ := a.viewport2DContentBounds(row.targets["leaf"], view, false)
	box, _ := a.viewport2DSelectionBounds(0, view)
	x, y := leaf.X+leaf.W/2, child.Y+child.H/2
	if !viewportContains(box, x, y) {
		t.Fatal("test point is outside the group")
	}
	canvas := a.canvasBounds()
	if id, _, hit := a.pickViewport2DTarget(canvas.X+x, canvas.Y+y); hit || id != "" {
		t.Fatal("empty space inside the selection bounds was picked", id, hit)
	}
}

func TestWorkspaceCanvasRotatedPickingRejectsBoundingBoxCorners(t *testing.T) {
	a := workspaceEditorFixture(t)
	if err := a.Document.EditMod("button", "Rotate", func(mod *compiler.ModSpec) error {
		mod.Transform.Rotation = []float32{0, 0, math.Pi / 4}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	context := &ecs.SystemContext{World: ecs.NewWorld()}
	if err := a.sync(context); err != nil {
		t.Fatal(err)
	}
	canvas := a.canvasBounds()
	box, _ := a.viewport2DContentBounds(a.viewport2D.rows[0].root, a.viewport2DView(), false)
	if id, _, _ := a.pickViewport2DTarget(canvas.X+box.X+a.canvasScale, canvas.Y+box.Y+a.canvasScale); id != "" {
		t.Fatal("rotated sprite's empty bounding-box corner remained selectable", id)
	}
}

func TestWorkspace3DCanvasSwitchesElementAndModuleSelection(t *testing.T) {
	a, context := workspace3DEditorFixture(t, nil)
	a.enterModuleEdit(a.Document.Active, "model")
	syncWorkspaceTest(t, a, context.World)
	revision, history := a.Document.Revision, len(a.Document.undo)
	click := func(entity ecs.Entity, want string) {
		t.Helper()
		x, y := workspace3DCanvasPoint(t, a, entity)
		a.pressViewport3D(x, y)
		a.updatePlacementDrag(input.Pointer{X: x, Y: y, Released: true})
		syncWorkspaceTest(t, a, context.World)
		if a.Selected != "model" || a.selectedElement != want {
			t.Fatal("3D canvas did not switch to the actual mesh", a.Selected, a.selectedElement, want)
		}
	}
	row := &a.viewport3D.rows[0]
	click(row.parts[2].entity, "child")
	click(row.parts[0].entity, "")
	bounds := a.canvasBounds()
	a.pressViewport3D(bounds.X+10, bounds.Y+10)
	if a.Selected != "" || a.selectedElement != "" || a.Local != "model" {
		t.Fatal("3D empty canvas did not clear selection")
	}
	if a.Document.Revision != revision || len(a.Document.undo) != history {
		t.Fatal("3D selection authored a movement")
	}
	x, y := workspace3DCanvasPoint(t, a, row.parts[2].entity)
	if allocs := testing.AllocsPerRun(100, func() { a.pickViewport3DTarget(x, y) }); allocs != 0 {
		t.Fatalf("3D picking allocated %g", allocs)
	}
}
