//go:build (darwin || ios || windows || linux || android) && cgo

package render

/*
#cgo android,onix_release CFLAGS: -fvisibility=hidden
#cgo ios,onix_release CFLAGS: -g0
#include "native_draw.h"
*/
import "C"

import (
	"errors"
	"unsafe"
)

type nativeRasterState struct {
	viewport, scissor          Rect
	blend                      BlendState
	viewportSet, blendSet      bool
	scissorSet, scissorEnabled bool
}

func (s *nativeRasterState) Viewport() Rect { return s.viewport }

func (s *nativeRasterState) changeViewport(viewport Rect) bool {
	if s.viewportSet && s.viewport == viewport {
		return false
	}
	s.viewport, s.viewportSet = viewport, true
	return true
}

func (s *nativeRasterState) changeBlend(blend BlendState) bool {
	if s.blendSet && s.blend == blend {
		return false
	}
	s.blend, s.blendSet = blend, true
	return true
}

func (s *nativeRasterState) changeScissor(value *Rect) bool {
	enabled := value != nil
	var rect Rect
	if enabled {
		rect = *value
	}
	if s.scissorSet && s.scissorEnabled == enabled && s.scissor == rect {
		return false
	}
	s.scissor, s.scissorEnabled, s.scissorSet = rect, enabled, true
	return true
}

type nativeMeshUniforms = C.OnixNativeMeshUniforms

func nativeMeshUniformData(uniforms *nativeMeshUniforms) []float32 {
	return unsafe.Slice((*float32)(unsafe.Pointer(uniforms)), meshLightUniformFloatCount)
}

// Native records are pointer-free and retained between draws. Sharing their C
// definitions lets native backends pass the packed storage without conversion.
type nativeDrawState struct {
	updates              []C.OnixNativeTextureUpdate
	draws                []C.OnixNativeSpriteDraw
	draws3D              []C.OnixNativeMeshDraw3D
	deformationWords     []uint32
	textures             GenerationPool[TextureResource, uint32]
	targets              GenerationPool[RenderTargetResource, nativeRenderTarget]
	meshes               GenerationPool[MeshResource, nativeMesh]
	shaders              GenerationPool[MeshShaderResource, uint32]
	shaders2D            GenerationPool[Material2DShaderResource, uint32]
	updateRetention      scratchRetention
	drawRetention        scratchRetention
	meshDrawRetention    scratchRetention
	deformationRetention scratchRetention
	spriteBytes          uint64
}

func (d *nativeDrawState) trimScratch() {
	d.updates = d.updateRetention.trimScratch(d.updates, 32)
	d.draws = d.drawRetention.trimScratch(d.draws, 64)
	d.draws3D = d.meshDrawRetention.trimScratch(d.draws3D, 64)
	d.deformationWords = d.deformationRetention.trimScratch(d.deformationWords, 1024)
}

func (d *nativeDrawState) packSpriteDraws(batch *SpriteBatch) (uint64, error) {
	d.draws = d.drawRetention.resetScratch(d.draws)
	d.spriteBytes = 0
	var sprites uint64
	for _, draw := range batch.Draws {
		if !validDrawRange(draw.FirstInstance, draw.InstanceCount, len(batch.Instances)) {
			return 0, errors.New("render: invalid sprite draw range")
		}
		sprites += uint64(draw.InstanceCount)
		d.spriteBytes = spriteInstanceOffset(d.spriteBytes, draw) + uint64(draw.InstanceCount)*uint64(spriteInstanceStride(draw.Shader.Valid()))
		shader := uint32(0)
		if draw.Shader.Valid() {
			var ok bool
			shader, ok = d.shaders2D.Get(draw.Shader)
			if !ok {
				return 0, nativeResourceError("Material2D shader handle", draw.Shader)
			}
		}
		texture, ok := d.textures.Get(draw.Texture)
		if !ok {
			return 0, nativeResourceError("texture handle", draw.Texture)
		}
		nativeDraw := C.OnixNativeSpriteDraw{
			shader:         C.uint32_t(shader),
			texture:        C.uint32_t(texture),
			first_instance: C.uint32_t(draw.FirstInstance),
			instance_count: C.uint32_t(draw.InstanceCount),
		}
		for slot, handle := range draw.AdditionalTextures {
			nativeDraw.additional_textures[slot] = C.uint32_t(texture)
			if !handle.Valid() {
				continue
			}
			value, ok := d.textures.Get(handle)
			if !ok {
				return 0, nativeResourceError("sprite texture", handle)
			}
			nativeDraw.additional_textures[slot] = C.uint32_t(value)
		}
		d.draws = append(d.draws, nativeDraw)
	}
	return sprites, nil
}

func (d *nativeDrawState) packMeshDraws(batch *MeshBatch3D, picking bool) (meshDrawStatistics, error) {
	var counts meshDrawStatistics
	dynamic, err := batch.dynamicGeometry()
	if err != nil {
		return counts, err
	}
	d.draws3D = d.meshDrawRetention.resetScratch(d.draws3D)
	if !picking {
		d.deformationWords = d.deformationRetention.resetScratch(d.deformationWords)
		if len(batch.Deformations) != 0 {
			d.deformationWords, err = packMeshDeformations(d.deformationWords, *batch, d)
			if err != nil {
				return counts, err
			}
		} else {
			d.deformationWords = append(d.deformationWords, 0)
		}
	}
	for i := range batch.Draws {
		draw := &batch.Draws[i]
		if !validDrawRange(draw.FirstInstance, draw.InstanceCount, len(batch.Instances)) || draw.IndexCount == 0 {
			return counts, errors.New("render: invalid mesh draw range")
		}
		mesh := uint32(0)
		if draw.Mesh.Valid() {
			resource := d.meshes.getRef(draw.Mesh)
			if resource == nil {
				return counts, nativeResourceError("mesh handle", draw.Mesh)
			}
			mesh = resource.native
		} else if !dynamic {
			return counts, errors.New("render: " + CompiledBackend.String() + " mesh draw has no geometry")
		}
		nativeDraw := C.OnixNativeMeshDraw3D{
			mesh:           C.uint32_t(mesh),
			first_index:    C.uint32_t(draw.FirstIndex),
			index_count:    C.uint32_t(draw.IndexCount),
			base_vertex:    C.int32_t(draw.BaseVertex),
			first_instance: C.uint32_t(draw.FirstInstance),
			instance_count: C.uint32_t(draw.InstanceCount),
		}
		if picking {
			d.draws3D = append(d.draws3D, nativeDraw)
			continue
		}
		if !draw.validMaterial() || !batch.validDeformation(draw) {
			return counts, errors.New("render: invalid mesh material or deformation")
		}
		counts.add(*draw)
		if draw.Shader.Valid() {
			shader, ok := d.shaders.Get(draw.Shader)
			if !ok {
				return counts, nativeResourceError("mesh shader handle", draw.Shader)
			}
			nativeDraw.shader = C.uint32_t(shader)
		} else {
			nativeDraw.variant = C.uint8_t(meshBuiltinVariant(batch, draw))
		}
		texture, ok := d.textures.Get(draw.Texture)
		if !ok {
			return counts, nativeResourceError("texture handle", draw.Texture)
		}
		nativeDraw.texture = C.uint32_t(texture)
		if draw.NormalTexture.Valid() {
			value, ok := d.textures.Get(draw.NormalTexture)
			if !ok {
				return counts, nativeResourceError("normal texture handle", draw.NormalTexture)
			}
			nativeDraw.normal_texture = C.uint32_t(value)
		}
		if draw.MetallicRoughnessTexture.Valid() {
			value, ok := d.textures.Get(draw.MetallicRoughnessTexture)
			if !ok {
				return counts, nativeResourceError("metallic roughness texture handle", draw.MetallicRoughnessTexture)
			}
			nativeDraw.metallic_roughness_texture = C.uint32_t(value)
		}
		for slot, handle := range draw.ExtraTextures(&batch.Lighting) {
			if handle.Valid() {
				value, ok := d.textures.Get(handle)
				if !ok {
					return counts, nativeResourceError("surface texture handle", handle)
				}
				nativeDraw.extra_textures[slot] = C.uint32_t(value)
			}
		}
		nativeDraw.alpha_mode = C.uint8_t(draw.AlphaMode)
		nativeDraw.blend_mode = C.uint8_t(draw.BlendMode)
		nativeDraw.deformation_index = C.uint32_t(draw.DeformationIndex)
		d.draws3D = append(d.draws3D, nativeDraw)
	}
	return counts, nil
}

// Keep error formatting outside the draw loops so it cannot enlarge their
// stack frames or instruction footprint on successful submissions.
//
//go:noinline
func nativeResourceError[R any](resource string, handle Handle[R]) error {
	return errors.New("render: invalid " + CompiledBackend.String() + " " + resource + " " + handle.String())
}

func (d *nativeDrawState) deformationLayout(handle MeshHandle) (meshDeformationLayout, bool) {
	mesh := d.meshes.getRef(handle)
	if mesh == nil {
		return meshDeformationLayout{}, false
	}
	return mesh.deformation, mesh.deformation.vertexCount != 0
}

func (d *nativeDrawState) setMeshDeformation(handle MeshHandle, descriptor MeshDeformationDescriptor, upload func(uint32, []uint32) error) error {
	mesh := d.meshes.getRef(handle)
	if mesh == nil {
		return errors.New("render: invalid mesh handle " + handle.String())
	}
	scratch := meshDeformationBuffers.get()
	defer meshDeformationBuffers.put(scratch)
	words, layout, err := packMeshDeformationStatic(scratch.data, descriptor)
	scratch.data = words
	if err != nil {
		return err
	}
	if err := upload(mesh.native, words); err != nil {
		return err
	}
	mesh.deformation = layout
	return nil
}

func (d *nativeDrawState) releaseScratch() {
	d.draws, d.draws3D, d.deformationWords, d.updates = nil, nil, nil, nil
	d.drawRetention, d.meshDrawRetention = scratchRetention{}, scratchRetention{}
	d.deformationRetention, d.updateRetention = scratchRetention{}, scratchRetention{}
}

func (d *nativeDrawState) scratchBytes() uint64 {
	return sliceCapacityBytes(d.draws) + sliceCapacityBytes(d.draws3D) + sliceCapacityBytes(d.deformationWords) + sliceCapacityBytes(d.updates)
}

func (d *nativeDrawState) packTextureUpdates(updates []TextureUpdate) (int, uint64, error) {
	d.updates = d.updateRetention.resetScratch(d.updates)
	var length int
	var uploadBytes uint64
	for _, update := range updates {
		native, ok := d.textures.Get(update.Texture)
		region := update.Region
		if !ok || !region.valid() || len(update.Pixels) == 0 {
			return 0, 0, errors.New("render: invalid GPU texture update")
		}
		// GPU buffer-to-image offsets must be aligned even for R8 payloads.
		offset := length
		if CompiledBackend != BackendMetal {
			offset = (offset + 3) &^ 3
		}
		if offset < length || len(update.Pixels) > int(^uint(0)>>1)-offset {
			return 0, 0, errors.New("render: GPU texture updates are too large")
		}
		length = offset + len(update.Pixels)
		uploadBytes += uint64(len(update.Pixels))
		d.updates = append(d.updates, C.OnixNativeTextureUpdate{
			texture:     C.uint32_t(native),
			x:           C.int32_t(region.X),
			y:           C.int32_t(region.Y),
			width:       C.uint32_t(region.Width),
			height:      C.uint32_t(region.Height),
			data_offset: C.uint64_t(offset),
			data_length: C.uint64_t(len(update.Pixels)),
		})
	}
	return length, uploadBytes, nil
}

func (d *nativeDrawState) copyTextureUpdates(dst []byte, updates []TextureUpdate) {
	for i, update := range updates {
		copy(dst[int(d.updates[i].data_offset):], update.Pixels)
	}
}

func (d *nativeDrawState) createTarget(desc RenderTargetDescriptor, create func() (C.uint32_t, C.uint32_t), failure func(string) error) (RenderTargetHandle, TextureHandle, error) {
	if err := desc.Validate(); err != nil {
		return RenderTargetHandle{}, TextureHandle{}, err
	}
	target, color := create()
	if target == 0 || color == 0 {
		return RenderTargetHandle{}, TextureHandle{}, failure("create render target")
	}
	texture := d.textures.Insert(uint32(color))
	return d.targets.Insert(nativeRenderTarget{native: uint32(target), color: texture}), texture, nil
}

func (d *nativeDrawState) resizeTarget(handle RenderTargetHandle, desc RenderTargetDescriptor, resize func(C.uint32_t) C.uint32_t, failure func(string) error) (TextureHandle, error) {
	if err := desc.Validate(); err != nil {
		return TextureHandle{}, err
	}
	target := d.targets.getRef(handle)
	if target == nil {
		return TextureHandle{}, nativeResourceError("render target handle", handle)
	}
	color := resize(C.uint32_t(target.native))
	if color == 0 {
		return TextureHandle{}, failure("resize render target")
	}
	d.textures.Remove(target.color)
	target.color = d.textures.Insert(uint32(color))
	return target.color, nil
}

func (d *nativeDrawState) destroyTarget(handle RenderTargetHandle, destroy func(C.uint32_t) error) error {
	target := d.targets.getRef(handle)
	if target == nil {
		return nativeResourceError("render target handle", handle)
	}
	if err := destroy(C.uint32_t(target.native)); err != nil {
		return err
	}
	d.textures.Remove(target.color)
	d.targets.Remove(handle)
	return nil
}
