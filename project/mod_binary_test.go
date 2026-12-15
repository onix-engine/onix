package project

import (
	"bytes"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/internal/typedbin"
)

func TestCompiledProjectMapDecoders(t *testing.T) {
	compiled := CompiledProject{
		Spec:   ProjectSpec{Entry: "main", Types: map[ValueType]ValueSchema{"stats": {Fields: map[string]ValueType{"score": IntValue}}}},
		Scenes: []CompiledScene{{ID: "main"}},
	}
	data, err := typedbin.Marshal(compiled)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadCompiledProject(fstest.MapFS{CompiledProjectFile: {Data: data}})
	if err != nil || !reflect.DeepEqual(got, &compiled) {
		t.Fatalf("read module maps: %+v, %v", got, err)
	}
}

func TestCompiledProjectRoundTripAndRejectsInvalidData(t *testing.T) {
	source := fstest.MapFS{
		"resources/project.json":     {Data: []byte(`{"entry":"main.json","scenes":["main.json"]}`)},
		"resources/scenes/main.json": {Data: []byte(`{"modules":[{"id":"first","mod":"empty"},{"id":"second","mod":"empty"}]}`)},
		"empty/mod.json":             {Data: []byte(`{"slots":{"value":{"type":"number","default":12}},"elements":[{"id":"child","components":{"size":[10,10]}}]}`)},
	}
	compiled, err := CompileProject(source, ".")
	if err != nil {
		t.Fatal(err)
	}
	data, err := MarshalCompiledProject(compiled)
	if err != nil {
		t.Fatal(err)
	}
	if !typedbin.IsEncoded(data) {
		t.Fatal("expected a typed project binary")
	}
	decoded, err := ReadCompiledProject(fstest.MapFS{CompiledProjectFile: {Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(compiled, decoded) {
		t.Fatal("compiled project changed")
	}
	for _, bad := range [][]byte{data[:8], append(append([]byte(nil), data...), 1), []byte(`{"modules":[]}`)} {
		if _, err := ReadCompiledProject(fstest.MapFS{CompiledProjectFile: {Data: bad}}); err == nil {
			t.Fatal("invalid binary accepted")
		}
	}
	compiled.Entry = 4
	bad, err := MarshalCompiledProject(compiled)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCompiledProject(fstest.MapFS{CompiledProjectFile: {Data: bad}}); err == nil {
		t.Fatal("invalid entry index accepted")
	}
}

func TestPackageInputsRemapOnlyReachableDefinitions(t *testing.T) {
	source := moduleSystemSource()
	delete(source, "empty/mod.json")
	compile := func() (*BuildInputs, []byte) {
		t.Helper()
		build, err := CompileBuildInputs(source, ".")
		if err != nil {
			t.Fatal(err)
		}
		data, err := MarshalCompiledProject(build.PackageInputs().CompiledProject)
		if err != nil {
			t.Fatal(err)
		}
		return build, data
	}
	original, want := compile()
	source["aaa/mod.json"] = &fstest.MapFile{Data: []byte(`{"components":{"layout":{}}}`)}
	source["draft/mod.json"] = &fstest.MapFile{Data: []byte(`{}`)}
	build, got := compile()
	if !bytes.Equal(want, got) {
		t.Fatal("unused definitions changed published project bytes")
	}
	decoded, err := ReadCompiledProject(fstest.MapFS{CompiledProjectFile: {Data: got}})
	if err != nil || !reflect.DeepEqual(original.CompiledProject, decoded) {
		t.Fatal("scene, child or slot indices changed", err)
	}
	if len(build.Mods) != 4 || build.Scenes[0].Instances[0].Mod != 3 || build.Scenes[0].Instances[2].Mod != 1 {
		t.Fatal("packaging modified the authoring indices")
	}
	source["draft/mod.json"].Data = []byte(`{"elements":[{"id":""}]}`)
	if _, err := CompileBuildInputs(source, "."); err == nil {
		t.Fatal("invalid unused definition was ignored")
	}
}

func TestEmptySceneExcludesAllDrafts(t *testing.T) {
	source := fstest.MapFS{
		"resources/project.json":     {Data: []byte(`{"entry":"main.json"}`)},
		"resources/scenes/main.json": {Data: []byte(`{"modules":[]}`)},
	}
	encoded := func() []byte {
		t.Helper()
		build, err := CompileBuildInputs(source, ".")
		if err != nil {
			t.Fatal(err)
		}
		data, err := MarshalCompiledProject(build.PackageInputs().CompiledProject)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	empty := encoded()
	source["draft/mod.json"] = &fstest.MapFile{Data: []byte(`{}`)}
	if !bytes.Equal(empty, encoded()) {
		t.Fatal("draft changed compiled empty scene")
	}
}
