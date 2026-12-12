package render

import (
	"strconv"
)

type TextureResource struct{}
type MeshResource struct{}
type MeshShaderResource struct{}
type Material2DShaderResource struct{}
type RenderTargetResource struct{}

// ShaderResource identifies a GPU resource created by a shader driver.
type ShaderResource interface {
	MeshShaderResource | Material2DShaderResource
}

// Handle is a typed GPU resource reference.
type Handle[T any] struct {
	id         uint32
	generation uint32
}

func NewHandle[T any](id, generation uint32) Handle[T] {
	return Handle[T]{id: id, generation: generation}
}

func (h Handle[T]) Valid() bool { return h.id != 0 }

func (h Handle[T]) ID() uint32 { return h.id }

func (h Handle[T]) Generation() uint32 { return h.generation }

func (h Handle[T]) String() string {
	return strconv.FormatUint(uint64(h.id), 10) + ":" + strconv.FormatUint(uint64(h.generation), 10)
}

type TextureHandle = Handle[TextureResource]
type MeshHandle = Handle[MeshResource]
type MeshShaderHandle = Handle[MeshShaderResource]
type Material2DShaderHandle = Handle[Material2DShaderResource]
type RenderTargetHandle = Handle[RenderTargetResource]
