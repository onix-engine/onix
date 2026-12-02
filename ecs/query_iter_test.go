package ecs

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestQueryIterationMarksOnlyExplicitWrites(t *testing.T) {
	world := NewWorld()
	spawner := world.NewSpawner2[testPosition, testVelocity]()
	entity := spawner.Spawn(testPosition{X: 1}, testVelocity{})
	positionVersion, _ := world.ComponentRevision[testPosition]()
	velocityVersion, _ := world.ComponentRevision[testVelocity]()
	for _, row := range world.Query2[testPosition, testVelocity]().All {
		_ = row.A.Get()
		_ = row.B.Ref()
	}
	position, _ := world.ComponentRevision[testPosition]()
	velocity, _ := world.ComponentRevision[testVelocity]()
	if position != positionVersion || velocity != velocityVersion {
		t.Fatal("reading query components marked them changed")
	}
	for _, row := range world.Query2[testPosition, testVelocity]().All {
		row.B.Mut().X = 2
		if CommitComponent(row.A, row.A.Get()) {
			t.Fatal("equal commit marked a change")
		}
	}
	position, _ = world.ComponentRevision[testPosition]()
	velocity, _ = world.ComponentRevision[testVelocity]()
	if position != positionVersion || velocity == velocityVersion {
		t.Fatal("write marked the wrong component columns")
	}
	if world.GetRef[testPosition](entity).X != 1 {
		t.Fatal("read component was modified")
	}
}

func TestQueryIterationReleasesStructuralGuard(t *testing.T) {
	for _, exit := range []string{"break", "return", "panic"} {
		t.Run(exit, func(t *testing.T) {
			world := NewWorld()
			spawner := world.NewSpawner1[testPosition]()
			entity := spawner.Spawn(testPosition{})
			func() {
				defer func() {
					recovered := recover()
					if exit == "panic" && recovered != "stop" {
						t.Fatalf("panic = %v", recovered)
					}
					if exit != "panic" && recovered != nil {
						t.Fatalf("unexpected panic: %v", recovered)
					}
				}()
				for range world.Query[testPosition]().All {
					switch exit {
					case "break":
						break
					case "return":
						return
					case "panic":
						panic("stop")
					}
					break
				}
			}()
			if world.activeQueryIterators != 0 {
				t.Fatal("iterator guard was not released")
			}
			if err := world.Insert(entity, testVelocity{}); err != nil {
				t.Fatal(err)
			}
		})
	}
	var zero QueryView1[testPosition]
	zero.All(nil)
	for range zero.All {
		t.Fatal("zero view visited an entity")
	}
}

func TestQueryInRebindsFiltersWhenRevisitingTable(t *testing.T) {
	world := NewWorld()
	plain := world.NewSpawner2[testPosition, testVelocity]()
	tagged := world.NewSpawner3[testPosition, testVelocity, testVisibility]()
	a := plain.Spawn(testPosition{X: 1}, testVelocity{})
	b := tagged.Spawn(testPosition{X: 2}, testVelocity{}, testVisibility{})
	c := plain.Spawn(testPosition{X: 3}, testVelocity{})
	window := world.ChangesSince(0)
	view := world.Query[testPosition](window.Changed[testPosition](), window.Changed[testVelocity]())

	var got []float32
	for entity, access := range view.In([]Entity{a, b, a, b, c}).All {
		got = append(got, access.Get().X)
		if entity == b {
			// Move the second filter's tick outside the saved window before
			// the next visit to the tagged table.
			world.GetMut[testVelocity](b)
		}
	}
	if !slices.Equal(got, []float32{1, 2, 1, 3}) {
		t.Fatalf("filtered rows across tables = %v", got)
	}
}

func TestQueryFilterObservesWritesToLaterRows(t *testing.T) {
	world := NewWorld()
	spawn := world.NewSpawner2[testPosition, testVelocity]()
	for range queryTickBlockSize {
		spawn.Spawn(testPosition{}, testVelocity{})
	}
	last := world.ChangeTick()
	first := spawn.Spawn(testPosition{}, testVelocity{})
	second := spawn.Spawn(testPosition{}, testVelocity{})
	third := spawn.Spawn(testPosition{}, testVelocity{})

	window := world.ChangesSince(last)
	var visited []Entity
	for entity, row := range world.Query2[testPosition, testVelocity](window.Changed[testPosition]()).All {
		visited = append(visited, entity)
		row.B.Mut().X++
		if entity == first {
			world.GetMut[testPosition](second).X++
		}
	}
	want := []Entity{first, third}
	if !slices.Equal(visited, want) {
		t.Fatalf("visited %v, want %v", visited, want)
	}
	written := world.ChangesSince(window.ThisRun())
	got := slices.Collect(written.ChangedEntities(Type[testVelocity]()).All)
	if !slices.Equal(got, want) {
		t.Fatalf("marked velocity changes on %v, want %v", got, want)
	}
}

func TestQueryInPreservesOrderFiltersAndGenerations(t *testing.T) {
	world := NewWorld()
	spawner := world.NewSpawner2[testPosition, testVelocity]()
	first := spawner.Spawn(testPosition{X: 1}, testVelocity{})
	second := spawner.Spawn(testPosition{X: 2}, testVelocity{})
	stale := spawner.Spawn(testPosition{}, testVelocity{})
	world.Despawn(stale)
	replacement := spawner.Spawn(testPosition{X: 3}, testVelocity{})
	velocities := world.NewSpawner1[testVelocity]()
	missing := velocities.Spawn(testVelocity{})
	context := &SystemContext{World: world, thisRun: world.changeTick}
	entities := []Entity{second, stale, 0, missing, first}
	view := world.Query2[testPosition, testVelocity](context.Added[testPosition](), Without[testAccessC]()).In(entities)
	for range 2 {
		var got []Entity
		for entity := range view.All {
			got = append(got, entity)
		}
		if !slices.Equal(got, []Entity{second, first}) {
			t.Fatalf("visited %v", got)
		}
	}
	if err := world.Insert(first, testAccessC{}); err != nil {
		t.Fatal(err)
	}
	if err := world.Insert(second, testVisibility{}); err != nil {
		t.Fatal(err)
	}
	for entity := range view.All {
		if entity != second {
			t.Fatalf("filtered/migrated entity %d, want %d", entity, second)
		}
	}
	for range world.Query[testPosition]().In(nil).All {
		t.Fatal("nil list visited entities")
	}
	// Saving a restricted view must not alter the unrestricted view or visit replacements.
	count := 0
	for range world.Query[testPosition]().All {
		count++
	}
	if count != 3 || replacement == stale {
		t.Fatal("generation or view isolation failed")
	}
	run := func() {
		for _, access := range view.All {
			_ = access.A.Get()
		}
	}
	run()
	if allocs := testing.AllocsPerRun(100, run); allocs != 0 {
		t.Fatalf("limited query allocations = %v", allocs)
	}
}

func TestMustMutRejectsStaleEmptyAndMissingComponents(t *testing.T) {
	world := NewWorld()
	spawner := world.NewSpawner1[testPosition]()
	entity := spawner.Spawn(testPosition{})
	slot := world.Slot(entity)
	slot.MustMut[testPosition]().X = 5
	world.Despawn(entity)
	missing := world.Slot(world.Spawn(NewBundle(0)))
	for _, check := range []struct {
		access func()
		entity Entity
	}{
		{entity: entity, access: func() { world.MustMut[testPosition](entity) }},
		{entity: entity, access: func() { slot.MustMut[testPosition]() }},
		{entity: 0, access: func() { EntitySlot{}.MustMut[testPosition]() }},
		{entity: missing.Entity(), access: func() { missing.MustMut[testPosition]() }},
	} {
		func() {
			defer func() {
				message := fmt.Sprint(recover())
				if !strings.Contains(message, "testPosition") || !strings.Contains(message, fmt.Sprint(check.entity)) {
					t.Fatalf("missing entity/component diagnostic: %s", message)
				}
			}()
			check.access()
			t.Fatal("required access succeeded")
		}()
	}
}

func TestQueryEntitiesMatchesTypedQuery(t *testing.T) {
	w := NewWorld()
	spawn := w.NewSpawner2[testPosition, testVelocity]()
	a := spawn.Spawn(testPosition{}, testVelocity{})
	b := spawn.Spawn(testPosition{}, testVelocity{})
	stale := spawn.Spawn(testPosition{}, testVelocity{})
	w.Despawn(stale)
	tick := w.ChangeTick()
	tagged := w.NewSpawner3[testPosition, testVelocity, int]()
	c := tagged.Spawn(testPosition{}, testVelocity{}, 1)
	w.GetMut[testPosition](a)
	w.GetMut[testVelocity](a)
	w.GetMut[testPosition](b)
	window := w.ChangesSince(tick)
	var scope QueryScope
	scope.Reset([]Entity{c, a})
	w.SetQueryScope(&scope)

	cases := [][]QueryOption{
		nil,
		{Unscoped()},
		{With[int]()},
		{Without[int]()},
		{window.Added[testPosition]()},
		{window.Changed[testPosition](), window.Changed[testVelocity]()},
	}
	for i, options := range cases {
		for _, list := range [][]Entity{nil, {}, {b, stale, a, a, 0, c}} {
			typed := w.Query[testPosition](options...)
			ids := w.QueryEntities(Type[testPosition](), options...)
			if list != nil {
				typed = typed.In(list)
				ids = ids.In(list)
			}
			var want []Entity
			for entity := range typed.All {
				want = append(want, entity)
			}
			if got := slices.Collect(ids.All); !slices.Equal(got, want) {
				t.Fatalf("case %d, list %v: got %v, want %v", i, list, got, want)
			}
		}
	}

	// An earlier callback can move a later row outside the saved change window.
	query := w.QueryEntities(Type[testPosition](), window.Changed[testPosition]())
	var visited []Entity
	for entity := range query.In([]Entity{a, b}).All {
		visited = append(visited, entity)
		w.GetMut[testPosition](b)
	}
	if !slices.Equal(visited, []Entity{a}) {
		t.Fatalf("visited %v after the second row changed", visited)
	}
}

func TestQueryEntitiesIteratorLifetime(t *testing.T) {
	w := NewWorld()
	spawn := w.NewSpawner1[int]()
	spawn.Spawn(1)
	window := w.ChangesSince(0)
	query := w.QueryEntities(Type[int](), window.Changed[int]())
	for _, empty := range []EntityQuery{{}, query.In(nil), w.QueryEntities(ComponentType{})} {
		empty.All(nil)
		for range empty.All {
			t.Fatal("empty query yielded an entity")
		}
	}
	for range query.All {
		break
	}
	if w.activeQueryIterators != 0 {
		t.Fatal("iterator left open after break")
	}
	func() {
		defer func() {
			if got := recover(); got != "stop" {
				t.Fatalf("callback panic = %v", got)
			}
		}()
		for range query.All {
			panic("stop")
		}
	}()
	if w.activeQueryIterators != 0 {
		t.Fatal("iterator left open after panic")
	}
	if n := testing.AllocsPerRun(100, func() {
		for range w.QueryEntities(Type[int](), window.Changed[int]()).All {
		}
	}); n != 0 {
		t.Fatalf("warmed query allocated %v", n)
	}
}
