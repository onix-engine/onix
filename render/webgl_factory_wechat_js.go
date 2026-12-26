//go:build wechat

package render

import "syscall/js"

// Keep the frames-in-flight buffers on WeChat. Replacing their entire
// backing store on every batch puts pressure on the native GL bridge.
const webGLOrphanInstances = false

func webGLTextureBatchFactory() js.Value {
	return js.Global().Get("__onixTextureBatch")
}

func webGLMeshDrawFactory() js.Value {
	return js.Global().Get("__onixMeshDraw")
}
