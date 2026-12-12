package editor

import (
	"runtime"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/window"
)

func (a *ModuleEditor) renderWindowBorder(context *ecs.SystemContext) error {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		return nil
	}
	c := graphics.CanvasFor(context.World)
	if c == nil {
		return nil
	}
	width, height := c.Size()
	c.ResetViewMatrix()
	c.ResetProjectionMatrix()
	c.DrawShapeMatrices(mgl32.Scale3D(width, height, 1), mgl32.Ident3(), width, height,
		render.ShapeRoundedRect, graphics.ColorRGBA{}, editorTheme.panelBorder, float32(window.DefaultCornerRadius), 1, 1)
	return nil
}
