package editor

import (
	"fmt"
	"strings"

	"github.com/gogpu/naga"
	"github.com/gogpu/naga/glsl"
	"github.com/gogpu/naga/ir"
	"github.com/gogpu/naga/msl"
	"github.com/gogpu/naga/spirv"
	"github.com/onix-engine/onix/internal/shaderhlsl"
	"github.com/onix-engine/onix/project"
)

const (
	onixNagaCompilerVersion = "gogpu-naga-v0.20.3-onix-4"
	webGLCoordinateEpilogue = "gl_Position.yz = vec2(-gl_Position.y, gl_Position.z * 2.0 - gl_Position.w);"
	webGLDepthOnlyEpilogue  = "gl_Position.z = gl_Position.z * 2.0 - gl_Position.w;"
	missingShaderEntrypoint = -1
)

// NagaShaderCompiler compiles WGSL with the pure Go gogpu/naga package.
type NagaShaderCompiler struct{}

type nagaShaderEntrypoints struct {
	pipeline string
	vertex   int
	fragment int
}

func (NagaShaderCompiler) CompileShader(request project.ShaderCompileRequest) (project.ShaderCompileResult, error) {
	if strings.TrimSpace(request.SourcePath) == "" {
		return project.ShaderCompileResult{}, fmt.Errorf("shader %q has no source path", request.ID)
	}
	source := string(request.Source)
	ast, err := naga.Parse(source)
	if err != nil {
		return project.ShaderCompileResult{}, fmt.Errorf("parse WGSL %q: %w", request.SourcePath, err)
	}
	module, err := naga.LowerWithSource(ast, source)
	if err != nil {
		return project.ShaderCompileResult{}, fmt.Errorf("lower WGSL %q: %w", request.SourcePath, err)
	}
	if err := validateNagaModule(module); err != nil {
		return project.ShaderCompileResult{}, fmt.Errorf("validate WGSL %q: %w", request.SourcePath, err)
	}
	entrypoints, err := selectNagaEntrypoints(module)
	if err != nil {
		return project.ShaderCompileResult{}, fmt.Errorf("WGSL %q: %w", request.SourcePath, err)
	}
	result := project.ShaderCompileResult{
		HasVertexEntry:   entrypoints.vertex != missingShaderEntrypoint,
		HasFragmentEntry: entrypoints.fragment != missingShaderEntrypoint,
	}

	switch request.Target {
	case project.ShaderTargetDirectX:
		if result.HasVertexEntry {
			result.Vertex, err = shaderhlsl.Compile(module, entrypoints.vertex)
		}
		if err == nil && result.HasFragmentEntry {
			result.Fragment, err = shaderhlsl.Compile(module, entrypoints.fragment)
		}
	case project.ShaderTargetVulkan:
		if result.HasVertexEntry {
			result.Vertex, err = compileNagaSPIRV(module, entrypoints.vertex)
		}
		if err == nil && result.HasFragmentEntry {
			result.Fragment, err = compileNagaSPIRV(module, entrypoints.fragment)
		}
	case project.ShaderTargetMetal:
		result.Vertex, err = compileNagaMSL(module, entrypoints)
	case project.ShaderTargetWebGL2:
		reserveGLSLBindings(module)
		if result.HasVertexEntry {
			result.Vertex, err = compileNagaGLSL(module, entrypoints.vertex)
		}
		if err == nil && result.HasFragmentEntry {
			result.Fragment, err = compileNagaGLSL(module, entrypoints.fragment)
		}
	case project.ShaderTargetWebGPU:
		return result, nil
	default:
		return project.ShaderCompileResult{}, fmt.Errorf("unsupported shader target %d", request.Target)
	}
	if err != nil {
		return project.ShaderCompileResult{}, fmt.Errorf("compile WGSL %q for %s: %w", request.SourcePath, request.Target, err)
	}
	return result, nil
}

func validateNagaModule(module *ir.Module) error {
	errors, err := naga.Validate(module)
	if err != nil {
		return err
	}
	if len(errors) > 0 {
		return &errors[0]
	}
	return nil
}

func selectNagaEntrypoints(module *ir.Module) (nagaShaderEntrypoints, error) {
	result := nagaShaderEntrypoints{vertex: missingShaderEntrypoint, fragment: missingShaderEntrypoint}
	for index := range module.EntryPoints {
		entrypoint := &module.EntryPoints[index]
		pipeline, stage := "", ir.StageCompute
		switch entrypoint.Name {
		case "sprite_vertex":
			pipeline, stage = "sprite", ir.StageVertex
		case "sprite_fragment":
			pipeline, stage = "sprite", ir.StageFragment
		case "mesh_vertex":
			pipeline, stage = "mesh", ir.StageVertex
		case "mesh_fragment":
			pipeline, stage = "mesh", ir.StageFragment
		default:
			continue
		}
		if entrypoint.Stage != stage {
			return nagaShaderEntrypoints{}, fmt.Errorf("entrypoint %q has the wrong shader stage", entrypoint.Name)
		}
		if result.pipeline != "" && result.pipeline != pipeline {
			return nagaShaderEntrypoints{}, fmt.Errorf("cannot mix sprite and mesh entrypoints")
		}
		result.pipeline = pipeline
		switch stage {
		case ir.StageVertex:
			if result.vertex != missingShaderEntrypoint {
				return nagaShaderEntrypoints{}, fmt.Errorf("contains more than one recognized vertex entrypoint")
			}
			result.vertex = index
		case ir.StageFragment:
			if result.fragment != missingShaderEntrypoint {
				return nagaShaderEntrypoints{}, fmt.Errorf("contains more than one recognized fragment entrypoint")
			}
			result.fragment = index
		}
	}
	if result.pipeline == "" {
		return nagaShaderEntrypoints{}, fmt.Errorf("must define a sprite_* or mesh_* entrypoint")
	}
	return result, nil
}

func nagaNativeModule(module *ir.Module, rename bool, indexes ...int) *ir.Module {
	native := *module
	native.GlobalVariables = append([]ir.GlobalVariable(nil), module.GlobalVariables...)
	for index := range native.GlobalVariables {
		global := &native.GlobalVariables[index]
		if global.Space == ir.SpaceUniform && global.Binding != nil && global.Binding.Group == 0 && global.Binding.Binding == 0 {
			global.Space = ir.SpaceImmediate
			global.Binding = nil
		}
	}
	native.EntryPoints = make([]ir.EntryPoint, 0, len(indexes))
	for _, index := range indexes {
		if index == missingShaderEntrypoint {
			continue
		}
		entrypoint := module.EntryPoints[index]
		if rename {
			entrypoint.Name = "main"
		}
		native.EntryPoints = append(native.EntryPoints, entrypoint)
	}
	return &native
}

func compileNagaSPIRV(module *ir.Module, entrypoint int) ([]byte, error) {
	native := nagaNativeModule(module, true, entrypoint)
	if err := validateNagaModule(native); err != nil {
		return nil, err
	}
	options := spirv.DefaultOptions()
	options.Version = spirv.Version1_0
	options.AdjustCoordinateSpace = true
	return naga.GenerateSPIRV(native, options)
}

func compileNagaMSL(module *ir.Module, entrypoints nagaShaderEntrypoints) ([]byte, error) {
	native := nagaNativeModule(module, false, entrypoints.vertex, entrypoints.fragment)
	if err := validateNagaModule(native); err != nil {
		return nil, err
	}
	textureSlot, immediateSlot := uint8(0), uint8(2)
	mipFilter := msl.SamplerFilterLinear
	resources := msl.EntryPointResources{
		Resources: map[ir.ResourceBinding]msl.BindTarget{
			{Group: 0, Binding: 1}: {Texture: &textureSlot},
			{Group: 0, Binding: 2}: {Sampler: &msl.BindSamplerTarget{IsInline: true, Slot: 0}},
		},
		ImmediatesBuffer: &immediateSlot,
	}
	options := msl.DefaultOptions()
	options.LangVersion = msl.Version3_0
	options.PerEntryPointMap = make(map[string]msl.EntryPointResources, len(native.EntryPoints))
	for index := range native.EntryPoints {
		options.PerEntryPointMap[native.EntryPoints[index].Name] = resources
	}
	options.InlineSamplers = []msl.InlineSampler{{
		Address:   [3]msl.SamplerAddress{msl.SamplerAddressClampToEdge, msl.SamplerAddressClampToEdge, msl.SamplerAddressClampToEdge},
		MagFilter: msl.SamplerFilterLinear,
		MinFilter: msl.SamplerFilterLinear,
		MipFilter: &mipFilter,
	}}
	source, _, err := msl.Compile(native, options)
	if err != nil {
		return nil, err
	}
	return []byte(source), nil
}

// Scene fields become standalone uniforms after GLSL generation. Reserve their
// names in the module before Naga assigns names to user declarations. Struct
// members keep their own namespace and entry point names remain part of the ABI.
func reserveGLSLBindings(module *ir.Module) {
	reserved := map[string]bool{"tex": true, "projection": true}
	for _, global := range module.GlobalVariables {
		if global.Space != ir.SpaceUniform || global.Binding == nil || *global.Binding != (ir.ResourceBinding{}) {
			continue
		}
		if scene, ok := module.Types[global.Type].Inner.(ir.StructType); ok {
			for _, field := range scene.Members {
				reserved[field.Name] = true
			}
		}
	}
	rename := func(name string) string {
		if reserved[strings.TrimRight(name, "_")] {
			return "onixLocal_" + name
		}
		return name
	}
	renameFunction := func(fn *ir.Function) {
		for i := range fn.Arguments {
			fn.Arguments[i].Name = rename(fn.Arguments[i].Name)
		}
		for i := range fn.LocalVars {
			fn.LocalVars[i].Name = rename(fn.LocalVars[i].Name)
		}
		for handle, name := range fn.NamedExpressions {
			fn.NamedExpressions[handle] = rename(name)
		}
	}
	for i := range module.EntryPoints {
		renameFunction(&module.EntryPoints[i].Function)
	}
	for i := range module.Functions {
		fn := &module.Functions[i]
		fn.Name = rename(fn.Name)
		renameFunction(fn)
	}
	for i := range module.Types {
		module.Types[i].Name = rename(module.Types[i].Name)
	}
	for i := range module.Constants {
		module.Constants[i].Name = rename(module.Constants[i].Name)
	}
	for i := range module.GlobalVariables {
		module.GlobalVariables[i].Name = rename(module.GlobalVariables[i].Name)
	}
}

func compileNagaGLSL(module *ir.Module, entrypoint int) ([]byte, error) {
	native := nagaNativeModule(module, false, entrypoint)
	if err := validateNagaModule(native); err != nil {
		return nil, err
	}
	options := glsl.DefaultOptions()
	options.LangVersion = glsl.VersionES300
	options.EntryPoint = native.EntryPoints[0].Name
	options.WriterFlags = glsl.WriterFlagAdjustCoordinateSpace
	source, _, err := glsl.Compile(native, options)
	if err != nil {
		return nil, err
	}
	if native.EntryPoints[0].Stage == ir.StageVertex {
		if !strings.Contains(source, webGLCoordinateEpilogue) {
			return nil, fmt.Errorf("GLSL vertex output is missing its coordinate-space epilogue")
		}
		source = strings.ReplaceAll(source, webGLCoordinateEpilogue, webGLDepthOnlyEpilogue)
	}
	// GLSL ES 3.0 links interpolation qualifiers textually. Omit redundant
	// smooth qualifiers so generated stages match the built-in stage interfaces.
	source = strings.ReplaceAll(source, "smooth in ", "in ")
	source = strings.ReplaceAll(source, "smooth out ", "out ")
	suffix := "fs"
	if native.EntryPoints[0].Stage == ir.StageVertex {
		suffix = "vs"
	}
	source = strings.ReplaceAll(source, "_group_0_binding_1_"+suffix, "tex")
	source, err = glslSceneUniforms(source, "_immediates_binding_"+suffix)
	if err != nil {
		return nil, err
	}
	return []byte(source), nil
}

// Naga emits one struct uniform per stage. Expose its members under the same
// names as the built-in shaders so both stages can share one set of bindings.
func glslSceneUniforms(source, block string) (string, error) {
	before, after, found := strings.Cut(source, " "+block+";")
	if !found {
		return source, nil
	}
	start := strings.LastIndex(before, "\nuniform ")
	if start < 0 {
		return "", fmt.Errorf("missing GLSL uniform declaration for %s", block)
	}
	typ := before[start+len("\nuniform "):]
	_, body, found := strings.Cut(before, "struct "+typ+" {")
	if !found {
		// A bare matrix at binding zero is the projection.
		if typ == "mat4x4" || typ == "mat4" {
			return strings.ReplaceAll(source, block, "projection"), nil
		}
		return "", fmt.Errorf("unsupported GLSL scene uniform type %q", typ)
	}
	fields, _, ok := strings.Cut(body, "};")
	if !ok {
		return "", fmt.Errorf("incomplete GLSL scene uniform %q", typ)
	}
	var uniforms strings.Builder
	var names []string
	for field := range strings.SplitSeq(fields, ";") {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		_, name, ok := strings.Cut(field, " ")
		if !ok {
			return "", fmt.Errorf("invalid GLSL scene field %q", field)
		}
		name, _, _ = strings.Cut(name, "[")
		names = append(names, name)
		uniforms.WriteString("\nuniform " + field + ";")
	}
	after = strings.ReplaceAll(after, block+".", "")
	// Preserve whole-struct loads, including arguments to WGSL helper functions.
	if strings.Contains(after, block) {
		after = strings.ReplaceAll(after, block, typ+"("+strings.Join(names, ", ")+")")
	}
	return before[:start] + uniforms.String() + after, nil
}
