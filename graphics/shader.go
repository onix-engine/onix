package graphics

import "github.com/onix-engine/onix/render"

type meshShaderDriver interface {
	render.Driver
	render.MeshShaderDriver
}

var meshShaderOps = shaderResourceOps[render.MeshShaderResource, meshShaderDriver]{
	kind:        "mesh",
	unsupported: "graphics: current renderer does not support custom mesh shaders",
	disposed:    "graphics: mesh shader is disposed",
	create:      meshShaderDriver.CreateMeshShader,
	destroy:     meshShaderDriver.DestroyMeshShader,
}

// MeshShader owns a user-defined 3D shader and recreates its native pipeline
// when the installed render device changes.
type MeshShader = shaderResource[render.MeshShaderResource, meshShaderDriver]

func NewMeshShader(descriptor render.ShaderDescriptor) (*MeshShader, error) {
	return newShaderResource(descriptor, &meshShaderOps)
}
