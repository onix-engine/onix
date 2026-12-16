package ecs

import "testing"

func TestChangedEntitiesWithScopeAndMembership(t *testing.T) {
	w := NewWorld()
	both := w.NewSpawner2[testPosition, testVelocity]()
	first := both.Spawn(testPosition{}, testVelocity{})
	other := both.Spawn(testPosition{}, testVelocity{})
	unchanged := both.Spawn(testPosition{}, testVelocity{})
	movers := w.NewSpawner1[testVelocity]()
	onlyVelocity := movers.Spawn(testVelocity{})
	since := w.ChangeTick()
	for _, e := range []Entity{first, other, onlyVelocity} {
		w.GetMut[testVelocity](e)
	}
	var scope QueryScope
	scope.Reset([]Entity{first, unchanged, onlyVelocity})
	w.SetQueryScope(&scope)
	changes := w.ChangesSince(since)
	check := func() {
		count := 0
		for e := range changes.ChangedEntitiesWith[testPosition](Type[testVelocity]()).All {
			if e != first {
				t.Fatalf("matched unexpected entity %v", e)
			}
			count++
		}
		if count != 1 {
			t.Fatalf("matched %d, want 1", count)
		}
	}
	check()
	if allocs := testing.AllocsPerRun(100, check); allocs != 0 {
		t.Fatalf("warm allocations = %g", allocs)
	}
	for e := range changes.ChangedEntitiesWith[testPosition](ComponentType{}).All {
		t.Fatalf("zero type matched %v", e)
	}
	count := 0
	for range changes.ChangedEntitiesWith[testVelocity](Type[testVelocity]()).All {
		count++
	}
	if count != 2 {
		t.Fatalf("same component matched %d, want 2", count)
	}
}
