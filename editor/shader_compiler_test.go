package editor

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/project"
)

func TestNagaShaderCompilerTargetsMetal3(t *testing.T) {
	result, err := (NagaShaderCompiler{}).CompileShader(project.ShaderCompileRequest{
		ID: "sprite", SourcePath: "sprite.wgsl", Target: project.ShaderTargetMetal,
		Source: []byte(`@fragment fn sprite_fragment() -> @location(0) vec4<f32> { return vec4<f32>(1.0); }`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(result.Vertex, []byte("// language: metal3.0\n")) {
		t.Fatalf("unexpected Metal shader target:\n%s", result.Vertex)
	}
}

func TestNagaShaderCompilerUsesOnixWebGLClipSpace(t *testing.T) {
	compiler := NagaShaderCompiler{}
	result, err := compiler.CompileShader(project.ShaderCompileRequest{
		ID:         "clip-space",
		SourcePath: "shaders/clip-space.wgsl",
		Source: []byte(`@vertex
fn sprite_vertex() -> @builtin(position) vec4<f32> {
    return vec4<f32>(0.0, 0.5, 0.25, 1.0);
}`),
		Target: project.ShaderTargetWebGL2,
	})
	if err != nil {
		t.Fatal(err)
	}
	vertex := string(result.Vertex)
	if !strings.Contains(vertex, "gl_Position.z = gl_Position.z * 2.0 - gl_Position.w;") {
		t.Fatalf("generated WebGL2 vertex shader has no depth conversion:\n%s", vertex)
	}
	if strings.Contains(vertex, "-gl_Position.y") {
		t.Fatalf("generated WebGL2 vertex shader flips Y:\n%s", vertex)
	}
}

func TestNagaShaderCompilerUsesBuiltinGLBindings(t *testing.T) {
	result, err := (NagaShaderCompiler{}).CompileShader(project.ShaderCompileRequest{
		ID: "scene", SourcePath: "scene.wgsl", Target: project.ShaderTargetWebGL2,
		Source: []byte(`struct Scene {
    projection: mat4x4<f32>,
    cameraPosition: vec4<f32>,
    ambientLight: vec4<f32>,
}
@group(0) @binding(0) var<uniform> scene: Scene;
@group(0) @binding(1) var image: texture_2d<f32>;
@group(0) @binding(2) var imageSampler: sampler;
fn light(s: Scene) -> vec4<f32> { return s.ambientLight; }
@vertex fn mesh_vertex(@location(0) pos: vec3<f32>) -> @builtin(position) vec4<f32> {
    return scene.projection * vec4<f32>(pos, 1.0);
}
@fragment fn mesh_fragment(@location(0) uv: vec2<f32>) -> @location(0) vec4<f32> {
    return textureSample(image, imageSampler, uv) * light(scene) + scene.cameraPosition;
}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{string(result.Vertex), string(result.Fragment)} {
		if strings.Contains(stage, "_immediates_binding_") || strings.Contains(stage, "_group_0_binding_1_") {
			t.Fatalf("stage still requires generator-specific bindings:\n%s", stage)
		}
	}
	if !bytes.Contains(result.Vertex, []byte("uniform mat4x4 projection;")) {
		t.Fatalf("missing projection binding:\n%s", result.Vertex)
	}
	for _, want := range []string{"uniform vec4 cameraPosition;", "uniform vec4 ambientLight;", "sampler2D tex;", "texture(tex,", "Scene(projection, cameraPosition, ambientLight)"} {
		if !bytes.Contains(result.Fragment, []byte(want)) {
			t.Errorf("missing %q in fragment:\n%s", want, result.Fragment)
		}
	}
}

func TestNagaShaderCompilerKeepsGLUniformsDistinctFromUserNames(t *testing.T) {
	result, err := (NagaShaderCompiler{}).CompileShader(project.ShaderCompileRequest{
		ID: "names", SourcePath: "names.wgsl", Target: project.ShaderTargetWebGL2,
		Source: []byte(`struct Scene {
    projection: mat4x4<f32>,
    cameraPosition: vec4<f32>,
    ambientLight: vec4<f32>,
}
@group(0) @binding(0) var<uniform> scene: Scene;
@group(0) @binding(1) var image: texture_2d<f32>;
@group(0) @binding(2) var imageSampler: sampler;
fn shade(cameraPosition: vec4<f32>) -> vec4<f32> {
    return cameraPosition + scene.cameraPosition;
}
struct Output {
    @builtin(position) position: vec4<f32>,
    @location(3) color: vec4<f32>,
}
@vertex fn mesh_vertex(@location(0) pos: vec3<f32>) -> Output {
    let projection = vec4<f32>(pos, 1.0);
    return Output(scene.projection * projection, vec4<f32>(1.0, 0.5, 0.25, 1.0));
}
@fragment fn mesh_fragment(@location(3) ambientLight: vec4<f32>) -> @location(0) vec4<f32> {
    let tex = ambientLight * scene.ambientLight;
    return shade(tex) * textureSample(image, imageSampler, tex.xy);
}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{string(result.Vertex), string(result.Fragment)} {
		for _, shadow := range []string{"vec4 ambientLight =", "vec4 cameraPosition)", "vec4 projection =", "vec4 tex ="} {
			if strings.Contains(stage, shadow) {
				t.Errorf("user declaration %q shadows GL binding:\n%s", shadow, stage)
			}
		}
	}
	for _, want := range []string{"= ambientLight;", "= cameraPosition;", "texture(tex,"} {
		if !bytes.Contains(result.Fragment, []byte(want)) {
			t.Errorf("lost binding %q:\n%s", want, result.Fragment)
		}
	}
}

func TestModuleShaderStagesShareOneWGSLFile(t *testing.T) {
	const name = "effect.wgsl"
	source := fstest.MapFS{name: {Data: []byte(`
@vertex fn sprite_vertex() -> @builtin(position) vec4<f32> { return vec4<f32>(0.0,0.0,0.0,1.0); }
@fragment fn sprite_fragment() -> @location(0) vec4<f32> { return vec4<f32>(1.0); }`)}}
	for _, target := range []project.ShaderTarget{project.ShaderTargetWebGPU, project.ShaderTargetMetal, project.ShaderTargetWebGL2, project.ShaderTargetVulkan, project.ShaderTargetDirectX} {
		t.Run(target.String(), func(t *testing.T) {
			mod := project.CompiledMod{Elements: []project.CompiledModElement{
				{ID: "both", Components: project.ModComponents{Shader: &project.ShaderComponentSpec{WGSLVertex: name, WGSLFragment: name}}},
				{ID: "second", Components: project.ModComponents{Shader: &project.ShaderComponentSpec{WGSLFragment: name}}},
			}}
			files, err := project.PreprocessModShaders(source, &mod, project.PreprocessOptions{ShaderTarget: target, ShaderCompiler: NagaShaderCompiler{}})
			if err != nil {
				t.Fatal(err)
			}
			both := mod.Elements[0].Components.Shader.Compiled
			second := mod.Elements[1].Components.Shader.Compiled
			if both.Target != target || !both.HasSource() || !second.HasSource() {
				t.Fatal("missing stage output", both, second)
			}
			switch target {
			case project.ShaderTargetWebGPU:
				if len(files) != 0 || both.Vertex != name || both.Fragment != name || second.Vertex != "" || second.Fragment != name {
					t.Fatal("WebGPU should retain the requested WGSL stages")
				}
			case project.ShaderTargetMetal:
				if len(files) != 2 || !files[1].Remove || both != second || files[0].Path != both.Vertex {
					t.Fatal("expected one shared Metal library")
				}
			default:
				if len(files) != 3 || !files[2].Remove || files[0].Path != both.Vertex || files[1].Path != both.Fragment || second.Vertex != "" || second.Fragment != both.Fragment {
					t.Fatal("expected one output per stage")
				}
			}
		})
	}
}
