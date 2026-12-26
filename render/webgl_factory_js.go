//go:build !wechat && (harmonyos || onix_webgl)

package render

import (
	"syscall/js"

	"github.com/onix-engine/onix/internal/webgljs"
)

const webGLOrphanInstances = true

func webGLTextureBatchFactory() js.Value {
	return js.Global().Get("Function").New("gl", "textures", webgljs.TextureBatch)
}

func webGLMeshDrawFactory() js.Value {
	return js.Global().Get("Function").New("gl", "textures", "stride", webgljs.MeshDraw)
}
