package editor

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/onix-engine/onix/project/compiler"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func enableButtonBehavior(t *testing.T, w *WorkspaceDocument) {
	t.Helper()
	if err := w.EditMod("button", "Set behavior", func(mod *compiler.ModSpec) error {
		mod.Behavior = "Mod"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceInstanceConnections(t *testing.T) {
	w := workspaceFixture(t)
	enableButtonBehavior(t, w)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...compiler.ConnectionSpec) {
		t.Helper()
		if got := w.Scene().Spec.Connections; !slices.Equal(got, want) {
			t.Fatalf("connections = %+v, want %+v", got, want)
		}
	}
	must(w.AddInstance("child", "button", "start"))
	links := []compiler.ConnectionSpec{
		{From: "$input", To: "start.Input"},
		{From: "start.Click", To: "child.React"},
		{From: "child.Done", To: "again.Finish"},
		{From: "again.Click", To: "start.React"},
		{From: "again.Click", To: "again.React"},
	}
	must(w.EditScene(w.Active, "Connect", func(s *compiler.SceneSpec) error {
		s.Connections = links
		return nil
	}))
	must(w.EditInstance("start", "Rename", func(m *compiler.ModInstanceSpec) error {
		m.ID = "first"
		return nil
	}))
	renamed := slices.Clone(links)
	renamed[0].To, renamed[1].From, renamed[3].To = "first.Input", "first.Click", "first.React"
	check(renamed...)
	must(w.Undo())
	check(links...)
	must(w.Redo())
	must(w.DuplicateInstance("first", "copy"))
	internal := compiler.ConnectionSpec{From: "copy.Click", To: "copy_child.React"}
	check(append(renamed, internal)...)
	must(w.DeleteInstance("first"))
	check(links[4], internal)
	must(w.Undo())
	check(append(renamed, internal)...)
	must(w.MoveInstance("copy", "again", 0))
	check(append(renamed, internal)...)
	must(w.DeleteInstances(map[string]bool{"child": true, "again": true}))
	check(renamed[0])
	must(w.Undo())
	check(append(renamed, internal)...)
}

func TestWorkspaceConnectionDrafts(t *testing.T) {
	a := workspaceEditorFixture(t)
	enableButtonBehavior(t, a.Document)
	a.selectScene(string(a.Document.Active))
	target := sceneDocumentID(a.Document.Active)
	input := func(path, value string) {
		t.Helper()
		id := workspaceFieldID(target, "/connections/"+path, "")
		if _, ok := a.fields[id]; !ok {
			t.Fatalf("missing field %q, %s", id, a.status)
		}
		a.handleEvent(htmlui.Event{Kind: htmlui.EventInput, ID: id, Value: value})
	}
	add := func() {
		t.Helper()
		if !strings.Contains(workspaceShellTest(t, a), `id="add:connection"`) {
			t.Fatal("scene does not offer connection editing")
		}
		a.handleEvent(htmlui.Event{Kind: htmlui.EventClick, ID: "add:connection"})
		workspaceShellTest(t, a)
	}
	add()
	input("0/from", "$input")
	input("0/to", "start.Input")
	add()
	input("1/from", "start.Pressed")
	input("1/to", "missing.Handle")
	if err := a.applyDrafts(); err == nil || !strings.Contains(err.Error(), "unknown instance") || !a.hasDrafts() || len(a.Document.Scene().Spec.Connections) != 0 {
		t.Fatalf("invalid draft was lost or partially committed: %v", err)
	}
	input("1/to", "again.Handle")
	if err := a.applyDrafts(); err != nil {
		t.Fatal(err)
	}
	want := []compiler.ConnectionSpec{{From: "$input", To: "start.Input"}, {From: "start.Pressed", To: "again.Handle"}}
	if got := a.Document.Scene().Spec.Connections; !slices.Equal(got, want) {
		t.Fatalf("saved connections = %+v", got)
	}
	workspaceShellTest(t, a)
	a.handleEvent(htmlui.Event{Kind: htmlui.EventClick, ID: "remove:" + url.PathEscape(string(target)) + "|/connections/0"})
	if err := a.applyDrafts(); err != nil || !slices.Equal(a.Document.Scene().Spec.Connections, want[1:]) {
		t.Fatalf("remove connection: %v, %s", err, a.status)
	}
	if err := a.Document.Undo(); err != nil || !slices.Equal(a.Document.Scene().Spec.Connections, want) {
		t.Fatalf("undo connection removal: %v", err)
	}
}

const workspaceButtonPorts = `package button
import m "github.com/onix-engine/onix/module"
type Count = int
type Mod struct {
	Changed m.State[Count]
	Pressed m.Out[m.Signal]
	hidden m.Out[int]
}
func (*Mod) Input(*m.Context, m.Input) error { return nil }
func (*Mod) CountChanged(*m.Context, int) error { return nil }
func (*Mod) React(*m.Context, m.Signal) error { return nil }
func (*Mod) private(*m.Context, Count) error { return nil }
func (Mod) WrongReceiver(*m.Context, Count) error { return nil }
func (*Mod) Extra(*m.Context, Count, Count) error { return nil }
`

func workspacePortFixture(t *testing.T) *ModuleEditor {
	t.Helper()
	a := workspaceEditorFixture(t)
	w := a.Document
	moduleBuildFile(t, w.ProjectDir, "button/mod.go", workspaceButtonPorts)
	moduleBuildFile(t, w.ProjectDir, "scene.go", `package main
import "github.com/onix-engine/onix/module"
type MainScene struct { Reset module.Out[int] }
func (*MainScene) Display(*module.Context, int) error { return nil }
`)
	enableButtonBehavior(t, w)
	if err := w.AddInstance("child", "button", "start"); err != nil {
		t.Fatal(err)
	}
	if err := w.EditScene(w.Active, "Attach scene behavior", func(spec *compiler.SceneSpec) error {
		spec.Behavior = "MainScene"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.selectScene(string(w.Active))
	workspaceShellTest(t, a)
	if w.ports != nil {
		t.Fatal("inspecting an empty connection list scanned the project")
	}
	a.handleEvent(htmlui.Event{Kind: htmlui.EventClick, ID: "add:connection"})
	return a
}

func TestWorkspaceConnectionPickerFiltersAndKeepsDrafts(t *testing.T) {
	a := workspacePortFixture(t)
	w := a.Document
	shell := workspaceShellTest(t, a)
	for _, text := range []string{"Edit names", "Refresh ports", "start.Changed", "again.Pressed", "child.Changed", "$input", "Reset"} {
		if !strings.Contains(shell, text) {
			t.Fatalf("missing choice %q", text)
		}
	}
	id := func(member string) string {
		return workspaceFieldID(sceneDocumentID(w.Active), "/connections/0/"+member, "")
	}
	selectPort := func(member, value string) string {
		t.Helper()
		a.handleEvent(htmlui.Event{Kind: htmlui.EventChange, ID: id(member), Value: value})
		return workspaceShellTest(t, a)
	}
	shell = selectPort("from", "child.Changed")
	if !strings.Contains(shell, "State · int") || !strings.Contains(shell, "start.CountChanged") || !strings.Contains(shell, "Display") {
		t.Fatal("matching receivers missing")
	}
	for _, text := range []string{"child.hidden", "again.Input", "start.React", "child.WrongReceiver", "child.private", "child.Extra"} {
		if strings.Contains(shell, text) {
			t.Fatalf("ineligible connection %q offered", text)
		}
	}
	selectPort("to", "Display")
	shell = selectPort("from", "$input")
	if !strings.Contains(shell, "start.Input") || !strings.Contains(shell, "expects int") || strings.Contains(shell, "start.CountChanged") || a.controlValues[id("to")] != "Display" {
		t.Fatal("incompatible destination was hidden or overwritten")
	}
	if err := a.applyDrafts(); err == nil || !strings.Contains(err.Error(), "expects int") || !a.hasDrafts() || len(w.Scene().Spec.Connections) != 0 {
		t.Fatalf("mismatched draft was committed or lost: %v", err)
	}
	a.handleEvent(htmlui.Event{Kind: htmlui.EventClick, ID: "connection-mode"})
	shell = workspaceShellTest(t, a)
	if !strings.Contains(shell, "Choose ports") || a.controlValues[id("from")] != "$input" || a.controlValues[id("to")] != "Display" {
		t.Fatal("switching to manual entry lost values")
	}
	selectPort("to", "child.DoesNotExist")
	if err := a.applyDrafts(); err == nil || !strings.Contains(err.Error(), "child.DoesNotExist") {
		t.Fatalf("unknown method accepted: %v", err)
	}
	selectPort("to", "child.Input")
	a.handleEvent(htmlui.Event{Kind: htmlui.EventClick, ID: "connection-mode"})
	workspaceShellTest(t, a)
	if err := a.applyDrafts(); err != nil {
		t.Fatal(err)
	}
	if got := w.Scene().Spec.Connections; !slices.Equal(got, []compiler.ConnectionSpec{{From: "$input", To: "child.Input"}}) {
		t.Fatalf("unexpected saved connection: %+v", got)
	}
	if err := w.Undo(); err != nil || len(w.Scene().Spec.Connections) != 0 {
		t.Fatalf("undo failed: %v", err)
	}
}

func TestWorkspaceConnectionPickerRefreshesSourcesAndInstances(t *testing.T) {
	a := workspacePortFixture(t)
	w := a.Document
	workspaceShellTest(t, a)
	ports := w.ports
	moduleBuildFile(t, w.ProjectDir, "button/mod.go", "package button\ntype Mod struct {")
	shell := workspaceShellTest(t, a)
	if ports != w.ports || !strings.Contains(shell, "start.Pressed") {
		t.Fatal("inspector reread Go sources without refresh")
	}
	if n := testing.AllocsPerRun(100, func() { _ = w.scenePorts() }); n != 0 {
		t.Fatalf("cached port lookup allocated %v times", n)
	}
	a.handleEvent(htmlui.Event{Kind: htmlui.EventClick, ID: "refresh-ports"})
	shell = workspaceShellTest(t, a)
	if !strings.Contains(shell, "Cannot read Go ports") || !strings.Contains(shell, "instance.Method") || !a.hasDrafts() {
		t.Fatal("incomplete Go files prevented manual repair")
	}
	moduleBuildFile(t, w.ProjectDir, "button/mod.go", strings.Replace(workspaceButtonPorts, "Pressed m.Out", "Clicked m.Out", 1))
	if err := w.Refresh(); err != nil {
		t.Fatal(err)
	}
	shell = workspaceShellTest(t, a)
	if !strings.Contains(shell, "start.Clicked") || strings.Contains(shell, "start.Pressed") {
		t.Fatal("refresh kept stale port names")
	}
	ports = w.ports
	if err := w.EditInstance("start", "Rename", func(m *compiler.ModInstanceSpec) error { m.ID = "first"; return nil }); err != nil {
		t.Fatal(err)
	}
	if p := w.scenePorts(); p != ports || p.outputs["start.Clicked"].payload != "" || p.outputs["first.Clicked"].payload == "" {
		t.Fatal("rename failed to reuse Go sources and rebuild endpoint names")
	}
	if err := w.Undo(); err != nil || w.scenePorts().outputs["start.Clicked"].payload == "" {
		t.Fatalf("undo failed to restore choices: %v", err)
	}
}

func TestWorkspaceConnectionPickerSharesOptionsAcrossRows(t *testing.T) {
	a := workspacePortFixture(t)
	w := a.Document
	target := sceneDocumentID(w.Active)
	edit := func(index, from, to string) {
		t.Helper()
		for _, pair := range [][2]string{{"from", from}, {"to", to}} {
			id := workspaceFieldID(target, "/connections/"+index+"/"+pair[0], "")
			a.handleEvent(htmlui.Event{Kind: htmlui.EventChange, ID: id, Value: pair[1]})
			workspaceShellTest(t, a)
		}
	}
	click := func(id string) string {
		t.Helper()
		a.handleEvent(htmlui.Event{Kind: htmlui.EventClick, ID: id})
		return workspaceShellTest(t, a)
	}
	workspaceShellTest(t, a)
	edit("0", "$input", "start.Input")
	click("add:connection")
	edit("1", "start.Pressed", "again.React")
	click("add:connection")
	edit("2", "start.Changed", "Display")
	shell := click("edit-connection:0")
	if strings.Count(shell, `value="child.Pressed"`) != 1 || !strings.Contains(shell, "start.Pressed → again.React") || !strings.Contains(shell, "start.Changed → Display") {
		t.Fatal("connections duplicated options or dropped inactive drafts")
	}
	edit("0", "$input", "child.Input")
	click("edit-connection:2")
	shell = click("remove:" + url.PathEscape(string(target)) + "|/connections/1")
	if a.activeConnection != 1 || !strings.Contains(shell, "State · int") {
		t.Fatal("deletion moved the selection to a different connection")
	}
	if err := a.applyDrafts(); err != nil {
		t.Fatal(err)
	}
	want := []compiler.ConnectionSpec{{From: "$input", To: "child.Input"}, {From: "start.Changed", To: "Display"}}
	if !slices.Equal(w.Scene().Spec.Connections, want) {
		t.Fatalf("multi-row draft saved incorrectly: %+v", w.Scene().Spec.Connections)
	}
	if err := w.Undo(); err != nil || len(w.Scene().Spec.Connections) != 0 {
		t.Fatalf("draft committed as more than one edit: %v", err)
	}
}
