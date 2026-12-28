package editor

import (
	"strconv"
	"strings"
	"testing"

	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/project/compiler"
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func doubleClickWorkspaceElement(t *testing.T, a *ModuleEditor, owner, element string) {
	t.Helper()
	event := htmlui.Event{ID: a.treeRowControlID(workspaceTreeRow{Scene: a.Document.Active, ID: owner, Element: element}), Kind: htmlui.EventClick}
	a.time++
	a.handleEvent(event)
	syncWorkspaceTest(t, a, a.world)
	a.time += .2
	a.handleEvent(event)
	syncWorkspaceTest(t, a, a.world)
	if a.editingElement != element || a.selectedElement != element || a.Selected != owner || a.viewport2D.err != nil || a.viewport3D.err != nil {
		t.Fatalf("editing %q, selection %q/%q, status %q", a.editingElement, a.Selected, a.selectedElement, a.status)
	}
}

func TestWorkspaceElementEditRestoresTreeScroll(t *testing.T) {
	a, context := workspaceElementDragFixture(t, nil)
	if err := a.Document.EditMod("button", "Long tree", func(mod *compiler.ModSpec) error {
		for i := range 48 {
			mod.Elements = append(mod.Elements, compiler.ModElementSpec{ID: "item" + strconv.Itoa(i)})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.changed()
	syncWorkspaceTest(t, a, context.World)
	a.outlinerScroll(context.World).Position[1] = -560
	doubleClickWorkspaceElement(t, a, "start", "item22")
	if len(a.rows) != 1 || a.rows[0].Element != "item22" {
		t.Fatal("scrolled leaf did not become the isolated root")
	}
	canvas := a.canvasBounds()
	box, ok := a.viewport2DSelectionBounds(0, a.viewport2DView())
	if !ok || abs(box.X+box.W/2-canvas.W/2) > .001 || abs(box.Y+box.H/2-canvas.H/2) > .001 {
		t.Fatal("empty element origin was not centered", box)
	}
	a.action("outliner-exit-module")
	syncWorkspaceTest(t, a, context.World)
	if got := a.outlinerScroll(context.World).Position[1]; got != -560 {
		t.Fatalf("tree scroll after leaving isolation = %v", got)
	}
}

func TestWorkspaceElementEditNestedPreviewAndBack(t *testing.T) {
	a, context := workspaceElementDragFixture(t, nil)
	v := &a.viewport2D
	matrix := func(id string) mgl32.Mat4 {
		return v.world.GetRef[scene.UIGlobalTransform](v.rows[0].targets[id]).Matrix
	}
	child, leaf := matrix("child"), matrix("leaf")
	revision, history := a.Document.Revision, len(a.Document.undo)
	a.handleEvent(htmlui.Event{ID: "element:main.json/start/group", Kind: htmlui.EventClick})
	doubleClickWorkspaceElement(t, a, "start", "child")
	if len(a.rows) != 2 || a.rows[0].Element != "child" || a.rows[0].Depth != 0 || a.rows[1].Element != "leaf" || a.rows[1].Depth != 1 {
		t.Fatalf("isolated tree contains unrelated rows: %+v", a.rows)
	}
	if len(v.rows[0].targets) != 2 || matrix("child") != child || matrix("leaf") != leaf || v.world.Has[scene.Sprite2D](v.rows[0].root) {
		t.Fatal("isolation lost ancestor transforms or kept module content")
	}
	if _, ok := a.fields[workspaceFieldID(modDocumentID("button"), "/elements/1/id", "")]; !ok {
		t.Fatal("Details lost the original definition index")
	}
	box, ok := a.viewport2DSelectionBounds(0, a.viewport2DView())
	canvas := a.canvasBounds()
	if !ok || abs(box.X+box.W/2-canvas.W/2) > .001 || abs(box.Y+box.H/2-canvas.H/2) > .001 {
		t.Fatal("isolated subtree was not centered", box)
	}
	doubleClickWorkspaceElement(t, a, "start", "leaf")
	if len(a.rows) != 1 || len(v.rows[0].targets) != 1 || matrix("leaf") != leaf {
		t.Fatal("leaf preview included a parent or sibling")
	}
	x, y := canvas.X+canvas.W/2, canvas.Y+canvas.H/2
	if id, element, hit := a.pickViewport2DTarget(x, y); id != "start" || element != "leaf" || !hit {
		t.Fatal("isolated leaf was not pickable", id, element)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		a.pickViewport2DTarget(x, y)
		a.focusViewport2D()
	}); allocs != 0 {
		t.Fatalf("isolated picking and framing allocated %g", allocs)
	}
	doubleClickWorkspaceElement(t, a, "start", "leaf")
	if !strings.Contains(workspaceShellTest(t, a), `aria-label="Back to element child"`) {
		t.Fatal("repeated double click added a duplicate scope")
	}
	a.handleEvent(htmlui.Event{ID: "outliner-exit-module", Kind: htmlui.EventClick})
	syncWorkspaceTest(t, a, context.World)
	if a.editingElement != "child" || a.selectedElement != "leaf" || len(a.rows) != 2 {
		t.Fatal("back did not restore parent editing")
	}
	escape := func() {
		in := input.NewState()
		in.PressKey(input.KeyEscape)
		a.updateOutlinerMenu(in)
		syncWorkspaceTest(t, a, context.World)
	}
	escape()
	if a.editingElement != "" || a.Local != "button" || v.rows[0].targets["other"] == 0 || !v.world.Has[scene.Sprite2D](v.rows[0].root) {
		t.Fatal("Escape failed to restore the module preview")
	}
	escape()
	if a.Local != "" || a.editingModule.ID != "" || a.Document.Revision != revision || len(a.Document.undo) != history {
		t.Fatal("navigation failed to return to the scene or changed authored data")
	}
}

func TestWorkspaceElementEditDragCreateDeleteAndUndo(t *testing.T) {
	a, context := workspaceElementDragFixture(t, nil)
	doubleClickWorkspaceElement(t, a, "start", "group")
	doubleClickWorkspaceElement(t, a, "start", "child")
	v := &a.viewport2D
	box, _ := a.viewport2DContentBounds(v.rows[0].targets["child"], a.viewport2DView(), false)
	canvas := a.canvasBounds()
	x, y := canvas.X+box.X+box.W/2, canvas.Y+box.Y+box.H/2
	a.pressViewport2D(x, y)
	a.updatePlacementDrag(input.Pointer{X: x + 30, Y: y + 20, Released: true})
	syncWorkspaceTest(t, a, context.World)
	moved, _ := a.viewport2DContentBounds(v.rows[0].targets["child"], a.viewport2DView(), false)
	if abs(moved.X-box.X-30) > .001 || abs(moved.Y-box.Y-20) > .001 || a.Document.Scene().Dirty {
		t.Fatal("drag did not edit the isolated transform in parent coordinates", box, moved)
	}
	a.contextScene, a.contextParent, a.contextMod, a.contextElement = a.Document.Active, "start", "button", "child"
	a.action("outliner-new-element")
	syncWorkspaceTest(t, a, context.World)
	if v.rows[0].targets["element1"] == 0 || a.modElements("button")[4].Parent != "child" {
		t.Fatal("new element escaped isolation")
	}
	a.action("edit.delete")
	syncWorkspaceTest(t, a, context.World)
	if a.editingElement != "group" || a.selectedElement != "group" || a.Document.Instance("start") == nil || len(a.modElements("button")) != 2 {
		t.Fatal("deleting an isolated root failed to return to the surviving parent")
	}
	a.action("undo")
	syncWorkspaceTest(t, a, context.World)
	if a.editingElement != "group" || v.rows[0].targets["element1"] == 0 || v.rows[0].targets["other"] != 0 {
		t.Fatal("undo lost isolation")
	}
}

func TestWorkspaceElementEdit3D(t *testing.T) {
	a, context := workspace3DEditorFixture(t, nil)
	a.enterModuleEdit(a.Document.Active, "model")
	doubleClickWorkspaceElement(t, a, "model", "parent")
	v := &a.viewport3D
	parts := v.rows[0].parts
	visible := func(i int) bool { return v.world.GetRef[scene.Visibility](parts[i].entity).Visible }
	if parts[0].visible || visible(0) || !visible(2) || v.view.target != (mgl32.Vec3{2, 3, 4}) {
		t.Fatal("3D preview did not isolate and frame the selected subtree", v.view.target)
	}
	doubleClickWorkspaceElement(t, a, "model", "child")
	if parts[1].visible || !visible(2) || v.world.GetRef[scene.GlobalTransform](parts[2].entity).Matrix.Col(3).Vec3() != (mgl32.Vec3{2, 3, 4}) {
		t.Fatal("3D preview lost the parent transform or kept unrelated content")
	}
	a.action("outliner-exit-module")
	a.action("outliner-exit-module")
	syncWorkspaceTest(t, a, context.World)
	if !visible(0) || !visible(2) {
		t.Fatal("3D module content stayed hidden after leaving isolation")
	}
}

func TestWorkspaceElementEditAnimationExternalTarget(t *testing.T) {
	a := animationEditorFixture(t)
	if err := a.Document.EditMod("button", "External track", func(mod *compiler.ModSpec) error {
		clip := &mod.Elements[0].Components.Animation.Clip
		track := clip.FloatTracks[0]
		track.Binding.Path = "other"
		clip.FloatTracks = append(clip.FloatTracks, track)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	doubleClickWorkspaceElement(t, a, "start", "face")
	v := &a.viewport2D
	tracks := func() int { return len(v.world.GetRef[scene.Animator](v.rows[0].targets["face"]).Clip.FloatTracks) }
	if !a.animation.Active || tracks() != 1 || len(animationFixtureClip(a).FloatTracks) != 2 {
		t.Fatal("external animation track leaked into preview or changed the definition")
	}
	a.action("outliner-exit-module")
	syncWorkspaceTest(t, a, a.world)
	if tracks() != 2 {
		t.Fatal("leaving isolation failed to restore the full clip")
	}
}

func TestWorkspaceElementEditNestedModuleRenameAndReload(t *testing.T) {
	a, context := workspaceElementDragFixture(t, nil)
	if err := a.Document.MoveInstance("start", "other", 0); err != nil {
		t.Fatal(err)
	}
	a.enterModuleEdit(a.Document.Active, "other")
	a.handleEvent(htmlui.Event{ID: "select:start", Kind: htmlui.EventClick})
	syncWorkspaceTest(t, a, context.World)
	doubleClickWorkspaceElement(t, a, "start", "other")
	if a.Local != "button" || a.editingModule.ID != "start" || len(a.viewport2D.rows[0].targets) != 1 {
		t.Fatal("preview used the enclosing module")
	}
	field := workspaceFieldID(modDocumentID("button"), "/elements/2/id", "")
	a.handleEvent(htmlui.Event{ID: field, Kind: htmlui.EventInput, Value: "renamed"})
	syncWorkspaceTest(t, a, context.World)
	if a.viewport2D.rows[0].targets["renamed"] == 0 || !a.hasDrafts() {
		t.Fatal("draft preview lost the isolated element")
	}
	a.action("save")
	syncWorkspaceTest(t, a, context.World)
	a.action("file.reload")
	syncWorkspaceTest(t, a, context.World)
	if a.editingElement != "renamed" || a.selectedElement != "renamed" || a.viewport2D.rows[0].targets["renamed"] == 0 {
		t.Fatalf("save/reload lost isolation: %s", a.status)
	}
	a.action("outliner-exit-module")
	syncWorkspaceTest(t, a, context.World)
	if a.editingElement != "" || a.editingModule.ID != "other" || a.Local != "empty" || a.viewport2D.rows[0].mod != "empty" {
		t.Fatal("returning from a nested instance lost the original module")
	}
}
