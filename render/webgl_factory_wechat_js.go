//go:build wechat

package render

import "syscall/js"

func webGLTextureBatchFactory() js.Value {
	return js.Global().Get("__onixTextureBatch")
}

func webGLMeshDrawFactory() js.Value {
	return js.Global().Get("__onixMeshDraw")
}
