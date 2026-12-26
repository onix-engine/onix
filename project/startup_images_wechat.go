//go:build wechat

package project

import (
	"encoding/hex"
	"syscall/js"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/render"
)

type startupImages struct {
	device *render.Device
}

// BindStartupImages allows foreground module creation to use the launcher's
// cached images. Background preloaders continue to use the CPU decoder.
func (s *startupImages) BindStartupImages(world *ecs.World) {
	s.device = graphics.DeviceFor(world)
}

func (s *startupImages) startupTexture(key textureResourceKey) *graphics.Texture {
	if s.device == nil || key.options.Usage != graphics.ResourceUsageGPU || key.options.PremultiplyAlpha || key.options.SRGB {
		return nil
	}
	images := js.Global().Get("__onixStartupImages")
	if !images.Truthy() {
		return nil
	}
	id := hex.EncodeToString(key.content[:])
	image := images.Get(id)
	if !image.Truthy() {
		return nil
	}
	images.Delete(id)
	texture := graphics.CreateWeChatImageTexture(s.device, image, key.options)
	if texture == nil {
		js.Global().Get("console").Call("warn", "[Onix] native texture upload failed, decoding in Go")
	}
	return texture
}
