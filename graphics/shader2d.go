package graphics

import "github.com/onix-engine/onix/render"

type material2DShaderDriver interface {
	render.Driver
	render.Material2DShaderDriver
}

var material2DShaderOps = shaderResourceOps[render.Material2DShaderResource, material2DShaderDriver]{
	kind:        "Material2D",
	unsupported: "graphics: current renderer does not support Material2D shaders",
	disposed:    "graphics: Material2D shader is disposed",
	create:      material2DShaderDriver.CreateMaterial2DShader,
	destroy:     material2DShaderDriver.DestroyMaterial2DShader,
}

// Material2DShader owns a user-defined sprite pipeline and recreates it when
// the installed render device changes.
type Material2DShader = shaderResource[render.Material2DShaderResource, material2DShaderDriver]

func NewMaterial2DShader(descriptor render.ShaderDescriptor) (*Material2DShader, error) {
	return newShaderResource(descriptor, &material2DShaderOps)
}
