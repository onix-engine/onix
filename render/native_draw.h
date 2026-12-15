#ifndef ONIX_NATIVE_DRAW_H
#define ONIX_NATIVE_DRAW_H

#include <stdint.h>
#include <stddef.h>
#include <string.h>

enum { ONIX_TARGET_DEPTH = 3 }; // RenderTargetDepth in target.go
enum { ONIX_SPRITE_COMPACT_BYTES = 100, ONIX_SPRITE_CUSTOM_BYTES = 132 };

static size_t onix_sprite_stride(uint32_t shader) {
	return shader ? ONIX_SPRITE_CUSTOM_BYTES : ONIX_SPRITE_COMPACT_BYTES;
}

// Pack directly into mapped upload storage: no additional CPU staging buffer.
static void onix_sprite_copy(void *destination, const void *source, uint32_t count, uint32_t shader) {
	if (shader) {
		memcpy(destination, source, (size_t)count * ONIX_SPRITE_CUSTOM_BYTES);
		return;
	}
	uint8_t *dst = destination;
	const uint8_t *src = source;
	for (uint32_t index = 0; index < count; index++, dst += ONIX_SPRITE_COMPACT_BYTES, src += ONIX_SPRITE_CUSTOM_BYTES) {
		memcpy(dst, src, 64);
		memcpy(dst + 64, src + 96, 36);
	}
}

static inline unsigned onix_index_stride(const uint32_t *indices, uint32_t count, uint32_t max_index) {
	for (uint32_t i = 0; i < count; i++)
		if (indices[i] > max_index) return 4;
	return 2;
}

static inline void onix_copy_indices(void *dst, const uint32_t *indices, uint32_t count, unsigned stride) {
	if (stride == 4) {
		memcpy(dst, indices, (size_t)count * 4);
	} else {
		uint16_t *out = dst;
		for (uint32_t i = 0; i < count; i++) out[i] = (uint16_t)indices[i];
	}
}

typedef struct {
	float model[16];
	float base_color[4];
	float emissive_metallic[4];
	float material[4];
	float uv_transform[4];
	float custom[4][4];
} OnixNativeInstance3D;

enum { ONIX_MESH_FULL, ONIX_MESH_UNLIT, ONIX_MESH_DEPTH, ONIX_MESH_BASIC, ONIX_MESH_VARIANT_COUNT };

typedef struct {
	float model[6];
	float texture_model[6];
	float color[4];
	float custom[4][4];
	float texture_slot;
} OnixNativeInstance;

typedef struct {
	float model[6];
	float local_model[6];
	float fill[4];
	float border[4];
	float params[4];
	uint32_t kind;
} OnixNativeShapeInstance;

typedef struct {
	uint32_t texture;
	int32_t x;
	int32_t y;
	uint32_t width;
	uint32_t height;
	uint64_t data_offset;
	uint64_t data_length;
} OnixNativeTextureUpdate;

/* These values mirror render.TextureFormat so the driver can pass the Go enum
 * straight through. Block-compressed entries start at BC1 and are contiguous,
 * which is what onix_vk_texture_format_is_compressed relies on. */
#define ONIX_TEXTURE_FORMAT_RGBA8 0
#define ONIX_TEXTURE_FORMAT_R8 1
#define ONIX_TEXTURE_FORMAT_SRGBA8 2
#define ONIX_TEXTURE_FORMAT_BC1 3
#define ONIX_TEXTURE_FORMAT_BC1_SRGB 4
#define ONIX_TEXTURE_FORMAT_BC3 5
#define ONIX_TEXTURE_FORMAT_BC3_SRGB 6
#define ONIX_TEXTURE_FORMAT_BC4 7
#define ONIX_TEXTURE_FORMAT_BC5 8
#define ONIX_TEXTURE_FORMAT_BC7 9
#define ONIX_TEXTURE_FORMAT_BC7_SRGB 10
#define ONIX_TEXTURE_FORMAT_ASTC_4X4 11
#define ONIX_TEXTURE_FORMAT_ASTC_4X4_SRGB 12
#define ONIX_TEXTURE_FORMAT_COUNT 13

typedef struct {
	float position[3];
	float normal[3];
	float uv[2];
	float tangent[4];
} OnixNativeVertex3D;

// Shared CPU draw records consumed directly by native backends.
typedef struct {
	uint32_t shader;
	uint32_t texture;
	uint32_t additional_textures[3];
	uint32_t first_instance;
	uint32_t instance_count;
} OnixNativeSpriteDraw;

typedef struct {
	uint32_t mesh;
	uint32_t shader;
	uint32_t texture;
	uint32_t normal_texture;
	uint32_t metallic_roughness_texture;
	uint32_t extra_textures[13];
	uint32_t first_index;
	uint32_t index_count;
	int32_t base_vertex;
	uint32_t first_instance;
	uint32_t instance_count;
	uint32_t deformation_index;
	uint8_t alpha_mode;
	uint8_t blend_mode;
	uint8_t variant;
} OnixNativeMeshDraw3D;

typedef struct {
	float view_projection[16];
	float camera_position[4];
	float ambient_light[4];
	float draw_params[4];
	float reserved[4];
	float light_position[64];
	float light_directions[64];
	float light_colors[64];
	float light_params[64];
	float light_meta[4];
	float lighting[12];
	float light_right[64];
	float light_up[64];
	float shadow_matrices[256];
	float shadow_rects[64];
	float shadow_params[64];
	float light_shadows[64];
	float occlusion_inverse[16];
} OnixNativeMeshUniforms;

#endif
