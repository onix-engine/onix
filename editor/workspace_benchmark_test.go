package editor

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/project/compiler"
)

func benchmarkWorkspaceDocument(b *testing.B, count int) *WorkspaceDocument {
	b.Helper()
	directory := b.TempDir()
	if _, err := CreateModuleProject(directory, CreateProjectOptions{Width: 750, Height: 1624}); err != nil {
		b.Fatal(err)
	}
	mod := compiler.ModSpec{Elements: make([]compiler.ModElementSpec, 100)}
	for i := range mod.Elements {
		mod.Elements[i] = compiler.ModElementSpec{
			ID:         fmt.Sprintf("part%d", i),
			Transform:  compiler.ModTransformSpec{Position: []float32{float32(i), 0}},
			Components: project.ModComponents{Size: []float32{10, 10}, Sprite: &project.ModSpriteSpec{Texture: &project.TextureSpec{Color: "#ffffff"}}},
		}
	}
	data, err := documentJSON(mod)
	if err != nil {
		b.Fatal(err)
	}
	for i := range count {
		if err := writeWorkspaceFile(filepath.Join(directory, fmt.Sprintf("mod%d", i), "mod.json"), data); err != nil {
			b.Fatal(err)
		}
	}
	if err := writeWorkspaceFile(filepath.Join(directory, "resources", "scenes", "main.json"), []byte(`{"modules":[{"id":"item","mod":"mod0"}]}`)); err != nil {
		b.Fatal(err)
	}
	w, err := LoadWorkspaceDocument(directory)
	if err != nil {
		b.Fatal(err)
	}
	return w
}

func BenchmarkWorkspaceDocumentDirty(b *testing.B) {
	for _, count := range []int{1, 10, 50} {
		b.Run(fmt.Sprintf("modules_%d", count), func(b *testing.B) {
			w := benchmarkWorkspaceDocument(b, count)
			if err := w.EditMod("mod0", "Rename", func(spec *compiler.ModSpec) error {
				spec.Name = "Renamed"
				return nil
			}); err != nil {
				b.Fatal(err)
			}
			if !w.Dirty() {
				b.Fatal("edited module is not dirty")
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = w.Dirty()
			}
		})
	}
}

func BenchmarkWorkspaceStagedViewMod(b *testing.B) {
	a := ModuleEditor{Document: benchmarkWorkspaceDocument(b, 10)}
	patches := map[DocumentID][]DocumentPatch{"mod0/mod.json": {{Pointer: "/name", Value: []byte(`"Renamed"`)}}}
	if err := a.stagePatches(patches); err != nil {
		b.Fatal(err)
	}
	if a.viewMod("mod0").Name != "Renamed" {
		b.Fatal("staged view lost the edit")
	}
	b.ReportAllocs()
	for b.Loop() {
		for range 50 {
			_ = a.viewMod("mod0")
		}
	}
}

func BenchmarkWorkspaceDraftField(b *testing.B) {
	for _, count := range []int{1, 10, 50} {
		b.Run(fmt.Sprintf("modules_%d", count), func(b *testing.B) {
			w := benchmarkWorkspaceDocument(b, count)
			field := workspaceField{Target: "mod0/mod.json", Pointer: "/name", Kind: "string", Axis: -1}
			a := ModuleEditor{Document: w, fields: map[string]workspaceField{"name": field}, drafts: map[string]string{"name": "first"}}
			a.syncDraftPreview()
			if a.draftPreview.document == nil {
				b.Fatal("draft did not compile")
			}
			b.ReportAllocs()
			for b.Loop() {
				if a.drafts["name"] == "first" {
					a.drafts["name"] = "second"
				} else {
					a.drafts["name"] = "first"
				}
				a.syncDraftPreview()
			}
		})
	}
}

func BenchmarkWorkspaceSceneTree(b *testing.B) {
	a := ModuleEditor{Document: &WorkspaceDocument{Active: "main.json"}, rowByID: make(map[string]int)}
	var view editorVNodeView
	modules := make([]compiler.ModInstanceSpec, 1000)
	for i := range modules {
		modules[i].ID = fmt.Sprintf("demoModule%d", i)
	}
	update := func() {
		clear(a.rowByID)
		a.rows = a.rows[:0]
		view.reset()
		a.sceneTree(&view, "main.json", modules, "", 0, false)
		view.nodes()
	}
	update()
	b.ReportAllocs()
	for b.Loop() {
		update()
	}
}

func TestWorkspaceRetainedFormatting(t *testing.T) {
	a := ModuleEditor{Document: &WorkspaceDocument{Active: "main.json"}, rowByID: make(map[string]int), fields: make(map[string]workspaceField), controlValues: make(map[string]string)}
	frame := &editorDialogFrame{}
	a.dialogUI.htmlDialogFrames = map[string]*editorDialogFrame{"test": frame}
	var view editorVNodeView
	modules := []compiler.ModInstanceSpec{{ID: "one"}, {ID: "two"}}
	update := func() {
		clear(a.fields)
		clear(a.controlValues)
		clear(a.rowByID)
		a.rows = a.rows[:0]
		view.reset()
		a.sceneTree(&view, "main.json", modules, "", 0, false)
		a.sectionWithRemove(&view, "content:/components/sprite", "Sprite", "remove:sprite")
		a.vector(&view, "test", "/position", "Position", nil, axesXYZ, 0)
		a.sectionEnd(&view)
		view.nodes()
		frame.reset(rect{}, rect{})
		a.dialogElement("test", "label", 24, 32, 380, 64)
	}
	update()
	if n := testing.AllocsPerRun(100, update); n != 0 {
		t.Fatalf("stable rows, fields and dialog allocated %g times", n)
	}
	if got := frame.Elements["label"].Style; got != "position:absolute;left:24px;top:32px;width:380px;height:64px" {
		t.Fatal(got)
	}
	a.Document.Active = "other.json"
	update()
	if a.rows[0].Control != "tree-select:main.json/one" || len(a.rowByID) != 0 {
		t.Fatalf("wrong inactive row: %+v", a.rows[0])
	}
	modules[0], modules[1] = modules[1], modules[0]
	update()
	if a.rows[0].Control != "tree-select:main.json/two" {
		t.Fatal("reused a displaced control")
	}
}
