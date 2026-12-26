//go:build wechat

package render

import "syscall/js"

// CreateImageTexture uses WebGL's six-argument native image overload. Some
// WeChat bridges reject the source with a JS exception, others set a GL error.
func (d *webGL2Driver) CreateImageTexture(desc TextureDescriptor, image js.Value) (handle TextureHandle) {
	texture := d.gl.Call("createTexture")
	if !texture.Truthy() {
		return TextureHandle{}
	}
	defer func() {
		if cause := recover(); cause != nil {
			if _, ok := cause.(js.Error); !ok {
				panic(cause)
			}
		}
		if !handle.Valid() {
			d.gl.Call("deleteTexture", texture)
			d.boundTexture = js.Null()
		}
	}()
	d.bindTexture(texture)
	d.setTextureParameters(desc.Filter, desc.WrapU, desc.WrapV)
	d.gl.Call("texImage2D", webGLTexture2D, 0, webGLRGBA, webGLRGBA, webGLUnsignedByte, image)
	if desc.Filter == TextureFilterLinearMipmapLinear {
		d.gl.Call("generateMipmap", webGLTexture2D)
	}
	if d.gl.Call("getError").Int() != 0 {
		return TextureHandle{}
	}
	d.recordTextureUploadStatistics(1, uint64(desc.Width)*uint64(desc.Height)*4)
	return d.insertTexture(webGLTexture{value: texture, filter: desc.Filter, format: desc.Format})
}
