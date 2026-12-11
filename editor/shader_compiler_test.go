package editor

import (
	"bytes"
	"strings"
	"testing"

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
	if !bytes.HasPrefix(result.Metal, []byte("// language: metal3.0\n")) {
		t.Fatalf("unexpected Metal shader target:\n%s", result.Metal)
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
