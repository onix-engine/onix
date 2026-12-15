//go:build cgo && (onix_vulkan || android || openharmony) && (windows || linux || android || (darwin && !ios)) && !onix_directx && !onix_metal && !onix_opengl && !onix_webgpu && !onix_webgl

package render

/*
#cgo windows LDFLAGS: -static -lole32 -luuid
#cgo linux,!android,!openharmony LDFLAGS: -l:libvulkan.so.1
#cgo openharmony CFLAGS: -DVK_USE_PLATFORM_OHOS
#cgo openharmony LDFLAGS: -lvulkan
#cgo linux,onix_drm CFLAGS: -DONIX_VK_DRM
#cgo android LDFLAGS: -lvulkan -landroid
#cgo darwin LDFLAGS: -lMoltenVK -framework Foundation -framework QuartzCore -framework Metal -lc++
#include "native_gpu.h"
*/
import "C"
import (
	_ "embed"
	"encoding/hex"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/onix-engine/onix/internal/sha256"
)

//go:embed shaders/vulkan_sprite.vert.spv
var nativeSpriteVertex []byte

//go:embed shaders/vulkan_sprite.frag.spv
var nativeSpriteFragment []byte

//go:embed shaders/vulkan_sprite_multi.vert.spv
var vulkanSpriteMultiVertex []byte

//go:embed shaders/vulkan_sprite_multi.frag.spv
var vulkanSpriteMultiFragment []byte

//go:embed shaders/vulkan_shape.vert.spv
var vulkanShapeVertex []byte

//go:embed shaders/vulkan_shape.frag.spv
var vulkanShapeFragment []byte

//go:embed shaders/vulkan_mesh.vert.spv
var nativeMeshVertex []byte

//go:embed shaders/vulkan_mesh.frag.spv
var nativeMeshFragment []byte

//go:embed shaders/vulkan_mesh_unlit.frag.spv
var vulkanMeshUnlitFragment []byte

//go:embed shaders/vulkan_mesh_depth.frag.spv
var vulkanMeshDepthFragment []byte

//go:embed shaders/vulkan_mesh_basic.frag.spv
var vulkanMeshBasicFragment []byte

//go:embed shaders/vulkan_picking.vert.spv
var vulkanPickingVertex []byte

//go:embed shaders/vulkan_picking.frag.spv
var vulkanPickingFragment []byte

func createNativeGPU(surface C.OnixGPUSurface) *C.OnixGPUDriver {
	return C.onix_vk_create(surface, nativeGPUShader(vulkanSpriteMultiVertex), nativeGPUShader(vulkanSpriteMultiFragment),
		nativeGPUShader(vulkanShapeVertex), nativeGPUShader(vulkanShapeFragment))
}

// Keep these embeddings reachable only from their corresponding draw paths.
func (d *nativeGPUDriver) bindMeshShaders() {
	if !d.meshShadersBound {
		C.onix_vk_set_mesh_shaders(d.native, nativeGPUShader(nativeMeshVertex), nativeGPUShader(nativeMeshFragment),
			nativeGPUShader(vulkanMeshUnlitFragment), nativeGPUShader(vulkanMeshDepthFragment), nativeGPUShader(vulkanMeshBasicFragment))
		d.meshShadersBound = true
	}
}

func (d *nativeGPUDriver) bindPickingShaders() {
	if !d.pickingShadersBound {
		C.onix_vk_set_picking_shaders(d.native, nativeGPUShader(vulkanPickingVertex), nativeGPUShader(vulkanPickingFragment))
		d.pickingShadersBound = true
	}
}

func NewVulkanDriver(surface NativeSurface) (Driver, error) { return newNativeGPUDriver(surface) }

const vulkanPipelineCacheLimit = 32 << 20

func vulkanPipelineCachePath(native *C.OnixGPUDriver) string {
	directory, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	uuid := unsafe.Slice((*byte)(unsafe.Pointer(C.onix_gpu_pipeline_cache_uuid(native))), 16)
	return filepath.Join(directory, "onix", "vulkan", hex.EncodeToString(uuid[:])+".bin")
}

func loadNativePipelineCache(native *C.OnixGPUDriver) {
	path := vulkanPipelineCachePath(native)
	info, err := os.Stat(path)
	if err != nil || info.Size() < sha256.Size+32 || info.Size() > vulkanPipelineCacheLimit+sha256.Size {
		return
	}
	data, err := os.ReadFile(path)
	if err == nil && len(data) >= sha256.Size+32 && len(data) <= vulkanPipelineCacheLimit+sha256.Size && sha256.Sum256(data[sha256.Size:]) == [sha256.Size]byte(data[:sha256.Size]) {
		C.onix_gpu_load_pipeline_cache(native, unsafe.Pointer(&data[sha256.Size]), C.size_t(len(data)-sha256.Size))
	}
}

func saveNativePipelineCache(native *C.OnixGPUDriver) {
	path := vulkanPipelineCachePath(native)
	if path == "" {
		return
	}
	size := C.onix_gpu_pipeline_cache_data(native, nil, 0)
	if size < 32 || size > vulkanPipelineCacheLimit {
		return
	}
	data := make([]byte, sha256.Size+int(size))
	size = C.onix_gpu_pipeline_cache_data(native, unsafe.Pointer(&data[sha256.Size]), size)
	if size == 0 || os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return
	}
	file, err := os.CreateTemp(filepath.Dir(path), "pipeline-*")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	data = data[:sha256.Size+int(size)]
	digest := sha256.Sum256(data[sha256.Size:])
	copy(data[:sha256.Size], digest[:])
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr == nil && closeErr == nil {
		_ = os.Rename(file.Name(), path)
	}
}
