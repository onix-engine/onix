package compiler

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/project"
)

func TestModuleSystemDiscoversSceneDirectoryWithoutRegistration(t *testing.T) {
	source := fstest.MapFS{
		"resources/project.json":            {Data: []byte(`{"entry":"main.json"}`)},
		"resources/scenes/main.json":        {Data: []byte(`{"modules":[]}`)},
		"resources/scenes/game.json":        {Data: []byte(`{"modules":[{"id":"box","mod":"box","children":[{"id":"child","mod":"box"}]}]}`)},
		"resources/scenes/readme.txt":       {Data: []byte("not a scene")},
		"resources/scenes/assets/data.json": {Data: []byte(`{"not":"a scene"}`)},
		"box/mod.json":                      {Data: []byte(`{}`)},
		"ignored.json":                      {Data: []byte(`{"not":"a scene"}`)},
	}
	compiled, err := CompileProject(source, ".")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(compiled.Spec.Scenes, []project.SceneID{"game.json", "main.json"}) || compiled.Entry != 1 || len(compiled.Scenes[0].Instances) != 2 {
		t.Fatalf("directory scenes were not discovered: %+v", compiled)
	}
	source["resources/scenes/new.json"] = &fstest.MapFile{Data: []byte(`{"modules":null}`)}
	if _, err := CompileProject(source, "."); err == nil || !strings.Contains(err.Error(), "new.json") {
		t.Fatalf("unregistered invalid scene was ignored: %v", err)
	}
}

func TestModuleSystemRejectsSceneOutsideSceneDirectory(t *testing.T) {
	source := fstest.MapFS{
		"resources/project.json": {Data: []byte(`{"entry":"main.json","scenes":["main.json"]}`)},
		"main.json":              {Data: []byte(`{"modules":[]}`)},
	}
	if _, err := CompileProject(source, "."); err == nil || !strings.Contains(err.Error(), project.SceneDirectory) {
		t.Fatalf("root scene was accepted: %v", err)
	}
}

func TestSceneOrderAndExitPolicy(t *testing.T) {
	source := fstest.MapFS{
		"resources/project.json":  {Data: []byte(`{"entry":"b.json","scenes":["z.json"]}`)},
		"resources/scenes/a.json": {Data: []byte(`{"modules":[],"exitPolicy":"retain"}`)},
		"resources/scenes/b.json": {Data: []byte(`{"modules":[],"exitPolicy":"destroy"}`)},
		"resources/scenes/z.json": {Data: []byte(`{"modules":[]}`)},
	}
	compiled, err := CompileProject(source, ".")
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Entry != 2 || !slices.Equal(compiled.Spec.Scenes, []project.SceneID{"z.json", "a.json", "b.json"}) || compiled.Scenes[0].ExitPolicy != project.SceneExitDestroy || compiled.Scenes[1].ExitPolicy != project.SceneExitRetain || compiled.Scenes[2].ExitPolicy != project.SceneExitDestroy {
		t.Fatal("unexpected order or exit policy", compiled.Scenes)
	}
	if err := ValidateProjectSpec(compiled.Spec); err != nil {
		t.Fatal(err)
	}
	for _, policy := range []string{"", "automatic", "keep"} {
		source["resources/scenes/z.json"].Data = []byte(`{"modules":[],"exitPolicy":"` + policy + `"}`)
		if _, err := CompileProject(source, "."); err == nil || !strings.Contains(err.Error(), "exitPolicy") {
			t.Fatalf("invalid policy %q: %v", policy, err)
		}
	}
	delete(source, "resources/scenes/z.json")
	if _, err := CompileProject(source, "."); err == nil || !strings.Contains(err.Error(), "z.json") {
		t.Fatal("missing ordered scene", err)
	}
}
