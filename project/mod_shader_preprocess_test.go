//go:build !onix_release

package project

import (
	"bytes"
	"encoding/json"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/internal/typedbin"
)

type countingModShaderCompiler struct{ calls int }

func (c *countingModShaderCompiler) CompileShader(request ShaderCompileRequest) (ShaderCompileResult, error) {
	c.calls++
	return (shaderCompileTestCompiler{}).CompileShader(request)
}

func TestPreprocessModShadersSharesSourcesAndPreservesAuthoring(t *testing.T) {
	source := fstest.MapFS{"resources/effect.wgsl": {Data: []byte("fragment")}}
	shader := &ShaderComponentSpec{WGSLFragment: "resources/effect.wgsl", Custom: [4][4]float32{{.25}}}
	mod := CompiledMod{Elements: []CompiledModElement{
		{ID: "first", Components: ModComponents{Shader: shader}},
		{ID: "second", Components: ModComponents{Shader: shader}},
	}}
	compiled := mod
	compiler := &countingModShaderCompiler{}
	files, err := PreprocessModShaders(source, &compiled, PreprocessOptions{ShaderTarget: ShaderTargetVulkan, ShaderCompiler: compiler})
	if err != nil {
		t.Fatal(err)
	}
	if compiler.calls != 1 || len(files) != 2 {
		t.Fatalf("shared shader compiled %d times into %d files", compiler.calls, len(files))
	}
	for i, element := range compiled.Elements {
		got := element.Components.Shader
		if got.Compiled.Target != ShaderTargetVulkan || got.Compiled.Fragment == "" || got.WGSLFragment != shader.WGSLFragment || got.Custom[0][0] != .25 {
			t.Fatal("compiled component lost source paths or uniforms")
		}
		if mod.Elements[i].Components.Shader.Compiled.HasSource() || mod.Elements[i].Components.Shader != shader {
			t.Fatal("shader preprocessing modified the original module")
		}
	}
	authoredJSON, err := json.Marshal(mod.Elements)
	if err != nil {
		t.Fatal(err)
	}
	compiledJSON, err := json.Marshal(compiled.Elements)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(compiledJSON, authoredJSON) {
		t.Fatalf("compiled shader paths leaked into authoring JSON: %s", compiledJSON)
	}
	data, err := typedbin.Marshal(compiled)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := typedbin.Unmarshal[CompiledMod](data)
	if err != nil {
		t.Fatal(err)
	}
	for i, element := range decoded.Elements {
		if *element.Components.Shader != *compiled.Elements[i].Components.Shader {
			t.Fatal("serialized module lost compiled shader paths or uniforms")
		}
	}
}
