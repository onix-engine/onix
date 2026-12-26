//go:build wechat

package render

import (
	"syscall/js"
	"testing"

	"github.com/onix-engine/onix/internal/webgljs"
)

// The Node test runner doesn't load game.js. Install its factories before
// simulating WeChat's restriction on the Function constructor.
func init() {
	if js.Global().Get("__onixTextureBatch").IsUndefined() {
		js.Global().Get("Function").New(webgljs.WeChat).Invoke()
	}
}

func TestWeChatImageUpload(t *testing.T) {
	gl := js.Global().Get("Function").New(`return {
		deleted: 0, mipmaps: 0, createTexture() {return {}},
		deleteTexture(){this.deleted++}, bindTexture(){}, texParameteri(){},
		texImage2D(...args) {
			if(this.fail) throw Error("unsupported source");
			this.valid = args.length === 6 && args[5].width === 32;
		},
		generateMipmap(){this.mipmaps++}, getError(){return this.error || 0}
	}`).Invoke()
	d := webGL2Driver{gl: gl}
	desc := TextureDescriptor{Width: 32, Height: 32, Filter: TextureFilterLinearMipmapLinear}
	image := webGLObject("width", 32, "height", 32)
	gl.Set("fail", true)
	if d.CreateImageTexture(desc, image).Valid() || gl.Get("deleted").Int() != 1 {
		t.Fatal("exception leaked a native texture")
	}
	gl.Set("fail", false)
	gl.Set("error", 1282)
	if d.CreateImageTexture(desc, image).Valid() || gl.Get("deleted").Int() != 2 {
		t.Fatal("GL error leaked a native texture")
	}
	gl.Set("error", 0)
	if !d.CreateImageTexture(desc, image).Valid() || !gl.Get("valid").Bool() || gl.Get("mipmaps").Int() != 2 {
		t.Fatal("image upload failed after fallback")
	}
}

func TestWeChatWebGLStaticFactories(t *testing.T) {
	global := js.Global()
	check := func(t *testing.T, batch bool) {
		t.Helper()
		d, stats := newWebGLUploadDriver()
		// A constructor that returns a non-callable object used to panic in Invoke.
		defer global.Set("Function", global.Get("Function"))
		global.Set("Function", global.Get("Object"))
		texture := d.insertTexture(webGLTexture{value: webGLObject(), format: TextureFormatR8})
		updates := make([]TextureUpdate, 26)
		for i := range updates {
			updates[i] = TextureUpdate{Texture: texture, Region: TextureRegion{X: i, Width: 1, Height: 1}, Pixels: []byte{byte(i)}}
		}
		if err := d.UpdateTextures(updates); err != nil {
			t.Fatal(err)
		}
		if uploads := stats.Get("uploads").Int(); uploads != len(updates) || (d.textureBatchCall.Type() == js.TypeFunction) != batch {
			t.Fatalf("batch=%v: got %d uploads, helper type %v", batch, uploads, d.textureBatchCall.Type())
		}
		if err := d.ensureMeshDrawHelper(); (err == nil) != batch {
			t.Fatalf("batch=%v: mesh helper error = %v", batch, err)
		}
	}
	t.Run("static", func(t *testing.T) { check(t, true) })
	t.Run("incomplete loader", func(t *testing.T) {
		defer global.Set("__onixTextureBatch", global.Get("__onixTextureBatch"))
		defer global.Set("__onixMeshDraw", global.Get("__onixMeshDraw"))
		global.Set("__onixTextureBatch", webGLObject())
		global.Set("__onixMeshDraw", js.Undefined())
		check(t, false)
	})
}
