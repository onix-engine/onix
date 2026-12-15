package render3d

import (
	"errors"
	"math"

	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

// SSAO and SSR can share an inverse when both use the same viewport projection.
func (view *renderView3D) inverseProjection(matrix mgl32.Mat4) (mgl32.Mat4, error) {
	if view.occlusionActive && view.occlusion.frame.Camera.viewProjection == matrix {
		return mgl32.Mat4(view.lighting.OcclusionInverseProjection), nil
	}
	if det := matrix.Det(); det == 0 || math.IsNaN(float64(det)) || math.IsInf(float64(det), 0) {
		return mgl32.Mat4{}, errors.New("ecs: screen-space effects require an invertible camera projection")
	}
	return matrix.Inv(), nil
}

// Each pass keeps the same target format across viewport resizes.
func (pass *renderView3D) ensureTarget(width, height int, format render.RenderTargetColorFormat) error {
	if pass.frame.Target != nil {
		pass.frame.Target.Resize(width, height)
		return nil
	}
	target, err := render.NewRenderTarget(render.RenderTargetDescriptor{Width: width, Height: height, ColorFormat: format, Depth: true})
	if err != nil {
		return err
	}
	pass.frame.Target = target
	pass.geometry = make(map[meshGeometryKey3D]meshGeometry3D)
	return nil
}

func disposeViewTargets3D(view *renderView3D) error {
	var targets [5]*render.RenderTarget
	if view.shadow != nil {
		targets[0] = view.shadow.target
	}
	if view.occlusion != nil {
		targets[1] = view.occlusion.frame.Target
	}
	if view.reflection != nil {
		targets[2] = view.reflection.depth.frame.Target
		targets[3] = view.reflection.radiance.frame.Target
	}
	if view.fxaa != nil {
		targets[4] = view.fxaa.target
	}
	return disposeTargets3D(targets[:]...)
}

func disposeTargets3D(targets ...*render.RenderTarget) error {
	var first error
	for _, target := range targets {
		if target != nil {
			if err := target.Dispose(); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}
