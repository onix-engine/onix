package editor

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const portScene = `{"behavior":"MainScene","modules":[{"id":"a","mod":"a"},{"id":"b","mod":"b"}],"connections":[
	{"from":"$input","to":"a.Input"},
	{"from":"a.Ready","to":"b.Label"},
	{"from":"a.Point","to":"b.Move"},
	{"from":"a.Bytes","to":"Read"},
	{"from":"Again","to":"b.Label"}]}`

const portReceiver = `package b
import (
	game "example.com/game/contracts"
	m "github.com/onix-engine/onix/module"
)
type Mod struct{}
func (*Mod) Label(c *m.Context, value game.Label) error { return c.Set(c.Root(), value) }
func (*Mod) Move(c *m.Context, point [2]float32) error { return c.Set(c.Root(), point) }
`

func portModuleFixture(t *testing.T) string {
	t.Helper()
	directory := moduleBuildFixture(t)
	moduleBuildFile(t, directory, "resources/scenes/main.json", portScene)
	moduleBuildFile(t, directory, "scene.go", `package main
import (
	"example.com/game/contracts"
	"github.com/onix-engine/onix/module"
)
type MainScene struct { Again module.Out[contracts.Label] }
func (*MainScene) Read(*module.Context, []uint8) error { return nil }
`)
	moduleBuildFile(t, directory, "a/mod.json", `{"space":"none","behavior":"Mod"}`)
	moduleBuildFile(t, directory, "a/mod.go", `package a
import (
	m "github.com/onix-engine/onix/module"
	"example.com/game/contracts"
)
type Mod struct {
	Ready, Unused m.Out[contracts.Label]
	Point m.State[[2]float32]
	Bytes m.Out[[]byte]
	internal m.Out[int]
}
func (s *Mod) Install(c *m.Context) error {
	if c.Content() != nil { return m.ErrInvalid }
	return s.Point.Set([2]float32{1, 2})
}
func (s *Mod) Input(_ *m.Context, _ m.Input) error {
	if err := s.Point.Set([2]float32{3, 4}); err != nil { return err }
	return s.Ready.Emit(contracts.Label{Text:"ready"})
}
`)
	moduleBuildFile(t, directory, "b/mod.go", portReceiver)
	return directory
}

func readPortGeneration(t *testing.T, directory, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, path))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestModulePortsGenerateDeterministicBindings(t *testing.T) {
	dir := portModuleFixture(t)
	if _, err := GenerateModuleProject(dir); err != nil {
		t.Fatal(err)
	}
	source := readPortGeneration(t, dir, "onix_generated.go")
	for _, want := range []string{
		`p.Out("Ready", &m.Ready)`, `p.State("Point", &m.Point)`, `p.Out("Bytes", &m.Bytes)`,
		`p.Out("Unused", &m.Unused)`, `p.Out("Again", &m.Again)`, `p.In("Read", m.Read)`,
		`p.In("Input", m.Input)`, `p.In("Label", m.Label)`, `p.In("Move", m.Move)`,
	} {
		if bytes.Count(source, []byte(want)) != 1 {
			t.Errorf("expected one binding for %s in %s", want, source)
		}
	}
	if bytes.Contains(source, []byte("m.internal")) {
		t.Fatal("private output was bound")
	}
	if _, err := GenerateModuleProject(dir); err != nil || !bytes.Equal(source, readPortGeneration(t, dir, "onix_generated.go")) {
		t.Fatalf("unstable registry: %v", err)
	}
}

func TestModulePortErrorsPreserveGeneratedFiles(t *testing.T) {
	dir := portModuleFixture(t)
	if _, err := GenerateModuleProject(dir); err != nil {
		t.Fatal(err)
	}
	registry := readPortGeneration(t, dir, "onix_generated.go")
	contracts := readPortGeneration(t, dir, "contracts/onix_generated.go")
	for _, test := range []struct{ name, scene, receiver, want string }{
		{"missing output", strings.Replace(portScene, "a.Ready", "a.Missing", 1), portReceiver, "connections[1].from: Mod.Missing"},
		{"missing receiver", strings.Replace(portScene, "b.Label", "b.Missing", 1), portReceiver, "connections[1].to: missing method Mod.Missing"},
		{"wrong payload", portScene, strings.Replace(portReceiver, "game.Label", "string", 1), "connections[1].to: b/mod.go: expected"},
		{"wrong builtin input", strings.Replace(portScene, "a.Input", "b.Move", 1), portReceiver, "connections[0].to: b/mod.go: expected"},
		{"value receiver", portScene, strings.Replace(portReceiver, "(*Mod) Move", "(Mod) Move", 1), "connections[2].to: b/mod.go: expected"},
		{"extra argument", portScene, strings.Replace(portReceiver, "game.Label)", "game.Label, extra bool)", 1), "connections[1].to: b/mod.go: expected"},
		{"invalid return", portScene, strings.Replace(portReceiver, "error { return c.Set(c.Root(), value) }", "bool { return true }", 1), "connections[1].to: b/mod.go: expected"},
	} {
		t.Run(test.name, func(t *testing.T) {
			moduleBuildFile(t, dir, "resources/scenes/main.json", test.scene)
			moduleBuildFile(t, dir, "b/mod.go", test.receiver)
			if _, err := GenerateModuleProject(dir); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("want %q, got %v", test.want, err)
			}
			if !bytes.Equal(registry, readPortGeneration(t, dir, "onix_generated.go")) || !bytes.Equal(contracts, readPortGeneration(t, dir, "contracts/onix_generated.go")) {
				t.Fatal("invalid connections replaced generated sources")
			}
		})
	}
}

// Exercise the generated callbacks with the packaged schema and no source loader.
func TestModulePortsPackagedRelease(t *testing.T) {
	dir := portModuleFixture(t)
	moduleBuildFile(t, dir, "main_test.go", `package main
import (
	"testing"
	"example.com/game/contracts"
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)
func TestPorts(t *testing.T) {
	must := func(err error) { t.Helper(); if err != nil { t.Fatal(err) } }
	compiled, source, err := project.OpenModuleProject()
	must(err)
	reg, err := OnixRegistry()
	must(err)
	w := ecs.NewWorld()
	r, err := module.New[OnixContentProfile](w, compiled, reg, OnixModuleOptions(source))
	must(err)
	defer r.Close()
	_, err = r.Manager().StartEntry()
	must(err)
	var target ecs.Entity
	for e, point := range w.Query[[2]float32]().All {
		if point.Get() != [2]float32{1,2} || target != 0 { t.Fatal("invalid initial state") }
		target = e
	}
	if target == 0 || w.EntityCount() != 4 { t.Fatal("missing visual instance or unexpected logic entities") }
	must(r.HandleInput(scene.InputEvent{Kind: scene.InputEventKeyDown}))
	point, _ := w.Get[[2]float32](target)
	if point != [2]float32{3,4} || w.Has[contracts.Label](target) || r.Queued() != 1 {
		t.Fatal("input must commit the state and defer the event")
	}
	must(r.Dispatch())
	label, ok := w.Get[contracts.Label](target)
	if !ok || label.Text != "ready" || r.NeedsTick() { t.Fatal("queued event was not delivered exactly once") }
}
`)
	build, err := PrepareDevelopmentBuild(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer build.Cleanup()
	cmd := exec.Command("go", "test", "-p", "2", "-mod=mod", "-tags", "onix_release,onix_no_project_source", "-overlay", build.OverlayPath, "-count=1", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "ONIX_RESOURCE_DIR="+build.ResourceDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("packaged typed ports failed: %v\n%s", err, output)
	}
}

func TestModulePortsResolvePayloadAliases(t *testing.T) {
	dir := portModuleFixture(t)
	moduleBuildFile(t, dir, "contracts/events.go", `package contracts
type Caption = Label
type Position = [2]float32
`)
	moduleBuildFile(t, dir, "a/zzz_types.go", `package a
import (
	protocol "example.com/game/contracts"
	"github.com/onix-engine/onix/module"
)
type Text = protocol.Caption
type ReadyEvent = module.Out[Text]
type Bytes = []byte
`)
	mod := string(readPortGeneration(t, dir, "a/mod.go"))
	mod = strings.Replace(mod, "Ready, Unused m.Out[contracts.Label]", "Ready, Unused ReadyEvent", 1)
	mod = strings.Replace(mod, "Bytes m.Out[[]byte]", "Bytes m.Out[Bytes]", 1)
	moduleBuildFile(t, dir, "a/mod.go", mod)
	moduleBuildFile(t, dir, "b/mod.go", strings.Replace(portReceiver, "[2]float32", "game.Position", 1))
	if _, err := GenerateModuleProject(dir); err != nil {
		t.Fatal(err)
	}
	for _, test := range []string{`p.Out("Ready", &m.Ready)`, `if p.HasInput("Move")`} {
		if !bytes.Contains(readPortGeneration(t, dir, "onix_generated.go"), []byte(test)) {
			t.Fatalf("generated source lacks %q", test)
		}
	}
	// A new defined type is distinct, even if its representation is identical.
	moduleBuildFile(t, dir, "contracts/events.go", `package contracts
type Caption Label
type Position = [2]float32
`)
	if _, err := CheckModuleProject(dir); err == nil || !strings.Contains(err.Error(), "connections[1].to") {
		t.Fatalf("wanted a distinct payload type error, got %v", err)
	}
}

func TestModulePortsUseDeclaredPackageNameForLocalImports(t *testing.T) {
	dir := portModuleFixture(t)
	moduleBuildFile(t, dir, "protocol/v2/events.go", `package events
import "example.com/game/contracts"
type Caption = contracts.Label
type Snapshot struct { Status, Previous contracts.Label }
`)
	mod := string(readPortGeneration(t, dir, "a/mod.go"))
	mod = strings.Replace(mod, "import (", "import (\n\"example.com/game/protocol/v2\"", 1)
	mod = strings.Replace(mod, "Ready, Unused m.Out[contracts.Label]", "Ready, Unused m.Out[events.Caption]\nProgress m.State[events.Snapshot]", 1)
	moduleBuildFile(t, dir, "a/mod.go", mod)
	if _, err := CheckModuleProject(dir); err != nil {
		t.Fatal(err)
	}
	moduleBuildFile(t, dir, "protocol/v2/events.go", `package events
import "example.com/game/contracts"
type Caption = contracts.Label
type Snapshot struct { Status, Previous contracts.Label; Failure error }
`)
	if _, err := CheckModuleProject(dir); err == nil || !strings.Contains(err.Error(), "Mod.Progress") || !strings.Contains(err.Error(), "contains an interface") {
		t.Fatalf("expected a nested state diagnostic after editing the package, got %v", err)
	}
}

func TestModulePortsRejectInvalidSnapshotsDuringCheck(t *testing.T) {
	dir := portModuleFixture(t)
	if _, err := GenerateModuleProject(dir); err != nil {
		t.Fatal(err)
	}
	previous := readPortGeneration(t, dir, "onix_generated.go")
	mod := string(readPortGeneration(t, dir, "a/mod.go"))
	moduleBuildFile(t, dir, "contracts/state.go", `package contracts
import "github.com/onix-engine/onix/module"
type Progress struct { Values [2]Detail }
type Detail struct { Err error }
type Lease = module.RenderOutputHandle
type LeaseHolder struct { Output Lease }
type Linked struct { Next *Linked; Count int }
`)
	for _, value := range []string{"[]int", "map[string]string", "any", "interface{}", "error", "m.RenderOutputHandle", "m.TextRenderResult", "contracts.LeaseHolder", "contracts.Progress", "[4]any", "struct{ Callback func() }"} {
		t.Run(value, func(t *testing.T) {
			moduleBuildFile(t, dir, "a/mod.go", strings.Replace(mod, "Point m.State", "UnusedState m.State["+value+"]\nPoint m.State", 1))
			if _, err := CheckModuleProject(dir); err == nil || !strings.Contains(err.Error(), "a/mod.go: Mod.UnusedState") || !strings.Contains(err.Error(), "module.State") {
				t.Fatalf("expected a snapshot diagnostic for %s, got %v", value, err)
			}
			if !bytes.Equal(previous, readPortGeneration(t, dir, "onix_generated.go")) {
				t.Fatal("check changed the registry")
			}
		})
	}
	moduleBuildFile(t, dir, "a/mod.go", strings.Replace(mod, "Point m.State", "List m.State[contracts.Linked]\nPoint m.State", 1))
	if _, err := CheckModuleProject(dir); err != nil {
		t.Fatal(err)
	}
}
