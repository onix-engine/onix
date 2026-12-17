package ecs

import "testing"

func TestFlushRunsCommandsQueuedByHooksAndBuildersInOrder(t *testing.T) {
	w := NewWorld()
	spawn := w.NewSpawner1[int]()
	target := spawn.Spawn(0)
	var child, nested Entity
	bundle := NewBundle(1)
	// A marker isolates queue allocations from boxing dynamic component values.
	bundle.PutEntity(func(e Entity) struct{} {
		nested = w.Commands().Spawn(Bundle{})
		w.Commands().Insert(nested, e)
		return struct{}{}
	})
	prepared := w.PrepareBundle(bundle)
	w.OnComponentRemove(func(w *World, _ Entity, _ *int) {
		w.Commands().Insert(target, 2)
		child = w.Commands().SpawnPrepared(prepared)
	})
	run := func() {
		e := spawn.Spawn(0)
		w.Commands().Remove[int](e)
		w.Commands().Insert(target, 1)
		if err := w.FlushCommands(); err != nil {
			t.Fatal(err)
		}
		if *w.GetRef[int](target) != 2 || !w.IsAlive(child) || !w.IsAlive(nested) ||
			!w.Has[struct{}](child) || *w.GetRef[Entity](nested) != child {
			t.Fatal("flush lost callback commands or ran them ahead of pending work")
		}
		w.Despawn(e)
		w.Despawn(child)
		w.Despawn(nested)
	}
	run()
	if n := testing.AllocsPerRun(100, run); n != 0 {
		t.Fatalf("warm callback commands allocated %g times", n)
	}
	assertCommandStorageRecycled(t, w.Commands())
}

func TestFlushRejectsRecursionFromBuilder(t *testing.T) {
	w := NewWorld()
	bundle := NewBundle(1)
	bundle.PutEntity(func(e Entity) Entity {
		w.FlushCommands()
		return e
	})
	failed := w.Commands().Spawn(bundle)
	assertRemovalPanic(t, func() { w.FlushCommands() })
	next := w.Commands().Spawn(Bundle{})
	if err := w.FlushCommands(); err != nil || w.IsAlive(failed) || !w.IsAlive(next) || w.EntitySlots() != 1 {
		t.Fatalf("recursive flush left a reservation or blocked future commands: %v", err)
	}
}

func TestFailedFlushCancelsSpawnsQueuedByCleanup(t *testing.T) {
	for _, panics := range []bool{false, true} {
		w := NewWorld()
		spawn := w.NewSpawner1[int]()
		e := spawn.Spawn(1)
		var pending Entity
		w.OnComponentRemove(func(w *World, _ Entity, _ *int) {
			pending = w.Commands().Spawn(Bundle{})
			if panics {
				panic("cleanup")
			}
		})
		w.Commands().Remove[int](e)
		w.Commands().Insert(0, 1)
		if panics {
			assertRemovalPanic(t, func() { w.FlushCommands() })
		} else if w.FlushCommands() == nil {
			t.Fatal("expected failed insert")
		}
		reused := w.Commands().Spawn(Bundle{})
		if reused == pending || reused.PickingID() != pending.PickingID() {
			t.Fatal("failed flush leaked a callback reservation")
		}
		if err := w.FlushCommands(); err != nil || !w.IsAlive(reused) {
			t.Fatalf("flush did not recover: %v", err)
		}
	}
}

func TestCommandSpawnReusesAndClearsStorage(t *testing.T) {
	world := NewWorld()
	spawner := world.NewSpawner1[testPosition]()
	spawner.Reserve(1)
	bundle := NewBundle(1)
	bundle.Put(testPosition{X: 1})
	prepared := world.PrepareBundle(bundle)
	for _, usePrepared := range []bool{false, true} {
		run := func() {
			var entity Entity
			if usePrepared {
				entity = world.Commands().SpawnPrepared(prepared)
			} else {
				entity = world.Commands().Spawn(bundle)
			}
			if err := world.FlushCommands(); err != nil {
				t.Fatal(err)
			}
			world.Despawn(entity)
		}
		if allocations := testing.AllocsPerRun(100, run); allocations != 0 {
			t.Fatalf("prepared=%v allocations=%v, want 0", usePrepared, allocations)
		}
		assertCommandStorageRecycled(t, world.Commands())
	}
}

func TestQueuedPreparedSpawnsShareBindingAcrossRollback(t *testing.T) {
	world := NewWorld()
	bundle := NewBundle(2)
	bundle.Put(17)
	bundle.PutEntity(func(entity Entity) Entity { return entity })
	prepared := world.PrepareBundle(bundle)
	commands := world.Commands()
	first := commands.SpawnPrepared(prepared)
	checkpoint := commands.checkpoint()
	discarded := commands.SpawnPrepared(prepared)
	commands.discardFrom(checkpoint)
	if len(commands.spawns.entries) != 0 || len(commands.spawns.bindings) != 1 || commands.spawns.bindings[0] != prepared.binding {
		t.Fatal("rollback must retain only the first binding reference")
	}
	bindings := commands.spawns.bindings
	for _, binding := range bindings[len(bindings):cap(bindings)] {
		if binding != nil {
			t.Fatal("rollback retained the discarded binding")
		}
	}
	reused := commands.SpawnPrepared(prepared)
	if reused == discarded || reused.PickingID() != discarded.PickingID() {
		t.Fatal("discarded reservation did not advance its generation and recycle its slot")
	}
	if _, alive := world.EntityByPickingID(reused.PickingID()); alive {
		t.Fatal("reserved slot was visible before flush")
	}
	if err := world.FlushCommands(); err != nil {
		t.Fatal(err)
	}
	for _, entity := range []Entity{first, reused} {
		if got, ok := world.EntityByPickingID(entity.PickingID()); !ok || got != entity {
			t.Fatalf("picking ID for %v resolved to %v, %t", entity, got, ok)
		}
		owner, _ := world.Get[Entity](entity)
		value, _ := world.Get[int](entity)
		if owner != entity || value != 17 {
			t.Fatalf("prepared spawn %v has owner %v and value %d", entity, owner, value)
		}
	}
	assertCommandStorageRecycled(t, commands)
}

func assertCommandStorageRecycled(t *testing.T, commands *Commands) {
	t.Helper()
	if len(commands.activeStreams) != 0 {
		t.Fatal("flush retained active command streams")
	}
	spawns := commands.spawns
	if len(commands.queue) != 0 || cap(commands.queue) == 0 || len(spawns.entries) != 0 || len(spawns.bindings) != 0 {
		t.Fatalf("storage not recycled: queue=%d/%d entries=%d bindings=%d", len(commands.queue), cap(commands.queue), len(spawns.entries), len(spawns.bindings))
	}
	if cap(spawns.entries) == 0 && cap(spawns.bindings) == 0 {
		t.Fatal("flush dropped all reusable spawn storage")
	}
	for _, entry := range spawns.entries[:cap(spawns.entries)] {
		if entry.entry != nil {
			t.Fatal("spawn storage retained a bundle reference")
		}
	}
	for _, binding := range spawns.bindings[:cap(spawns.bindings)] {
		if binding != nil {
			t.Fatal("spawn storage retained a bundle binding")
		}
	}
	for _, queued := range commands.queue[:cap(commands.queue)] {
		if queued != (queuedCommand{}) {
			t.Fatal("queue storage retained a command")
		}
	}
	for _, stream := range commands.streamList {
		if removals, ok := stream.(*valueCommandStream[PreparedRemoval]); ok {
			if len(removals.values) != 0 {
				t.Fatal("prepared removal payloads were not recycled")
			}
			for _, removal := range removals.values[:cap(removals.values)] {
				if removal.patchBinding != nil {
					t.Fatal("prepared removal storage retained a binding")
				}
			}
		}
	}
}

func TestCommandStreamsReactivateAfterPartialRollback(t *testing.T) {
	world := NewWorld()
	entity := world.Spawn(NewBundle(0))
	commands := world.Commands()
	value := 7
	patch := world.NewPatch1[*int]()
	commands.Insert(entity, testName{Value: "kept"})
	checkpoint := commands.checkpoint()
	patch.Queue(commands, entity, &value)
	commands.Insert(entity, &value)
	commands.discardFrom(checkpoint)
	if len(commands.activeStreams) != 1 {
		t.Fatal("rollback retained empty streams or lost the preceding stream")
	}
	stream := commands.commandStreamFor[insertCommand[*int]]()
	for _, pointer := range stream.values[:cap(stream.values)] {
		if pointer.value != nil {
			t.Fatal("rollback retained a pointer payload")
		}
	}
	// Removal commands need a dispatch stream but own no queued values.
	commands.Remove[testVelocity](entity)
	if len(commands.activeStreams) != 1 {
		t.Fatal("value-free removal activated a value stream")
	}
	for range 3 {
		patch.Queue(commands, entity, &value)
		commands.Insert(entity, &value)
	}
	if len(commands.activeStreams) != 3 {
		t.Fatal("reactivation duplicated or omitted a stream")
	}
	if err := world.FlushCommands(); err != nil {
		t.Fatal(err)
	}
	if len(commands.activeStreams) != 0 || world.GetRef[testName](entity).Value != "kept" || *world.GetRef[*int](entity) != &value {
		t.Fatal("flush lost retained values or failed to reset the active streams")
	}
	for _, pointer := range stream.values[:cap(stream.values)] {
		if pointer.value != nil {
			t.Fatal("flush retained a reactivated payload")
		}
	}
	run := func() {
		commands.Insert(entity, &value)
		checkpoint := commands.checkpoint()
		patch.Queue(commands, entity, &value)
		commands.discardFrom(checkpoint)
		patch.Queue(commands, entity, &value)
		if err := world.FlushCommands(); err != nil {
			panic(err)
		}
	}
	if allocations := testing.AllocsPerRun(100, run); allocations != 0 {
		t.Fatalf("reactivation allocated %v times", allocations)
	}
}

func TestCommandRollbackWithMarkerAndRemoval(t *testing.T) {
	type marker struct{}
	w := NewWorld()
	e := w.Spawn(Bundle{})
	c := w.Commands()
	c.Insert(e, 1)
	c.Insert(e, marker{})
	checkpoint := c.checkpoint()
	c.Insert(e, true)
	c.Remove[marker](e)
	c.Insert(e, 2)
	c.Insert(e, "discard")
	c.discardFrom(checkpoint)
	if len(c.activeStreams) != 1 || len(w.componentInfos) != 0 {
		t.Fatal("rollback lost the original stream or eagerly registered a component")
	}
	c.Remove[int](e)
	c.Remove[string](e)
	if err := w.FlushCommands(); err != nil {
		t.Fatal(err)
	}
	if !w.Has[marker](e) || w.Has[int](e) || len(w.componentInfos) != 2 {
		t.Fatal("queued removal did not resolve component types in order")
	}
	c.Remove[marker](e)
	if err := w.FlushCommands(); err != nil || w.Has[marker](e) {
		t.Fatal("marker removal did not survive stream reuse")
	}
}

func TestEmptyCommandFlushKeepsStructuralGuards(t *testing.T) {
	world := NewWorld()
	spawn := world.NewSpawner1[testPosition]()
	entity := spawn.Spawn(testPosition{})
	assertRemovalPanic(t, func() {
		for range world.Query[testPosition]().All {
			_ = world.FlushCommands()
		}
	})
	world.OnComponentRemove[testPosition](func(w *World, _ Entity, _ *testPosition) {
		assertRemovalPanic(t, func() { _ = w.FlushCommands() })
	})
	world.Despawn(entity)
	if err := world.FlushCommands(); err != nil {
		t.Fatal(err)
	}
}

func TestCommandValueStreamsRecoverAfterFailedFlush(t *testing.T) {
	for _, panics := range []bool{false, true} {
		world := NewWorld()
		entity := world.Spawn(NewBundle(0))
		commands := world.Commands()
		value := 42
		patch := world.NewPatch1[*int]()
		if panics {
			bundle := NewBundle(1)
			bundle.PutEntity(func(Entity) testPosition { panic("build failed") })
			commands.Spawn(bundle)
		} else {
			commands.Insert(Entity(0), testPosition{})
		}
		patch.Queue(commands, entity, &value)
		commands.Insert(entity, &value)
		func() {
			defer func() {
				if got := recover(); (got != nil) != panics {
					t.Fatalf("panic = %v, expected panic = %v", got, panics)
				}
			}()
			if err := world.FlushCommands(); err == nil {
				t.Fatal("expected failed flush")
			}
		}()
		if len(commands.activeStreams) != 0 || world.Has[*int](entity) {
			t.Fatal("failed flush retained streams or applied pending writes")
		}
		stream := commands.commandStreamFor[insertCommand[*int]]()
		for _, pointer := range stream.values[:cap(stream.values)] {
			if pointer.value != nil {
				t.Fatal("failed flush retained an insert payload")
			}
		}
		patchStream := commands.commandStreamFor[patchCommand1[*int]]()
		for _, command := range patchStream.values[:cap(patchStream.values)] {
			if command.a != nil || command.patch.patchBinding != nil {
				t.Fatal("failed flush retained a patch payload")
			}
		}
		patch.Queue(commands, entity, &value)
		commands.Insert(entity, &value)
		if err := world.FlushCommands(); err != nil || *world.GetRef[*int](entity) != &value {
			t.Fatalf("reactivation after failed flush: %v", err)
		}
	}
}

func TestCommandStorageRecycledAfterFailure(t *testing.T) {
	for _, panics := range []bool{false, true} {
		world := NewWorld()
		commands := world.Commands()
		if panics {
			bundle := NewBundle(1)
			bundle.PutEntity(func(Entity) testPosition { panic("build failed") })
			commands.SpawnPrepared(world.PrepareBundle(bundle))
		} else {
			commands.Insert(Entity(0), testPosition{})
		}
		bundle := NewBundle(1)
		bundle.Put(testPosition{})
		reserved := commands.Spawn(bundle)
		commands.SpawnPrepared(world.PrepareBundle(bundle))
		func() {
			defer func() {
				if value := recover(); (value != nil) != panics {
					t.Fatalf("panic=%v, want panic=%v", value, panics)
				}
			}()
			if err := world.FlushCommands(); err == nil {
				t.Fatal("expected command error")
			}
		}()
		assertCommandStorageRecycled(t, commands)
		if world.IsAlive(reserved) || world.EntityCount() != 0 || len(world.free) != world.EntitySlots() {
			t.Fatal("failed flush retained a reserved entity")
		}
		entity := commands.Spawn(bundle)
		if err := world.FlushCommands(); err != nil || !world.IsAlive(entity) {
			t.Fatalf("flush after failure: alive=%v err=%v", world.IsAlive(entity), err)
		}
	}
}

func BenchmarkCommandSpawnPreparedRecycled(b *testing.B) {
	world := NewWorld()
	spawner := world.NewSpawner1[benchmarkPosition]()
	spawner.Reserve(1)
	bundle := NewBundle(1)
	bundle.Put(benchmarkPosition{})
	prepared := world.PrepareBundle(bundle)
	run := func() {
		entity := world.Commands().SpawnPrepared(prepared)
		if err := world.FlushCommands(); err != nil {
			b.Fatal(err)
		}
		world.Despawn(entity)
	}
	run()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		run()
	}
}
