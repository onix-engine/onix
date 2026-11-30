//go:build !onix_release

package project

import (
	"io/fs"
	"testing/fstest"
)

type shaderCompileTestCompiler struct{}

func (shaderCompileTestCompiler) CompileShader(request ShaderCompileRequest) (ShaderCompileResult, error) {
	if request.Target == ShaderTargetVulkan {
		return ShaderCompileResult{Fragment: []byte{0x03, 0x02, 0x23, 0x07}, HasFragmentEntry: true}, nil
	}
	return ShaderCompileResult{Fragment: []byte("generated fragment"), HasFragmentEntry: true, WebGL2Generated: request.Target == ShaderTargetWebGL2}, nil
}

type shaderCompileOverlayFS struct {
	base      fs.FS
	generated fstest.MapFS
}

func (f shaderCompileOverlayFS) Open(name string) (fs.File, error) {
	if _, ok := f.generated[name]; ok {
		return f.generated.Open(name)
	}
	return f.base.Open(name)
}
