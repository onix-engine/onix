package module

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
)

func TestPrefabScopeAndLifetime(t *testing.T) {
	r, a, b := boundaryContent(t)
	reject := func(want error, run func()) {
		t.Helper()
		before := r.world.EntityCount()
		defer func() {
			if got := recover(); got != want || before != r.world.EntityCount() {
				t.Fatalf("spawn rejection = %v, want %v without mutating the world", got, want)
			}
		}()
		run()
	}
	parent := a.Spawn(ecs.NewBundle(0))
	bundle := ecs.NewBundle(6)
	bundle.Put(scene.Parent{Entity: parent})
	bundle.Put(scene.UIStackIndex(700))
	bundle.PutEntity(func(e ecs.Entity) ecs.Entity { return e })
	p := a.PreparePrefab(bundle)
	reject(ErrOwnership, func() { b.PreparePrefab(bundle) })
	reject(ErrOwnership, func() { b.SpawnPrefab(p) })
	reject(ErrOwnership, func() { a.SpawnPrefab(Prefab{}) })
	unsafe := ecs.NewBundle(1)
	unsafe.PutEntity(func(ecs.Entity) scene.RenderOutput2D {
		t.Fatal("evaluated protected builder")
		return scene.RenderOutput2D{}
	})
	reject(ErrOwnership, func() { a.PreparePrefab(unsafe) })
	first, second := a.SpawnPrefab(p), a.SpawnPrefab(p)
	must(t, r.flushStructural())
	for _, e := range []ecs.Entity{first, second} {
		id, ok := a.Get[ecs.Entity](e)
		attachment, _ := a.Get[scene.Parent](e)
		order, _ := a.Get[scene.UIStackIndex](e)
		if !ok || id != e || attachment.Entity != parent || order != 700 || b.IsAlive(e) {
			t.Fatal("prefab identity, parent, order or ownership lost")
		}
	}
	if !a.Despawn(parent) || a.IsAlive(first) || a.IsAlive(second) {
		t.Fatal("prefab children survived parent destruction")
	}
	reject(ErrOwnership, func() { a.SpawnPrefab(p) })
	must(t, a.context.Dispose())
	reject(ErrDisposed, func() { a.SpawnPrefab(p) })
}

func TestPrefabDeferredDefaultsAndCapacity(t *testing.T) {
	r, a, b := boundaryContent(t)
	bundle := ecs.NewBundle(6)
	bundle.Put(scene.Parent{})
	bundle.Put(scene.Activity{})
	bundle.Put(boundaryValue{42})
	p := a.PreparePrefab(bundle)
	trigger := a.Spawn(ecs.NewBundle(0))
	must(t, a.Insert(trigger, boundaryValue{1}))
	var spawned ecs.Entity
	for range a.Query[boundaryValue]() {
		spawned = a.SpawnPrefab(p)
		must(t, a.Insert(spawned, boundaryExtra{2}))
		if r.world.IsAlive(spawned) || !a.owns(spawned) || b.owns(spawned) {
			t.Fatal("reserved prefab exposed early or lost ownership")
		}
		for e := range a.Query[boundaryValue]() {
			if e != trigger {
				t.Fatal("nested query included a deferred spawn")
			}
		}
	}
	value, _ := a.Get[boundaryValue](spawned)
	parent, _ := a.Get[scene.Parent](spawned)
	active, _ := a.Get[scene.Activity](spawned)
	if value.Number != 42 || !a.Has[boundaryExtra](spawned) || parent.Entity != a.Root() || !active.Active {
		t.Fatal("prefab defaults or reserved writes not committed")
	}
	before := r.world.EntityCount()
	r.options.CommandCapacity = 2
	for range a.Query[boundaryExtra]() {
		func() {
			defer func() {
				if recover() != ErrCommandFull || r.privateCommands != 0 || len(r.pendingEntities) != 0 {
					t.Fatal("insufficient capacity reserved a partial spawn")
				}
			}()
			a.SpawnPrefab(p)
		}()
	}
	if before != r.world.EntityCount() {
		t.Fatal("capacity failure left an entity")
	}
}

func warmPrefab(tb testing.TB, deferred bool) func() {
	tb.Helper()
	_, a, _ := boundaryContent(tb)
	bundle := ecs.NewBundle(4)
	bundle.Put(boundaryValue{1})
	p := a.PreparePrefab(bundle)
	step := func() {
		if !a.Despawn(a.SpawnPrefab(p)) {
			panic(ErrOwnership)
		}
	}
	if deferred {
		must(tb, a.Insert(a.Root(), boundaryExtra{}))
		spawn := step
		step = func() {
			for range a.Query[boundaryExtra]() {
				spawn()
			}
		}
	}
	for range 16 {
		step()
	}
	return step
}

func TestPrefabWarmAllocations(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		if n := testing.AllocsPerRun(100, warmPrefab(t, deferred)); n != 0 {
			t.Fatalf("spawn and despawn (deferred=%v) allocated %g", deferred, n)
		}
	}
}

func BenchmarkPrefab(b *testing.B) {
	for _, deferred := range []bool{false, true} {
		name := "immediate"
		if deferred {
			name = "deferred"
		}
		b.Run(name, func(b *testing.B) {
			step := warmPrefab(b, deferred)
			b.ReportAllocs()
			for b.Loop() {
				step()
			}
		})
	}
}
