package project

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/scene"
)

func testCompiledFragment(path string) CompiledShader {
	target := ShaderTargetForBackend(render.CompiledBackend)
	if target == ShaderTargetMetal {
		return CompiledShader{Target: target, Vertex: path}
	}
	return CompiledShader{Target: target, Fragment: path}
}

func TestCompiledShaderRejectsDifferentBackendBeforeOpeningSources(t *testing.T) {
	target := ShaderTargetVulkan
	if target == ShaderTargetForBackend(render.CompiledBackend) {
		target = ShaderTargetWebGL2
	}
	shader := CompiledShader{Target: target, Vertex: "missing.vert"}
	if _, err := shader.load(fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("mismatched shader target returned %v", err)
	}
}

func TestModuleShaderProgramsAreSharedAndUniformsBelongToElements(t *testing.T) {
	const fragment = "resources/effect.frag"
	source := fstest.MapFS{
		"effect/" + fragment: {Data: []byte("generated fragment  ")},
	}
	compiled := testCompiledFragment(fragment)
	resources, err := OpenModResources(source, &CompiledMod{ID: "effect"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resources.Dispose() })
	world := ecs.NewWorld()
	var entities [2]ecs.Entity
	for i, uniform := range [2]float32{.25, .75} {
		bundle, err := resources.ModContent(ModComponents{
			Sprite: &ModSpriteSpec{Texture: &TextureSpec{Color: "#ffffff"}},
			Shader: &ShaderComponentSpec{
				Compiled: compiled,
				Custom:   [4][4]float32{{uniform}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		entities[i] = world.Spawn(bundle)
	}
	first := world.GetMut[scene.Shader[graphics.Material2DShader]](entities[0])
	second := world.GetRef[scene.Shader[graphics.Material2DShader]](entities[1])
	if first.Program == nil || first.Program != second.Program || first.Custom[0][0] != .25 || second.Custom[0][0] != .75 {
		t.Fatal("shader programs were not shared or element uniforms were lost")
	}
	if allocations := testing.AllocsPerRun(100, func() {
		world.GetMut[scene.Shader[graphics.Material2DShader]](entities[0]).Custom[0][0] += .01
	}); allocations != 0 {
		t.Fatalf("shader uniform updates allocated %g", allocations)
	}
	if second.Custom[0][0] != .75 {
		t.Fatal("updating one element changed the other element's uniforms")
	}
	model, err := resources.ModContent(ModComponents{
		Model: &ModelSpec{ID: "cube", Mesh: &MeshSpec{Primitive: "cube", Size: 1}},
		Shader: &ShaderComponentSpec{
			Compiled: compiled,
			Custom:   [4][4]float32{{.5}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	entity := world.Spawn(model)
	mesh := world.GetRef[scene.Shader[graphics.MeshShader]](entity)
	if mesh == nil || mesh.Program == nil || mesh.Custom[0][0] != .5 || world.Has[scene.Shader[graphics.Material2DShader]](entity) {
		t.Fatal("model did not receive its mesh shader and uniforms")
	}
	if stats := resources.modShaders.statistics(); stats.Misses != 1 || stats.Hits != 2 {
		t.Fatalf("sprite and model should share compiled shader sources, got %+v", stats)
	}
	if err := resources.Dispose(); err != nil {
		t.Fatal(err)
	}
	_, firstErr := first.Program.RenderHandleFor(nil)
	_, meshErr := mesh.Program.RenderHandleFor(nil)
	if firstErr == nil || meshErr == nil {
		t.Fatalf("module shader disposal errors: sprite=%v mesh=%v", firstErr, meshErr)
	}
}
