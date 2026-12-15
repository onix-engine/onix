//go:build openharmony && cgo

package window

import "github.com/onix-engine/onix/render"

func SetNativeSurface(surface uintptr, width, height int) error {
	if surface == 0 || width <= 0 || height <= 0 {
		return nil
	}
	driver, err := render.NewVulkanDriver(render.NativeSurface{
		Kind: render.NativeSurfaceOHOS, Window: surface, Width: width, Height: height,
	})
	if err != nil {
		return err
	}
	return attachNativeSurface(surface, width, height, driver)
}
