//go:build (cgo && (onix_opengl || (linux && !android && !openharmony && !onix_vulkan)) && !ios && (windows || linux || darwin || android)) || (js && wasm && (wechat || harmonyos || onix_webgl) && !onix_directx && !onix_metal && !onix_vulkan && !onix_opengl && !onix_webgpu)

package render

import _ "embed"

//go:embed shaders/gles_sprite_multi.vert
var spriteMultiVertexGLSL string

//go:embed shaders/gles_sprite_multi.frag
var spriteMultiFragmentGLSL string

//go:embed shaders/gles_sprite.vert
var glesSpriteVertex string

//go:embed shaders/gles_shape.vert
var glesShapeVertex string

//go:embed shaders/gles_picking.vert
var glesPickingVertex string

//go:embed shaders/gles_picking.frag
var glesPickingFragment string

//go:embed shaders/gles_shape.frag
var glesShapeFragment string

//go:embed shaders/gles_mesh.compact.vert
var glesMeshVertex string

//go:embed shaders/gles_mesh.frag
var glesMeshFragment string

//go:embed shaders/gles_mesh_unlit.frag
var glesMeshUnlitFragment string

//go:embed shaders/gles_mesh_depth.frag
var glesMeshDepthFragment string

//go:embed shaders/gles_mesh_basic.frag
var glesMeshBasicFragment string

func glMeshFragment(variant int) string {
	return [meshVariantCount]string{glesMeshFragment, glesMeshUnlitFragment, glesMeshDepthFragment, glesMeshBasicFragment}[variant]
}
