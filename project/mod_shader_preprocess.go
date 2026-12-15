//go:build !onix_release

package project

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

// Collect stage use across elements before compiling each WGSL file once.
type shaderInput struct {
	id, path         string
	output           CompiledShader
	vertex, fragment bool
}

type modShaderPreprocessor struct {
	byPath   map[string]int
	inputs   []shaderInput
	elements []int
}

func (p *modShaderPreprocessor) add(index int, element CompiledModElement) {
	shader := element.Components.Shader
	if shader == nil || shader.SourcePaths() == [2]string{} {
		return
	}
	if p.byPath == nil {
		p.byPath = make(map[string]int)
	}
	for stage, name := range shader.SourcePaths() {
		if name == "" {
			continue
		}
		slot, ok := p.byPath[name]
		if !ok {
			slot = len(p.inputs)
			p.byPath[name] = slot
			p.inputs = append(p.inputs, shaderInput{id: element.ID, path: name})
		}
		if stage == 0 {
			p.inputs[slot].vertex = true
		} else {
			p.inputs[slot].fragment = true
		}
	}
	p.elements = append(p.elements, index)
}

func (p *modShaderPreprocessor) compile(source fs.FS, mod *CompiledMod, options PreprocessOptions) ([]PreprocessedFile, error) {
	if len(p.inputs) == 0 {
		return nil, nil
	}
	target := options.ShaderTarget
	if target == ShaderTargetInvalid || target > ShaderTargetDirectX {
		return nil, fmt.Errorf("WGSL compilation requires a concrete build target")
	}
	if options.ShaderCompiler == nil {
		return nil, fmt.Errorf("missing WGSL compiler for %s", target)
	}
	files := make([]PreprocessedFile, 0, len(p.inputs)*3)
	for i := range p.inputs {
		input := &p.inputs[i]
		var err error
		files, err = input.compile(source, options, files)
		if err != nil {
			return nil, fmt.Errorf("%s shader %q: %w", ModFileName, input.id, err)
		}
	}
	// The preview may share element storage with the authoring document.
	elements := slices.Clone(mod.Elements)
	for _, i := range p.elements {
		shader := *elements[i].Components.Shader
		v, f := shader.WGSLVertex, shader.WGSLFragment
		var compiled CompiledShader
		if target == ShaderTargetMetal {
			if v != "" && f != "" && v != f {
				return nil, fmt.Errorf("shader %q: Metal requires vertex and fragment entrypoints in the same WGSL module", elements[i].ID)
			}
			if v == "" {
				v = f
			}
			compiled = p.inputs[p.byPath[v]].output
		} else {
			compiled.Target = target
			if v != "" {
				out := p.inputs[p.byPath[v]].output
				compiled.Vertex = out.Vertex
			}
			if f != "" {
				out := p.inputs[p.byPath[f]].output
				compiled.Fragment = out.Fragment
			}
		}
		shader.Compiled = compiled
		elements[i].Components.Shader = &shader
	}
	mod.Elements = elements
	return files, nil
}

func (s *shaderInput) compile(source fs.FS, options PreprocessOptions, files []PreprocessedFile) ([]PreprocessedFile, error) {
	data, err := readProjectFile(source, s.path)
	if err != nil {
		return nil, fmt.Errorf("read WGSL source %q: %w", s.path, err)
	}
	target := options.ShaderTarget
	result, err := options.ShaderCompiler.CompileShader(ShaderCompileRequest{ID: s.id, SourcePath: s.path, Source: data, Target: target})
	if err != nil {
		return nil, err
	}
	if s.vertex && !result.HasVertexEntry {
		return nil, fmt.Errorf("%s has no vertex entrypoint", s.path)
	}
	if s.fragment && !result.HasFragmentEntry {
		return nil, fmt.Errorf("%s has no fragment entrypoint", s.path)
	}
	s.output = CompiledShader{Target: target}
	if target == ShaderTargetWebGPU {
		s.output.Vertex, s.output.Fragment = s.path, s.path
		return files, nil
	}
	prefix := s.path + ".onix." + strings.ToLower(target.String()) + "."
	emit := func(stage string, code []byte) string {
		name := prefix + stage
		files = append(files, PreprocessedFile{Path: name, SourcePath: s.path, Data: code, SourceSize: len(code)})
		return name
	}
	if target == ShaderTargetMetal {
		if len(result.Vertex) == 0 {
			return nil, fmt.Errorf("empty Metal library for %s", s.path)
		}
		s.output.Vertex = emit("module.metal", result.Vertex)
	} else {
		ext := [...]string{ShaderTargetDirectX: ".hlsl", ShaderTargetVulkan: ".spv", ShaderTargetWebGL2: ".glsl"}[target]
		if s.vertex && len(result.Vertex) == 0 || s.fragment && len(result.Fragment) == 0 {
			return nil, fmt.Errorf("missing compiled %s stage for %s", target, s.path)
		}
		if s.vertex {
			s.output.Vertex = emit("vertex"+ext, result.Vertex)
		}
		if s.fragment {
			s.output.Fragment = emit("fragment"+ext, result.Fragment)
		}
	}
	return append(files, PreprocessedFile{Path: s.path, SourceSize: len(data), Remove: true}), nil
}

// PreprocessModShaders compiles the element shaders against the module's private filesystem.
func PreprocessModShaders(source fs.FS, mod *CompiledMod, options PreprocessOptions) ([]PreprocessedFile, error) {
	var shaders modShaderPreprocessor
	for i, element := range mod.Elements {
		shaders.add(i, element)
	}
	return shaders.compile(source, mod, options)
}
