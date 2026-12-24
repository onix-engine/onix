//go:build cgo && windows && !onix_metal && !onix_vulkan && !onix_opengl && !onix_webgpu && !onix_webgl

package render

/*
#cgo LDFLAGS: -ld3d11 -ldxgi -ld3dcompiler -ldcomp -lole32 -luuid
#include "native_gpu.h"
*/
import "C"
import _ "embed"

//go:embed shaders/directx_sprite.vert.cso
var nativeSpriteVertex []byte

//go:embed shaders/directx_sprite.frag.cso
var nativeSpriteFragment []byte

//go:embed shaders/directx_sprite_multi.vert.cso
var directXSpriteMultiVertex []byte

//go:embed shaders/directx_sprite_multi.frag.cso
var directXSpriteMultiFragment []byte

//go:embed shaders/directx_shape.vert.cso
var directXShapeVertex []byte

//go:embed shaders/directx_shape.frag.cso
var directXShapeFragment []byte

//go:embed shaders/directx_mesh.flate
var packedMeshShaders string

//go:embed shaders/directx_picking.vert.cso
var directXPickingVertex []byte

//go:embed shaders/directx_picking.frag.cso
var directXPickingFragment []byte

func createNativeGPU(surface C.OnixGPUSurface) *C.OnixGPUDriver {
	return C.onix_dx_create(surface, nativeGPUShader(directXSpriteMultiVertex), nativeGPUShader(directXSpriteMultiFragment),
		nativeGPUShader(directXShapeVertex), nativeGPUShader(directXShapeFragment))
}

func (d *nativeGPUDriver) bindMeshShaders() bool {
	shaders := meshBytecode.load(packedMeshShaders)
	return C.onix_dx_set_mesh_shaders(d.native, nativeGPUShader(shaders[meshVertexIndex]), nativeGPUShader(shaders[meshVariantFull]),
		nativeGPUShader(shaders[meshVariantUnlit]), nativeGPUShader(shaders[meshVariantDepth]), nativeGPUShader(shaders[meshVariantBasic])) != 0
}

func (d *nativeGPUDriver) bindPickingShaders() bool {
	return C.onix_dx_set_picking_shaders(d.native, nativeGPUShader(directXPickingVertex), nativeGPUShader(directXPickingFragment)) != 0
}

func NewDirectXDriver(surface NativeSurface) (Driver, error) { return newNativeGPUDriver(surface) }
func loadNativePipelineCache(native *C.OnixGPUDriver)        {}
func saveNativePipelineCache(native *C.OnixGPUDriver)        {}
