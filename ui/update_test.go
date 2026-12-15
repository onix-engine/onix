package ui

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/text/piecetree"
)

func TestVisualSettersPreserveFieldsAndSkipEqualWrites(t *testing.T) {
	world := ecs.NewWorld()
	spawner := world.NewSpawner3[scene.Text2D, scene.UITransform, scene.Size2D]()
	transform := scene.NewUITransform()
	transform.Scale, transform.Rotation = mgl32.Vec2{2, 3}, 0.5
	entity := spawner.Spawn(scene.Text2D{Value: piecetree.FromString("old"), FontSize: 18, Spans: []scene.TextSpan2D{{}}}, transform, scene.Size2D{Width: 10, Height: 20})
	if !SetText(world, entity, "new") || !SetPosition(world, entity, scene.Px2(30, 40)) || !SetSize(world, entity, 50, 60) {
		t.Fatal("changed fields did not submit")
	}
	text := world.GetRef[scene.Text2D](entity)
	next := world.GetRef[scene.UITransform](entity)
	if text.FontSize != 18 || len(text.Spans) != 1 || next.Scale != transform.Scale || next.Rotation != transform.Rotation {
		t.Fatal("setters overwrote unrelated fields")
	}
	componentVersions := func() (versions [3]uint64) {
		versions[0], _ = world.ComponentRevision[scene.Text2D]()
		versions[1], _ = world.ComponentRevision[scene.UITransform]()
		versions[2], _ = world.ComponentRevision[scene.Size2D]()
		return versions
	}
	before := componentVersions()
	snapshot := piecetree.FromString("nw").Replace(1, 1, "e")
	run := func() {
		if SetText(world, entity, "new") || SetText(world, entity, snapshot) || SetPosition(world, entity, scene.Px2(30, 40)) || SetSize(world, entity, 50, 60) {
			panic("equal update submitted")
		}
	}
	if allocs := testing.AllocsPerRun(100, run); allocs != 0 {
		t.Fatalf("stable visual allocations = %v", allocs)
	}
	if before != componentVersions() {
		t.Fatal("equal setter marked Changed")
	}
	edited := snapshot.Replace(3, 3, "!")
	if !SetText(world, entity, edited) || text.Value != edited || SetText(world, entity, "new!") || edited.Materialized() {
		t.Fatal("SetText did not retain the edited snapshot")
	}
	world.Despawn(entity)
	if SetText(world, entity, "missing") || SetPosition(world, entity, scene.Px2(1, 2)) || SetSize(world, entity, 1, 2) {
		t.Fatal("stale entity was modified")
	}
}
