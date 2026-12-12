package project

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

func traversalModel(count int) compiledModelResource {
	resource := compiledModelResource{Vertices: make([]render.Vertex3D, 3), Indices: []uint32{0, 1, 2}, Nodes: make([]ModelNode, count)}
	for index := range resource.Nodes {
		resource.Nodes[index] = ModelNode{Parent: int32(index - 1), Local: [16]float32(mgl32.Ident4()), World: [16]float32(mgl32.Ident4())}
	}
	return resource
}

func TestModelHierarchyValidationChecksSharedAncestorsAndCycles(t *testing.T) {
	resource := traversalModel(5)
	for index, parent := range []int32{2, 0, -1, 2, 3} {
		resource.Nodes[index].Parent = parent
	}
	if err := resource.validate(); err != nil {
		t.Fatal("valid out-of-order hierarchy rejected:", err)
	}
	for _, test := range []struct {
		name   string
		index  int
		parent int32
	}{{"self_cycle", 0, 0}, {"ancestor_cycle", 2, 1}, {"out_of_range", 4, 99}, {"invalid_negative", 2, -2}} {
		t.Run(test.name, func(t *testing.T) {
			invalid := resource
			invalid.Nodes = slices.Clone(resource.Nodes)
			invalid.Nodes[test.index].Parent = test.parent
			if err := invalid.validate(); err == nil {
				t.Fatal("invalid hierarchy accepted")
			}
		})
	}
	resource.Nodes[2].World[0] = float32(math.NaN())
	if err := resource.validate(); err == nil {
		t.Fatal("previously visited ancestor skipped transform validation")
	}
}

func BenchmarkModelHierarchyTraversal(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			resource := traversalModel(count)
			b.ReportAllocs()
			for b.Loop() {
				if err := resource.validate(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
