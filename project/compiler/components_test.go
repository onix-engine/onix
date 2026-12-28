package compiler

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

func TestModuleIndependentTrailAndMaterialCompileAndInstantiate(t *testing.T) {
	source := fstest.MapFS{
		"resources/project.json":     {Data: []byte(`{"entry":"main.json"}`)},
		"resources/scenes/main.json": {Data: []byte(`{"modules":[{"id":"effect","mod":"effect"}]}`)},
		"effect/mod.json":            {Data: []byte(`{"components":{"trail":{"lifetime":0.8,"maxSamples":12},"material":{"custom":[[0.5,0,0,0],[0,0,0,0],[0,0,0,0],[0,0,0,0]]}}}`)},
	}
	compiled, err := CompileProject(source, ".")
	if err != nil {
		t.Fatal(err)
	}
	features := compiled.Systems
	if !slices.Contains(features, project.FeatureSpriteTrails2D) || !slices.Contains(features, project.FeatureRender2D) {
		t.Fatalf("independent components did not select required systems: %v", features)
	}
	components := compiled.Mods[compiled.Scenes[0].Instances[0].Mod].Components
	resources, err := project.OpenModResources(source, &compiled.Mods[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resources.Dispose() })
	first, err := resources.ModContent(components)
	if err != nil {
		t.Fatal(err)
	}
	trail, ok := first.Value[scene.SpriteTrail2D]()
	if !ok || trail.Lifetime != .8 || trail.MaxSamples != 12 {
		t.Fatal("Trail did not instantiate independently of Sprite")
	}
	material, ok := first.Value[scene.MeshMaterial2D[project.ModMaterial2D]]()
	if !ok || material.Material == nil || material.Material.Custom[0][0] != .5 {
		t.Fatal("default Material did not instantiate independently of Sprite")
	}
	second, err := resources.ModContent(components)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := second.Value[scene.MeshMaterial2D[project.ModMaterial2D]]()
	material.Material.Custom[0][0] = .75
	if other.Material == material.Material || other.Material.Custom[0][0] != .5 {
		t.Fatal("material uniforms are shared between instances")
	}
}

func TestModuleIndependentComponentValidation(t *testing.T) {
	compiler := modCompiler{}
	compiled := project.CompiledMod{ID: "effect", Space: project.CoordinateSpaceUI}
	for _, test := range []struct {
		name       string
		want       string
		components project.ModComponents
	}{
		{name: "negative trail lifetime", components: project.ModComponents{Trail: &project.SpriteTrailSpec{Lifetime: -1}}, want: "lifetime must be non-negative"},
		{name: "invalid trail alpha", components: project.ModComponents{Trail: &project.SpriteTrailSpec{AlphaStart: 2}}, want: "alphaStart must be between"},
		{name: "empty shader source", components: project.ModComponents{Shader: &project.ShaderComponentSpec{WGSLFragment: " "}}, want: "WGSL source path cannot be blank"},
		{name: "non-finite uniforms", components: project.ModComponents{Material: &project.ModMaterial2DSpec{Custom: [4][4]float32{{float32(math.NaN())}}}}, want: "material.custom must be finite"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := compiler.validateContent(&compiled, &modValidation{}, "", compiled.Space, test.components)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("want %q, got %v", test.want, err)
			}
		})
	}
}
func TestModuleShaderAuthoringRequiresElementComponents(t *testing.T) {
	tests := []struct{ name, mod, want string }{
		{"module registry", `{"shaders":{}}`, `unknown field "shaders"`},
		{"module root", `{"components":{"shader":{}}}`, "shader must be attached to an element"},
		{"material reference", `{"elements":[{"id":"effect","components":{"material":{"shader":"effect"}}}]}`, `unknown field "shader"`},
		{"foreign path", `{"elements":[{"id":"effect","components":{"shader":{"wgslFragment":"../foreign.wgsl"}}}]}`, "must stay within module"},
		{"missing source", `{"elements":[{"id":"effect","components":{"shader":{"wgslFragment":"missing.wgsl"}}}]}`, "missing.wgsl"},
		{"empty component", `{"elements":[{"id":"effect","components":{"shader":{}}}]}`, ""},
	}
	for _, field := range []string{"vulkanVertex", "vulkanFragment", "metal", "webGL2Vertex", "webGL2Fragment", "webGPUVertex", "webGPUFragment", "webGL2Generated", "compiled", "Compiled"} {
		tests = append(tests, struct{ name, mod, want string }{field,
			`{"elements":[{"id":"effect","components":{"shader":{"` + field + `":"generated"}}}]}`,
			`unknown field "` + field + `"`})
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := fstest.MapFS{
				"resources/project.json":     {Data: []byte(`{"entry":"main.json"}`)},
				"resources/scenes/main.json": {Data: []byte(`{"modules":[{"id":"effect","mod":"effect"}]}`)},
				"effect/mod.json":            {Data: []byte(test.mod)},
			}
			_, err := CompileProject(source, ".")
			if test.want == "" {
				if err != nil {
					t.Fatal("adding an unconfigured shader component failed", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("want %q, got %v", test.want, err)
			}
		})
	}
}
func TestBuildInputsCollectUniquePrivateAssetsDuringValidation(t *testing.T) {
	const model = `"model":{"id":"body","path":"shape.glb"}`
	const rigby2d = `"rigby2d":{"source":{"id":"rig","skeleton":"rig.json","atlas":"rig.atlas","texture":"rig.png"}}`
	source := fstest.MapFS{
		"resources/project.json":     {Data: []byte(`{"entry":"main.json"}`)},
		"resources/scenes/main.json": {Data: []byte(`{"modules":[{"id":"actor","mod":"actor"}]}`)},
		"actor/mod.json":             {Data: []byte(`{"space":"world","components":{` + model + `},"elements":[{"id":"body_copy","components":{` + model + `}},{"id":"a","components":{` + rigby2d + `}},{"id":"b","components":{` + rigby2d + `}}]}`)},
		"actor/shape.glb":            {}, "actor/rig.json": {}, "actor/rig.atlas": {}, "actor/rig.png": {},
		"draft/mod.json":  {Data: []byte(`{"space":"world","components":{` + model + `}}`)},
		"draft/shape.glb": {},
	}
	build, err := CompileBuildInputs(source, ".")
	if err != nil {
		t.Fatal(err)
	}
	inputs := build.PackageInputs().Assets
	if len(inputs) != 1 || len(inputs["actor"].Models) != 1 || len(inputs["actor"].Rigs) != 1 {
		t.Fatal("duplicate or unused assets reached preprocessing", inputs)
	}
	for _, test := range []struct{ key, original, replacement string }{
		{"model", "shape.glb", "other.glb"},
		{"rigby2d", "rig.png", "other.png"},
	} {
		copySource := source["actor/mod.json"].Data
		source["actor/mod.json"].Data = bytes.Replace(copySource, []byte(test.original), []byte(test.replacement), 1)
		source["actor/"+test.replacement] = &fstest.MapFile{}
		if _, err := CompileBuildInputs(source, "."); err == nil || !strings.Contains(err.Error(), "conflicting private "+test.key) {
			t.Fatal("missing conflict", err)
		}
		source["actor/mod.json"].Data = copySource
	}
}
