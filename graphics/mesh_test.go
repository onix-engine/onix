package graphics

import (
	"fmt"
	"testing"

	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

func TestPrimitiveMeshesHaveValidBoundsAndIndices(t *testing.T) {
	for name, mesh := range map[string]*Mesh{
		"cube": CubeMesh(2), "plane": PlaneMesh(4), "sphere": UVSphereMesh(1, 16, 8),
	} {
		if mesh == nil || len(mesh.Vertices) == 0 || len(mesh.Indices) == 0 {
			t.Fatalf("%s mesh is empty", name)
		}
		if mesh.Bounds.Radius <= 0 {
			t.Fatalf("%s mesh has invalid bounds: %+v", name, mesh.Bounds)
		}
		for _, index := range mesh.Indices {
			if int(index) >= len(mesh.Vertices) {
				t.Fatalf("%s index %d exceeds vertex count %d", name, index, len(mesh.Vertices))
			}
		}
	}
}

func TestMeshDeformationReusesVerticesForMorphAndSkin(t *testing.T) {
	mesh, err := NewMesh([]render.Vertex3D{
		{Position: [3]float32{0, 0, 0}, Normal: [3]float32{0, 1, 0}},
		{Position: [3]float32{1, 0, 0}, Normal: [3]float32{0, 1, 0}},
		{Position: [3]float32{0, 0, 1}, Normal: [3]float32{0, 1, 0}},
	}, []uint32{0, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	mesh.MorphTargets = []MorphTarget{{PositionDelta: [][3]float32{{0, 1, 0}, {0, 1, 0}, {0, 1, 0}}}}
	mesh.Skin = []SkinVertex{
		{Joints: [4]uint32{0}, Weights: [4]float32{1}, Active: true},
		{Joints: [4]uint32{0}, Weights: [4]float32{1}, Active: true},
		{Joints: [4]uint32{0}, Weights: [4]float32{1}, Active: true},
	}
	joints := []mgl32.Mat4{mgl32.Translate3D(2, 0, 0)}
	vertices, err := mesh.DeformVertices(nil, []float32{0.5}, joints)
	if err != nil {
		t.Fatal(err)
	}
	if got := vertices[0].Position; got != [3]float32{2, 0.5, 0} {
		t.Fatalf("deformed position = %v", got)
	}
	allocations := testing.AllocsPerRun(100, func() {
		vertices, err = mesh.DeformVertices(vertices, []float32{0.5}, joints)
	})
	if err != nil || allocations != 0 {
		t.Fatalf("deformation allocations = %v, err=%v", allocations, err)
	}
}

func TestMeshGPUDeformationKeepsInactiveSkinVerticesUnskinned(t *testing.T) {
	mesh, err := NewMesh([]render.Vertex3D{
		{Position: [3]float32{0, 0, 0}},
		{Position: [3]float32{1, 0, 0}},
		{Position: [3]float32{0, 1, 0}},
	}, []uint32{0, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	mesh.Skin = []SkinVertex{
		{Joints: [4]uint32{0}, Weights: [4]float32{1}, Active: true},
		{Joints: [4]uint32{3}, Weights: [4]float32{1}},
		{Joints: [4]uint32{0}, Weights: [4]float32{1}, Active: true},
	}
	skin, _, err := mesh.GPUDeformationData()
	if err != nil {
		t.Fatal(err)
	}
	if skin[0].Weights[0] != 1 || skin[1] != (render.MeshSkinVertex{}) || skin[2].Weights[0] != 1 {
		t.Fatalf("GPU skin data = %+v", skin)
	}
	allocations := testing.AllocsPerRun(100, func() {
		skin, _, err = mesh.GPUDeformationData()
	})
	if err != nil || allocations != 0 {
		t.Fatalf("cached GPU deformation allocations = %v, err=%v", allocations, err)
	}
}

func TestNewMeshRejectsInvalidIndices(t *testing.T) {
	_, err := NewMesh(CubeMesh(1).Vertices[:3], []uint32{0, 1, 3})
	if err == nil {
		t.Fatal("expected an out-of-range index error")
	}
}

func TestNewMeshOwnedTakesSliceOwnership(t *testing.T) {
	vertices := CubeMesh(1).Vertices[:3]
	indices := []uint32{0, 1, 2}
	mesh, err := NewMeshOwned(vertices, indices)
	if err != nil {
		t.Fatal(err)
	}
	if &mesh.Vertices[0] != &vertices[0] || &mesh.Indices[0] != &indices[0] {
		t.Fatal("owned mesh copied geometry slices")
	}
}

func TestMeshUploadsLazilyOncePerDeviceAndDisposes(t *testing.T) {
	mesh := CubeMesh(1)
	first := &meshLifecycleDriver{}
	firstDevice := rendertest.Activate(t, first)
	firstHandle, uploadErr := mesh.RenderHandleFor(firstDevice)
	if !firstHandle.Valid() || uploadErr != nil || first.created != 1 {
		t.Fatalf("first upload = handle %s, error %v, creates %d", firstHandle, uploadErr, first.created)
	}
	if handle, err := mesh.RenderHandleFor(firstDevice); err != nil || handle != firstHandle || first.created != 1 {
		t.Fatalf("same-device upload repeated: handle %s, creates %d", handle, first.created)
	}

	second := &meshLifecycleDriver{}
	secondDevice := rendertest.Activate(t, second)
	secondHandle, uploadErr := mesh.RenderHandleFor(secondDevice)
	if !secondHandle.Valid() || uploadErr != nil || second.created != 1 {
		t.Fatalf("replacement-device upload = handle %s, error %v, creates %d", secondHandle, uploadErr, second.created)
	}
	if err := mesh.Dispose(); err != nil {
		t.Fatal(err)
	}
	if disposed, err := mesh.RenderHandleFor(secondDevice); second.destroyed != 1 || disposed.Valid() || err == nil {
		t.Fatalf("disposed mesh = destroys %d, handle %s, error %v", second.destroyed, disposed, err)
	}
}

type meshLifecycleDriver struct {
	textureTestDriver
	created   int
	destroyed int
}

func (d *meshLifecycleDriver) CreateMesh([]render.Vertex3D, []uint32) (render.MeshHandle, error) {
	d.created++
	return render.NewHandle[render.MeshResource](uint32(d.created), 1), nil
}

func (d *meshLifecycleDriver) DestroyMesh(render.MeshHandle) error {
	d.destroyed++
	return nil
}

func (d *meshLifecycleDriver) DrawMeshes(render.MeshBatch3D) error { return nil }

type deformationLifecycleDriver struct {
	meshLifecycleDriver
	uploaded int
	fail     bool
}

func (d *deformationLifecycleDriver) SetMeshDeformation(_ render.MeshHandle, descriptor render.MeshDeformationDescriptor) error {
	d.uploaded++
	if d.fail {
		return fmt.Errorf("static upload failed")
	}
	return nil
}

func TestMeshStaticDeformationUploadsOncePerDeviceAndCleansFailedUploads(t *testing.T) {
	mesh := PlaneMesh(1)
	mesh.MorphTargets = []MorphTarget{{PositionDelta: make([][3]float32, len(mesh.Vertices))}}
	first, second := &deformationLifecycleDriver{}, &deformationLifecycleDriver{fail: true}
	firstDevice, err := render.NewDevice(first)
	if err != nil {
		t.Fatal(err)
	}
	defer firstDevice.Destroy()
	secondDevice, err := render.NewDevice(second)
	if err != nil {
		t.Fatal(err)
	}
	defer secondDevice.Destroy()
	handle, uploadErr := mesh.RenderHandleFor(firstDevice)
	if uploadErr != nil || !handle.Valid() || first.uploaded != 1 {
		t.Fatalf("first static upload: %v %d", uploadErr, first.uploaded)
	}
	if allocations := testing.AllocsPerRun(100, func() {
		if gotHandle, uploadErr := mesh.RenderHandleFor(firstDevice); uploadErr != nil || gotHandle != handle {
			panic("mesh residency changed")
		}
	}); allocations != 0 || first.uploaded != 1 {
		t.Fatalf("stable residency allocates or reuploads: %v %d", allocations, first.uploaded)
	}
	if h, err := mesh.RenderHandleFor(secondDevice); h.Valid() || err == nil || second.destroyed != 1 {
		t.Fatal("failed upload leaked its mesh")
	}
	second.fail = false
	if gotHandle, uploadErr := mesh.RenderHandleFor(secondDevice); uploadErr != nil || !gotHandle.Valid() || second.uploaded != 2 {
		t.Fatal("failed static upload did not recover")
	}
	if err := mesh.Dispose(); err != nil {
		t.Fatal(err)
	}
	if first.destroyed != 1 || second.destroyed != 2 {
		t.Fatalf("mesh disposal: %d/%d", first.destroyed, second.destroyed)
	}
}

func TestMeshStaticDeformationRejectsMalformedMorphOnRetry(t *testing.T) {
	mesh := PlaneMesh(1)
	mesh.MorphTargets = []MorphTarget{{PositionDelta: make([][3]float32, len(mesh.Vertices)-1)}}
	driver := &deformationLifecycleDriver{}
	device, err := render.NewDevice(driver)
	if err != nil {
		t.Fatal(err)
	}
	defer device.Destroy()
	defer mesh.Dispose()
	for range 2 {
		if h, err := mesh.RenderHandleFor(device); h.Valid() || err == nil {
			t.Fatal("malformed morph data accepted on retry")
		}
	}
	if driver.uploaded != 0 || driver.destroyed != 2 {
		t.Fatal("malformed morph data was uploaded or leaked geometry")
	}
	mesh.MorphTargets[0].PositionDelta = make([][3]float32, len(mesh.Vertices))
	if gotHandle, uploadErr := mesh.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || driver.uploaded != 1 {
		t.Fatal("corrected morph data did not upload")
	}
}

func BenchmarkUVSphereMesh(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		UVSphereMesh(1, 64, 32)
	}
}

func TestMaterial3DDataPreservesCustomParameters(t *testing.T) {
	data := NewStandardMaterial(White).Material3D()
	data.Custom[3][2] = 17
	var material Material3D = data
	if got := material.Material3D(); got != data {
		t.Fatal("material conversion lost custom parameters")
	}
}
