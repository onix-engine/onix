//go:build !onix_release

package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRawMeshSpecBuildsIndexedGeometry(t *testing.T) {
	spec := MeshSpec{
		Vertices: []MeshVertexSpec{
			{Position: [3]float32{0, 0, 0}, Normal: [3]float32{0, 0, 1}},
			{Position: [3]float32{1, 0, 0}, Normal: [3]float32{0, 0, 1}},
			{Position: [3]float32{0, 1, 0}, Normal: [3]float32{0, 0, 1}},
		},
		Indices: []uint32{0, 1, 2},
	}
	mesh, err := spec.build()
	if err != nil {
		t.Fatalf("build raw mesh: %v", err)
	}
	if len(mesh.Vertices) != 3 || len(mesh.Indices) != 3 {
		t.Fatalf("unexpected raw mesh: %+v", mesh)
	}
	spec.Indices[0] = 2
	spec.Vertices[0].Position[0] = 1
	if mesh.Indices[0] != 0 || mesh.Vertices[0].Position[0] != 0 {
		t.Fatal("built mesh aliases the source specification")
	}
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal raw mesh: %v", err)
	}
	if !strings.Contains(string(data), `"position"`) || strings.Contains(string(data), `"Position"`) {
		t.Fatalf("unexpected vertex JSON fields: %s", data)
	}
}

func TestModelCollisionModeCooksSelectedShape(t *testing.T) {
	spec := ModelSpec{ID: "convex", Mesh: &MeshSpec{Primitive: "cube", Size: 2}, Collision: "singleConvex"}
	if err := spec.Validate(); err != nil {
		t.Fatal(err)
	}
	mesh, err := spec.Mesh.build()
	if err != nil {
		t.Fatal(err)
	}
	cooked, err := spec.CookCollision(mesh)
	if err != nil {
		t.Fatal(err)
	}
	if cooked.Mode.String() != "singleConvex" || cooked.ConvexHull.FaceCount() == 0 {
		t.Fatalf("unexpected collision resource: %+v", cooked)
	}
}

func TestModelCollisionPathAllowsModuleLayout(t *testing.T) {
	base := ModelSpec{ID: "crate", Path: "models/crate.glb", CollisionPath: "resources/collisions/crate.collision.json"}
	if err := base.Validate(); err != nil {
		t.Fatalf("collision resource should validate: %v", err)
	}
	base.CollisionPath = "collisions/crate.collision.json"
	if err := base.Validate(); err != nil {
		t.Fatalf("private module layout should validate: %v", err)
	}
	base.CollisionPath = "resources/collisions/crate.json"
	if err := base.Validate(); err == nil || !strings.Contains(err.Error(), ".collision.json") {
		t.Fatalf("expected collision JSON suffix error, got %v", err)
	}
}
