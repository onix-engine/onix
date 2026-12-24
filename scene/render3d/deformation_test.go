package render3d

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
)

func TestInactiveDeformationDoesNotInvalidateComponents(t *testing.T) {
	world := ecs.NewWorld()
	deformations := world.NewSpawner1[Deformation]()
	deformations.Spawn(Deformation{MorphWeights: []float32{.5}})
	context := ecs.SystemContext{World: world}
	version, _ := world.ComponentRevision[Deformation]()
	update := func() {
		if err := updateMeshDeformations3D(&context); err != nil {
			panic(err)
		}
	}
	if allocations := testing.AllocsPerRun(100, update); allocations != 0 {
		t.Fatalf("inactive update allocated %v times", allocations)
	}
	if current, _ := world.ComponentRevision[Deformation](); current != version {
		t.Fatal("inactive deformation marked the column changed")
	}
}

func TestDeformationInheritsActivityAndPreservesBakedMatrices(t *testing.T) {
	world := ecs.NewWorld()
	parents := world.NewSpawner2[scene.GlobalTransform, scene.Activity]()
	nodeMatrix := mgl32.Translate3D(3, 0, 0)
	parent := parents.Spawn(scene.GlobalTransform{Matrix: nodeMatrix}, scene.Activity{Active: false})
	baked := mgl32.Translate3D(2, 0, 0)
	deformations := world.NewSpawner2[Deformation, scene.Parent]()
	entity := deformations.Spawn(Deformation{
		NodeEntities: []ecs.Entity{parent, 0}, NodeInverseBind: []mgl32.Mat4{mgl32.Ident4(), mgl32.Ident4()},
		JointMatrices: []mgl32.Mat4{baked},
	}, scene.Parent{Entity: parent})
	sync := UpdateDeformationsSystem("")
	if err := sync.Run(world); err != nil {
		t.Fatal(err)
	}
	d := world.GetRef[Deformation](entity)
	if len(d.NodeMatrices) != 0 {
		t.Fatal("inactive descendant updated its node matrices")
	}
	world.SetIfChanged(parent, scene.Activity{Active: true})
	if err := sync.Run(world); err != nil {
		t.Fatal(err)
	}
	if len(d.NodeMatrices) != 2 || d.NodeMatrices[0] != nodeMatrix || d.NodeMatrices[1] != mgl32.Ident4() ||
		len(d.JointMatrices) != 1 || d.JointMatrices[0] != baked {
		t.Fatal("active descendant did not resolve its rigid nodes or preserve its baked joint matrix")
	}
}

func TestInvalidDeformationDoesNotMutateBuffersAndReleasesQuery(t *testing.T) {
	for _, test := range []struct {
		name        string
		deformation Deformation
		transform   mgl32.Mat4
	}{
		{"joint count", Deformation{JointEntities: []ecs.Entity{1}}, mgl32.Ident4()},
		{"node count", Deformation{NodeEntities: []ecs.Entity{1}}, mgl32.Ident4()},
		{"singular owner", Deformation{JointEntities: []ecs.Entity{1}, InverseBind: []mgl32.Mat4{mgl32.Ident4()}}, mgl32.Scale3D(0, 1, 1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			world := ecs.NewWorld()
			deformations := world.NewSpawner2[Deformation, scene.GlobalTransform]()
			entity := deformations.Spawn(test.deformation, scene.GlobalTransform{Matrix: test.transform})
			version, _ := world.ComponentRevision[Deformation]()
			if err := updateMeshDeformations3D(&ecs.SystemContext{World: world}); err == nil {
				t.Fatal("invalid deformation was accepted")
			}
			value := world.GetRef[Deformation](entity)
			if current, _ := world.ComponentRevision[Deformation](); current != version || len(value.JointMatrices) != 0 || len(value.NodeMatrices) != 0 {
				t.Fatal("validation error mutated deformation buffers")
			}
			if !world.Despawn(entity) {
				t.Fatal("failed update retained the active query")
			}
		})
	}
}

func TestDeformationCacheTracksInputsAndScope(t *testing.T) {
	w := ecs.NewWorld()
	joints := w.NewSpawner1[scene.GlobalTransform]()
	joint := joints.Spawn(scene.GlobalTransform{Matrix: mgl32.Translate3D(3, 0, 0)})
	meshes := w.NewSpawner2[Deformation, scene.GlobalTransform]()
	spawn := func() ecs.Entity {
		return meshes.Spawn(Deformation{JointEntities: []ecs.Entity{joint}, InverseBind: []mgl32.Mat4{mgl32.Ident4()}}, scene.GlobalTransform{Matrix: mgl32.Ident4()})
	}
	first, second := spawn(), spawn()
	var scope ecs.QueryScope
	scope.Reset([]ecs.Entity{first})
	w.SetQueryScope(&scope)
	update := func(e ecs.Entity, want float32) {
		if err := updateMeshDeformations3D(&ecs.SystemContext{World: w}); err != nil {
			t.Fatal(err)
		}
		m := w.GetRef[Deformation](e).JointMatrices
		if len(m) != 1 || m[0][12] != want {
			t.Fatalf("joint matrices %v, want translation %g", m, want)
		}
	}
	update(first, 3)
	version, _ := w.ComponentValueRevision[Deformation]()
	update(first, 3)
	if v, _ := w.ComponentValueRevision[Deformation](); v != version {
		t.Fatal("idle deformation marked the component dirty")
	}
	scope.Reset([]ecs.Entity{second})
	update(second, 3)
	w.GetMut[scene.GlobalTransform](joint).Matrix[12] = 5
	update(second, 5)
	w.GetMut[scene.GlobalTransform](second).Matrix[12] = 2
	update(second, 3)
	w.GetMut[Deformation](second).InverseBind[0][12] = 1
	update(second, 4)
	w.Despawn(joint)
	update(second, 0)
}
