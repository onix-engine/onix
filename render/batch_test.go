package render

import (
	"math"
	"testing"
)

type batchTestMesh int

func (m batchTestMesh) indexLimit() int { return int(m) }

func TestSpriteBatchChecksResourcesAndReusesInstances(t *testing.T) {
	var textures GenerationPool[TextureResource, int]
	var shaders GenerationPool[Material2DShaderResource, int]
	var scratch pooledBuffer[byte]
	texture, extra, shader := textures.Insert(1), textures.Insert(2), shaders.Insert(3)
	batch := SpriteBatch{
		Instances: make([]Instance2D, 3),
		Draws: []SpriteDraw{
			{Texture: texture, FirstInstance: 1, InstanceCount: 2},
			{Texture: texture, AdditionalTextures: [3]TextureHandle{extra}, Shader: shader, InstanceCount: 1},
		},
	}
	pack := func() error {
		count, err := packSpriteBatch(&scratch, &batch, &textures, &shaders)
		if err == nil && (count != 3 || len(scratch.data) != int(spriteInstanceOffset(2*uint64(spriteInstanceStride(false)), batch.Draws[1]))+int(spriteInstanceStride(true))) {
			t.Fatalf("packed %d sprites in %d bytes", count, len(scratch.data))
		}
		return err
	}
	if n := testing.AllocsPerRun(100, func() {
		if err := pack(); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Fatalf("warm sprite packing allocated %g times", n)
	}
	batch.Draws[0].FirstInstance = math.MaxUint32
	if pack() == nil {
		t.Fatal("accepted overflowing sprite range")
	}
	batch.Draws[0].FirstInstance = 1
	textures.Remove(extra)
	if pack() == nil {
		t.Fatal("accepted stale additional texture")
	}
	batch.Draws[1].AdditionalTextures[0] = TextureHandle{}
	shaders.Remove(shader)
	if pack() == nil {
		t.Fatal("accepted stale shader")
	}
}

func TestMeshBatchValidatesGeometryAndMaterialInOnePass(t *testing.T) {
	var meshes GenerationPool[MeshResource, batchTestMesh]
	var textures GenerationPool[TextureResource, int]
	var shaders GenerationPool[MeshShaderResource, int]
	mesh, texture, shader := meshes.Insert(4), textures.Insert(1), shaders.Insert(2)
	batch := MeshBatch3D{
		Instances: make([]Instance3D, 3),
		Vertices:  make([]Vertex3D, 3), Indices: []uint32{0, 1, 2},
		Draws: []MeshDraw3D{
			{Mesh: mesh, Texture: texture, Shader: shader, FirstIndex: 1, IndexCount: 3, FirstInstance: 1, InstanceCount: 2},
			{Texture: texture, IndexCount: 3, InstanceCount: 1},
		},
	}
	validate := func(picking bool) error {
		counts, err := validateMeshBatch(&batch, picking, &meshes, &textures, &shaders)
		if err == nil && !picking && counts != (meshDrawStatistics{instances: 3, vertices: 9, triangles: 3}) {
			t.Fatalf("incorrect mesh counts %+v", counts)
		}
		return err
	}
	if n := testing.AllocsPerRun(100, func() {
		if err := validate(false); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Fatalf("warm mesh validation allocated %g times", n)
	}
	draw := &batch.Draws[0]
	draw.FirstIndex = math.MaxUint32
	if validate(true) == nil {
		t.Fatal("accepted overflowing index range")
	}
	draw.FirstIndex = 1
	draw.DeformationIndex = 1
	if validate(false) == nil {
		t.Fatal("accepted a missing deformation")
	}
	draw.DeformationIndex = 0
	shaders.Remove(shader)
	if validate(false) == nil {
		t.Fatal("accepted stale shader")
	}
	draw.Shader = MeshShaderHandle{}
	textures.Remove(texture)
	if validate(false) == nil {
		t.Fatal("accepted stale texture")
	}
	if err := validate(true); err != nil {
		t.Fatalf("picking resolved material resources: %v", err)
	}
	batch.Indices = nil
	if validate(true) == nil {
		t.Fatal("accepted partial dynamic geometry")
	}
	batch.Vertices = nil
	if validate(true) == nil {
		t.Fatal("accepted missing dynamic geometry")
	}
}
