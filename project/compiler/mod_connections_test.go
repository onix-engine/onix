package compiler

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/project"
)

func connectionProject(links string) fstest.MapFS {
	return fstest.MapFS{
		"resources/project.json": {Data: []byte(`{"entry":"main.json"}`)},
		"resources/scenes/main.json": {Data: []byte(`{"behavior":"Main","modules":[
			{"id":"parent","mod":"logic","children":[{"id":"child","mod":"logic"}]},
			{"id":"empty","mod":"empty"}],"connections":[` + links + `]}`)},
		"main.go":      {},
		"logic/mod.go": {},
		"logic/mod.json": {Data: []byte(`{"behavior":"Mod","slots":{"data":{"type":"int"},"image":{"type":"visual","placement":{"position":[6,9]}}},
			"components":{"animation":{"clip":{"duration":1,"sampleRate":60,"floatTracks":[{"binding":{"path":"image","target":"transform.position.x"},"keyframes":[{"time":0,"value":0},{"time":1,"value":10}]}]}}}}`)},
		"empty/mod.json": {Data: []byte("{}")},
	}
}

func TestCompiledConnectionsAndMountsRoundTrip(t *testing.T) {
	source := connectionProject(`{"from":"$input","to":"parent.Input"},{"from":"Start","to":"child.Begin"},
		{"from":"child.Move","to":"parent.UpdatePosition"},{"from":"child.Move","to":"OnMove"}`)
	compiled, err := CompileProject(source, ".")
	if err != nil {
		t.Fatal(err)
	}
	want := []project.CompiledConnection{
		{Output: project.InputSource, Input: "Input", Source: -1, Target: 0},
		{Output: "Start", Input: "Begin", Source: -1, Target: 1},
		{Output: "Move", Input: "UpdatePosition", Source: 1, Target: 0},
		{Output: "Move", Input: "OnMove", Source: 1, Target: -1},
	}
	if !reflect.DeepEqual(compiled.Scenes[0].Connections, want) {
		t.Fatalf("wrong instance indices or connection order: %+v", compiled.Scenes[0].Connections)
	}
	mod := &compiled.Mods[compiled.Scenes[0].Instances[0].Mod]
	if len(mod.Mounts) != 1 || mod.Mounts[0].Slot != 1 || mod.Mounts[0].Placement.Position != [3]float32{6, 9} {
		t.Fatalf("wrong mounts: %+v", mod.Mounts)
	}
	data, err := project.MarshalCompiledProject(compiled)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := project.ReadCompiledProject(fstest.MapFS{project.CompiledProjectFile: {Data: data}})
	if err != nil || !reflect.DeepEqual(compiled, decoded) {
		t.Fatalf("connection or mount metadata changed during packaging: %v", err)
	}
}

func TestConnectionDiagnostics(t *testing.T) {
	for _, test := range []struct{ link, want string }{
		{`{"from":"bad.Out","to":"child.In"}`, `connections[0].from: unknown instance "bad"`},
		{`{"from":"parent.Out","to":"bad.In"}`, `connections[0].to: unknown instance "bad"`},
		{`{"from":"empty.Out","to":"child.In"}`, `"empty.Out" requires a behavior`},
		{`{"from":"parent.Out","to":"empty.In"}`, `"empty.In" requires a behavior`},
		{`{"from":"parent.hidden","to":"child.In"}`, "connections[0].from: expected an exported Go name"},
		{`{"from":"parent.Out","to":"child.In.X"}`, "connections[0].to: expected an exported Go name"},
		{`{"from":"parent.Out","to":"$input"}`, "connections[0].to: expected an exported Go name"},
		{`{"from":"$input","to":"Input"},{"from":"$input","to":"Input"}`, "connections[1]: duplicate connection"},
		{`{"from":"$input"}`, "connections[0].to: expected an exported Go name"},
	} {
		if _, err := CompileProject(connectionProject(test.link), "."); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("link %s: expected %q, got %v", test.link, test.want, err)
		}
	}
	source := connectionProject("")
	source["resources/scenes/main.json"].Data = []byte(`{"modules":[],"connections":[{"from":"$input","to":"Input"}]}`)
	if _, err := CompileProject(source, "."); err == nil || !strings.Contains(err.Error(), `"Input" requires a behavior`) {
		t.Fatalf("scene receiver without behavior: %v", err)
	}
}
