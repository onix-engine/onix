package render3d

import (
	"errors"
	"math"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/render"
)

// SSAOSettings controls screen-space ambient occlusion for a single camera.
// Radius and Bias are world distances. ResolutionScale is 0.25–1; Samples
// selects an 8, 16 or 32 tap spiral. The zero value disables the prepass.
type SSAOSettings struct {
	Enabled         bool
	Radius          float32
	Bias            float32
	Strength        float32
	ResolutionScale float32
	Samples         int
}

func NewSSAOSettings() SSAOSettings {
	return SSAOSettings{Enabled: true, Radius: .5, Bias: .025, Strength: 1, ResolutionScale: .5, Samples: 16}
}

func (s SSAOSettings) Validate() error {
	if !s.Enabled {
		return nil
	}
	for _, v := range [...]float32{s.Radius, s.Bias, s.Strength, s.ResolutionScale} {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return errors.New("SSAO settings must be finite")
		}
	}
	if s.Radius <= 0 || s.Bias < 0 || s.Bias >= s.Radius || s.Strength < 0 || s.Strength > 4 || s.ResolutionScale < .25 || s.ResolutionScale > 1 {
		return errors.New("SSAO requires radius > bias >= 0, strength in [0,4] and resolution scale in [0.25,1]")
	}
	if s.Samples != 8 && s.Samples != 16 && s.Samples != 32 {
		return errors.New("SSAO samples must be 8, 16 or 32")
	}
	return nil
}

// NoAmbientOcclusion excludes first-person meshes and effects from the
// depth prepass and from receiving screen-space ambient occlusion.
type NoAmbientOcclusion struct{}

func setupViewSSAO3D(view *renderView3D, settings SSAOSettings) error {
	if !settings.Enabled || settings.Strength == 0 {
		if view.occlusion != nil {
			err := view.occlusion.frame.Target.Dispose()
			view.occlusion = nil
			return err
		}
		return nil
	}
	matrix := view.frame.Camera.viewProjection
	if view.fxaaActive {
		matrix = view.frame.Camera.screenProjection
	}
	inverse, err := view.inverseProjection(matrix)
	if err != nil {
		return err
	}
	width := max(1, int(math.Ceil(float64(view.frame.Viewport.Width)*float64(settings.ResolutionScale))))
	height := max(1, int(math.Ceil(float64(view.frame.Viewport.Height)*float64(settings.ResolutionScale))))
	pass := view.occlusion
	if pass == nil {
		pass = &renderView3D{}
	}
	if err := pass.ensureTarget(width, height, render.RenderTargetDepth); err != nil {
		return err
	}
	view.occlusion = pass
	pass.frame.Camera, pass.frame.Mode = view.frame.Camera, render.RenderViewLit
	pass.frame.Camera.viewProjection = matrix
	pass.frame.Viewport = render.Rect{Width: int32(width), Height: int32(height)}
	pass.frame.Clear = render.RenderTargetClear{ClearColor: true, ClearDepth: true}
	pass.ground = view.ground
	pass.lighting = render.MeshLighting{Params: [4]float32{1, 2}}
	view.lighting.OcclusionInverseProjection = [16]float32(inverse)
	view.lighting.OcclusionParams = [4]float32{settings.Radius, settings.Bias, settings.Strength, float32(settings.Samples)}
	view.occlusionActive = true
	return nil
}

func renderViewSSAO3D(canvas *graphics.Canvas2D, state *World, view *renderView3D) error {
	pass := view.occlusion
	pass.opaque.items = view.opaque.items
	if err := render3DView(canvas, state, pass); err != nil {
		return err
	}
	texture, err := pass.frame.Target.DepthTextureFor(canvas.Device())
	if err != nil {
		return err
	}
	view.lighting.OcclusionTexture = texture
	return nil
}
