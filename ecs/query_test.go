package ecs

import "testing"

func TestFilteredQueriesDoNotAllocateAfterWarmup(t *testing.T) {
	world := NewWorld()
	spawner := world.NewSpawner2[testPosition, testVelocity]()
	spawner.Spawn(testPosition{}, testVelocity{})
	context := &SystemContext{World: world, thisRun: world.changeTick}
	visit := func(Entity, *testPosition) bool { return true }
	for name, query := range map[string]func(){
		"with": func() {
			for entity, access := range world.Query[testPosition](With[testVelocity]()).All {
				if !visit(entity, access.Ref()) {
					break
				}
			}
		},
		"without": func() {
			for entity, access := range world.Query[testPosition](Without[testAccessC]()).All {
				if !visit(entity, access.Ref()) {
					break
				}
			}
		},
		"added": func() {
			for entity, access := range world.Query[testPosition](context.Added[testPosition]()).All {
				if !visit(entity, access.Ref()) {
					break
				}
			}
		},
		"changed": func() {
			for entity, access := range world.Query[testPosition](context.Changed[testPosition]()).All {
				if !visit(entity, access.Ref()) {
					break
				}
			}
		},
		"combined": func() {
			for entity, access := range world.Query[testPosition](With[testVelocity](), Without[testAccessC](), context.Added[testPosition](), context.Changed[testVelocity]()).All {
				if !visit(entity, access.Ref()) {
					break
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			query()
			if allocations := testing.AllocsPerRun(100, query); allocations != 0 {
				t.Fatalf("allocations = %v, want 0", allocations)
			}
		})
	}
}

func TestFilteredQueryKeepsSnapshotDuringNestedQueries(t *testing.T) {
	world := NewWorld()
	positions := world.NewSpawner1[testPosition]()
	positions.Spawn(testPosition{})
	moving := world.NewSpawner2[testPosition, testVelocity]()
	moving.Spawn(testPosition{}, testVelocity{})
	context := &SystemContext{World: world, thisRun: world.changeTick}
	view := world.Query[testPosition](context.Changed[testPosition]())
	context.lastRun = context.thisRun
	context.thisRun = world.nextChangeTick()
	for range 2 {
		count := 0
		for range view.All {
			count++
			for range world.Query[testPosition](context.Changed[testPosition](), Without[testVelocity]()).All {
				t.Fatal("nested query matched an unchanged component")
				break
			}
		}
		if count != 2 {
			t.Fatalf("outer query matched %d entities, want 2", count)
		}
	}
}

func TestFilteredQueryBindsColumnsAfterStructuralChanges(t *testing.T) {
	world := NewWorld()
	spawner := world.NewSpawner1[testPosition]()
	entity := spawner.Spawn(testPosition{})
	context := &SystemContext{World: world, thisRun: world.nextChangeTick()}
	view := world.Query[testPosition](context.Added[testPosition]())
	count := 0
	visit := func(Entity, *testPosition) bool { count++; return true }
	for entity, access := range view.All {
		if !visit(entity, access.Ref()) {
			break
		}
	}
	if err := world.Insert(entity, testVelocity{}); err != nil {
		t.Fatal(err)
	}
	for range 128 {
		spawner.Spawn(testPosition{})
	}
	context.thisRun = world.nextChangeTick()
	count = 0
	for entity, access := range world.Query[testPosition](context.Added[testPosition]()).All {
		if !visit(entity, access.Ref()) {
			break
		}
	}
	if count != 129 {
		t.Fatalf("matched %d entities after column growth and migration, want 129", count)
	}
}

func TestFilteredQuerySupportsMoreThanInlineFilters(t *testing.T) {
	world := NewWorld()
	spawner := world.NewSpawner1[testPosition]()
	spawner.Spawn(testPosition{})
	context := &SystemContext{World: world, thisRun: world.changeTick}
	options := make([]QueryOption, 12)
	for index := range options {
		options[index] = context.Changed[testPosition]()
	}
	view := world.Query[testPosition](options...)
	for range 2 {
		count := 0
		for range view.All {
			count++
		}
		if count != 1 {
			t.Fatalf("matched %d entities, want 1", count)
		}
	}
	unmatched := *context
	unmatched.lastRun = unmatched.thisRun
	options[len(options)-1] = unmatched.Changed[testPosition]()
	for range world.Query[testPosition](options...).All {
		t.Fatal("last filter was ignored")
		break
	}
}

func TestQueryCacheCanonicalizesMasksAndOwnsStorage(t *testing.T) {
	world := NewWorld()
	spec := querySpec{required: componentMask{1}, without: componentMask{2}}
	cache := world.queryCache(spec)
	spec.required[0] = 4
	spec.without[0] = 8
	if cache.spec.required[0] != 1 || cache.spec.without[0] != 2 {
		t.Fatal("cache retained mutable scratch masks")
	}
	if world.queryCache(querySpec{required: componentMask{1, 0, 0}, without: componentMask{2, 0}}) != cache {
		t.Fatal("trailing zero words created a duplicate cache")
	}
}

func TestQueryEntrypointsShareCache(t *testing.T) {
	for _, filteredFirst := range []bool{false, true} {
		world := NewWorld()
		spawn := world.NewSpawner1[testPosition]()
		spawn.Spawn(testPosition{})
		changes := world.ChangesSince(0)
		var plain, filtered QueryView1[testPosition]
		if filteredFirst {
			filtered = world.Query[testPosition](changes.Changed[testPosition]())
			plain = world.Query[testPosition]()
		} else {
			plain = world.Query[testPosition]()
			filtered = world.Query[testPosition](changes.Changed[testPosition]())
		}
		if plain.view.cache != filtered.view.cache || plain.view.cache != world.Query[testPosition](Unscoped()).view.cache {
			t.Fatal("equivalent queries retained duplicate caches")
		}
		component := Type[testPosition]()
		if plain.view.cache != world.QueryEntities(component).cache || plain.view.cache != changes.ChangedEntities(component).cache {
			t.Fatal("entity and typed queries retained duplicate caches")
		}
		// A different shape and nested query must not overwrite the shared masks.
		moving := world.NewSpawner2[testPosition, testVelocity]()
		moving.Spawn(testPosition{}, testVelocity{})
		count := 0
		for range plain.All {
			count++
			for range world.Query[testVelocity](Without[testPosition]()).All {
				t.Fatal("nested query corrupted its required mask")
			}
		}
		if count != 2 {
			t.Fatalf("shared cache missed new archetype: got %d rows", count)
		}
	}
}

func BenchmarkFilteredQueryTenThousand(b *testing.B) {
	world := NewWorld()
	spawner := world.NewSpawner2[benchmarkPosition, benchmarkVelocity]()
	spawner.Reserve(10_000)
	for range 10_000 {
		spawner.Spawn(benchmarkPosition{}, benchmarkVelocity{})
	}
	context := &SystemContext{World: world, thisRun: world.changeTick}
	for _, changed := range []bool{false, true} {
		name := "With"
		if changed {
			name = "Changed"
		}
		b.Run(name, func(b *testing.B) {
			option := With[benchmarkVelocity]()
			if changed {
				option = context.Changed[benchmarkPosition]()
			}
			var total float32
			visit := func(_ Entity, position *benchmarkPosition) bool { total += position.X; return true }
			for entity, access := range world.Query[benchmarkPosition](option).All {
				if !visit(entity, access.Ref()) {
					break
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				for entity, access := range world.Query[benchmarkPosition](option).All {
					if !visit(entity, access.Ref()) {
						break
					}
				}
			}
			benchmarkTotal = total
		})
	}
}
