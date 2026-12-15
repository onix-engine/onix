package project

import (
	"math"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/graphics"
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
	if !slices.Contains(features, FeatureSpriteTrails2D) || !slices.Contains(features, FeatureRender2D) {
		t.Fatalf("independent components did not select required systems: %v", features)
	}
	components := compiled.Mods[compiled.Scenes[0].Instances[0].Mod].Components
	resources := newResources()
	first, err := resources.ModContent(components)
	if err != nil {
		t.Fatal(err)
	}
	trail, ok := first.Value[scene.SpriteTrail2D]()
	if !ok || trail.Lifetime != .8 || trail.MaxSamples != 12 {
		t.Fatal("Trail did not instantiate independently of Sprite")
	}
	material, ok := first.Value[scene.MeshMaterial2D[ModMaterial2D]]()
	if !ok || material.Material == nil || material.Material.Custom[0][0] != .5 {
		t.Fatal("default Material did not instantiate independently of Sprite")
	}
	second, err := resources.ModContent(components)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := second.Value[scene.MeshMaterial2D[ModMaterial2D]]()
	material.Material.Custom[0][0] = .75
	if other.Material == material.Material || other.Material.Custom[0][0] != .5 {
		t.Fatal("material uniforms are shared between instances")
	}
}

func TestModuleShaderComponentAppliesToSprite(t *testing.T) {
	resources := newResources()
	resources.source = fstest.MapFS{"effect.frag": {Data: []byte("fragment")}}
	t.Cleanup(func() { _ = resources.Dispose() })
	components := ModComponents{
		Size: []float32{80, 40}, Sprite: &ModSpriteSpec{Texture: &TextureSpec{Color: "#123456"}},
		Trail:  &SpriteTrailSpec{MaxSamples: 16},
		Shader: &ShaderComponentSpec{Compiled: testCompiledFragment("effect.frag"), Custom: [4][4]float32{{.5}}},
	}
	bundle, err := resources.ModContent(components)
	if err != nil {
		t.Fatal(err)
	}
	sprite, ok := bundle.Value[scene.Sprite2D]()
	if !ok || sprite.Texture == nil || sprite.Width != 80 || sprite.Height != 40 {
		t.Fatal("shader component did not prepare the solid sprite for shader rendering")
	}
	shader, _ := bundle.Value[scene.Shader[graphics.Material2DShader]]()
	if shader.Program == nil || shader.Custom[0][0] != .5 {
		t.Fatal("shader program or uniforms were lost")
	}
	if _, ok := bundle.Value[scene.SpriteTrail2D](); !ok {
		t.Fatal("Trail was lost when Shader was present")
	}
}

func TestModuleIndependentComponentValidation(t *testing.T) {
	compiler := modCompiler{}
	compiled := CompiledMod{ID: "effect", Space: CoordinateSpaceUI}
	for _, test := range []struct {
		name       string
		want       string
		components ModComponents
	}{
		{name: "negative trail lifetime", components: ModComponents{Trail: &SpriteTrailSpec{Lifetime: -1}}, want: "lifetime must be non-negative"},
		{name: "invalid trail alpha", components: ModComponents{Trail: &SpriteTrailSpec{AlphaStart: 2}}, want: "alphaStart must be between"},
		{name: "empty shader source", components: ModComponents{Shader: &ShaderComponentSpec{WGSLFragment: " "}}, want: "WGSL source path cannot be blank"},
		{name: "non-finite uniforms", components: ModComponents{Material: &ModMaterial2DSpec{Custom: [4][4]float32{{float32(math.NaN())}}}}, want: "material.custom must be finite"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := compiler.validateContent(&compiled, &modValidation{}, "", compiled.Space, test.components)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("want %q, got %v", test.want, err)
			}
		})
	}
}
