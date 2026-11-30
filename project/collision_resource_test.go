package project

import (
	"strings"
	"testing"

	enginephysics "github.com/onix-engine/onix/physics"
)

func TestExternalCollisionResourceLoadsCompoundPieces(t *testing.T) {
	spec := CollisionResourceSpec{
		Mode: enginephysics.CollisionModeConvexDecomposition,
		Pieces: []CollisionPieceSpec{
			{Vertices: cubeCollisionVertices(-2, 0, 0, 1)},
			{Vertices: cubeCollisionVertices(2, 0, 0, 1), Position: [3]float64{0, 1, 0}},
		},
	}
	cooked, err := spec.cook(enginephysics.CollisionModeConvexDecomposition)
	if err != nil {
		t.Fatalf("cook compound collision: %v", err)
	}
	if cooked.Mode != enginephysics.CollisionModeConvexDecomposition || cooked.Compound.ChildCount() != 2 || !cooked.Compound.Cooked() {
		t.Fatalf("unexpected compound collision: %+v", cooked)
	}
	if cooked.Compound.Children[1].Position.Y != 1 {
		t.Fatalf("piece transform was not retained: %+v", cooked.Compound.Children[1])
	}
}

func TestExternalCollisionResourceRejectsInvalidData(t *testing.T) {
	tests := []struct {
		name     string
		expected enginephysics.CollisionMode
		want     string
		spec     CollisionResourceSpec
	}{
		{
			name: "invalid index",
			spec: CollisionResourceSpec{
				Mode:     enginephysics.CollisionModeTriangleMesh,
				Vertices: [][3]float64{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}},
				Indices:  []uint32{0, 1, 3},
			},
			expected: enginephysics.CollisionModeTriangleMesh,
			want:     "exceeds",
		},
		{
			name:     "empty pieces",
			spec:     CollisionResourceSpec{Mode: enginephysics.CollisionModeConvexDecomposition},
			expected: enginephysics.CollisionModeConvexDecomposition,
			want:     "at least one piece",
		},
		{
			name: "mode mismatch",
			spec: CollisionResourceSpec{
				Mode:     enginephysics.CollisionModeSingleConvex,
				Vertices: cubeCollisionVertices(0, 0, 0, 1),
			},
			expected: enginephysics.CollisionModeTriangleMesh,
			want:     "does not match",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := test.spec.cook(test.expected)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("cook error = %v, want %q", err, test.want)
			}
		})
	}
}

func cubeCollisionVertices(cx, cy, cz, half float64) [][3]float64 {
	return [][3]float64{
		{cx - half, cy - half, cz - half}, {cx + half, cy - half, cz - half},
		{cx + half, cy + half, cz - half}, {cx - half, cy + half, cz - half},
		{cx - half, cy - half, cz + half}, {cx + half, cy - half, cz + half},
		{cx + half, cy + half, cz + half}, {cx - half, cy + half, cz + half},
	}
}
