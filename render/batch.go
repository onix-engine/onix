package render

import "errors"

func validDrawRange(first, count uint32, length int) bool {
	return count != 0 && uint64(first)+uint64(count) <= uint64(length)
}

func (draw *SpriteDraw) validInstances(n int) bool {
	return validDrawRange(draw.FirstInstance, draw.InstanceCount, n)
}
func (draw *MeshDraw3D) validInstances(n int) bool {
	return validDrawRange(draw.FirstInstance, draw.InstanceCount, n)
}
func (draw *MeshDraw3D) validMaterial() bool {
	return draw.AlphaMode <= 2 && draw.BlendMode <= MeshBlendScreen
}
func (batch *MeshBatch3D) validDeformation(draw *MeshDraw3D) bool {
	index := draw.DeformationIndex
	return index == 0 || index <= uint32(len(batch.Deformations)) && draw.Mesh.Valid() && draw.Mesh == batch.Deformations[index-1].Mesh
}

// GL and WebGPU upload a compact instance stream before submitting the draws.
func packSpriteBatch[T, S any](scratch *pooledBuffer[byte], batch *SpriteBatch, textures *GenerationPool[TextureResource, T], shaders *GenerationPool[Material2DShaderResource, S]) (uint64, error) {
	scratch.data = scratch.data[:0]
	var sprites uint64
	for _, draw := range batch.Draws {
		if !draw.validInstances(len(batch.Instances)) {
			return 0, errors.New("render: invalid sprite draw range")
		}
		if textures.getRef(draw.Texture) == nil {
			return 0, errors.New("render: invalid sprite texture " + draw.Texture.String())
		}
		for _, texture := range draw.AdditionalTextures {
			if texture.Valid() && textures.getRef(texture) == nil {
				return 0, errors.New("render: invalid sprite texture " + texture.String())
			}
		}
		if draw.Shader.Valid() && shaders.getRef(draw.Shader) == nil {
			return 0, errors.New("render: invalid Material2D shader " + draw.Shader.String())
		}
		sprites += uint64(draw.InstanceCount)
		scratch.data = appendSpriteDrawInstances(scratch.data, batch.Instances, draw)
	}
	return sprites, nil
}

func (batch *MeshBatch3D) dynamicGeometry() (bool, error) {
	if (len(batch.Vertices) == 0) != (len(batch.Indices) == 0) {
		return false, errors.New("render: incomplete dynamic mesh data")
	}
	return len(batch.Vertices) != 0, nil
}

// Picking reads only geometry. The material pass also verifies its bindings
// and counts primitives during the same traversal.
func validateMeshBatch[M interface{ indexLimit() int }, T, S any](batch *MeshBatch3D, picking bool, meshes *GenerationPool[MeshResource, M], textures *GenerationPool[TextureResource, T], shaders *GenerationPool[MeshShaderResource, S]) (meshDrawStatistics, error) {
	var counts meshDrawStatistics
	dynamic, err := batch.dynamicGeometry()
	if err != nil {
		return counts, err
	}
	for i := range batch.Draws {
		draw := &batch.Draws[i]
		indexCount := len(batch.Indices)
		if draw.Mesh.Valid() {
			mesh, ok := meshes.Get(draw.Mesh)
			if !ok {
				return counts, errors.New("render: invalid mesh handle " + draw.Mesh.String())
			}
			indexCount = mesh.indexLimit()
		} else if !dynamic {
			return counts, errors.New("render: mesh draw has no geometry")
		}
		if !validDrawRange(draw.FirstIndex, draw.IndexCount, indexCount) || !draw.validInstances(len(batch.Instances)) || CompiledBackend != BackendWebGPU && draw.BaseVertex != 0 {
			return counts, errors.New("render: invalid mesh draw range")
		}
		if picking {
			continue
		}
		if !draw.validMaterial() || !batch.validDeformation(draw) {
			return counts, errors.New("render: invalid mesh material or deformation")
		}
		if textures.getRef(draw.Texture) == nil {
			return counts, errors.New("render: invalid mesh texture " + draw.Texture.String())
		}
		if draw.NormalTexture.Valid() && textures.getRef(draw.NormalTexture) == nil {
			return counts, errors.New("render: invalid normal texture " + draw.NormalTexture.String())
		}
		if draw.MetallicRoughnessTexture.Valid() && textures.getRef(draw.MetallicRoughnessTexture) == nil {
			return counts, errors.New("render: invalid metallic roughness texture " + draw.MetallicRoughnessTexture.String())
		}
		if draw.Shader.Valid() && shaders.getRef(draw.Shader) == nil {
			return counts, errors.New("render: invalid mesh shader " + draw.Shader.String())
		}
		counts.add(*draw)
	}
	return counts, nil
}
