package module

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

func TestScopeVersionsTrackMembershipInsteadOfStorage(t *testing.T) {
	compiled, registry, probe := managerFixture(t)
	r := newFixture(t, compiled, registry, Options{})
	_, err := r.Manager().StartEntry()
	must(t, err)
	s := r.world.NewSpawner1[scene.Parent]()
	left := s.Spawn(scene.Parent{Entity: probe.buttons[0].root})
	right := s.Spawn(scene.Parent{Entity: probe.buttons[0].root})
	child := s.Spawn(scene.Parent{Entity: left})
	r.SyncScopes()
	_, version := r.world.QueryScopeKey()
	hierarchy := r.scopeHierarchy
	must(t, r.world.Insert(child, scopeProbe{}))
	r.SyncScopes()
	if _, got := r.world.QueryScopeKey(); got != version || r.scopeHierarchy != hierarchy {
		t.Fatal("unrelated component migration reset execution caches")
	}
	r.world.GetMut[scene.Parent](child).Entity = right
	r.SyncScopes()
	if _, got := r.world.QueryScopeKey(); got != version || r.entityContext(child) != probe.buttons[0] {
		t.Fatal("same-scene reparent changed membership or lost ownership")
	}
	_, err = r.Manager().Preload(ScenePreloadRequest{Scene: "game.json"})
	must(t, err)
	_, version = r.world.QueryScopeKey()
	r.world.GetMut[scene.Parent](child).Entity = probe.buttons[1].root
	r.SyncScopes()
	if _, got := r.world.QueryScopeKey(); got == version || r.entityContext(child) != probe.buttons[1] {
		t.Fatal("cross-scene reparent did not update membership and ownership")
	}
	for range r.world.Query[scopeProbe]().All {
		t.Fatal("preloaded descendant entered execution scope")
	}
}

func TestSceneScopesKeepSharedEntitiesAcrossTransitionsAndReuse(t *testing.T) {
	compiled, registry, _ := managerFixture(t)
	for i := range compiled.Scenes {
		compiled.Scenes[i].ExitPolicy = project.SceneExitRetain
	}
	r := newFixture(t, compiled, registry, Options{})
	w := r.world
	probes := w.NewSpawner1[scopeProbe]()
	shared := probes.Spawn(scopeProbe{})
	main, err := r.Manager().StartEntry()
	must(t, err)
	children := w.NewSpawner1[scene.Parent]()
	child := children.Spawn(scene.Parent{Entity: main.modules[0].root})
	game, err := r.Manager().Preload(ScenePreloadRequest{Scene: "game.json"})
	must(t, err)
	check := func(active *Scene, runs, renders bool) {
		t.Helper()
		if !w.InQueryScope(shared) || !w.InQueryScope(active.uiRoot) || w.InQueryScope(child) != runs {
			t.Fatal("wrong running membership")
		}
		previous := w.SetQueryScope(r.RenderScope())
		defer w.SetQueryScope(previous)
		if !w.InQueryScope(shared) || !w.InQueryScope(active.worldRoot) || w.InQueryScope(child) != renders {
			t.Fatal("wrong render membership")
		}
	}
	check(main, true, true)
	must(t, r.Manager().Activate(game, SceneActivationOptions{Overlay: true}))
	must(t, r.Dispatch())
	check(game, false, true)
	w.Despawn(child)
	reused := probes.Spawn(scopeProbe{})
	if child.PickingID() != reused.PickingID() {
		t.Fatal("fixture did not reuse the child slot")
	}
	child = reused
	r.SyncScopes()
	check(game, true, true)
	if r.entityContext(child) != nil {
		t.Fatal("a shared entity inherited the previous generation's owner")
	}
	must(t, w.Insert(child, scene.Parent{Entity: game.modules[0].root}))
	must(t, r.Manager().Activate(main, SceneActivationOptions{}))
	must(t, r.Dispatch())
	check(main, false, false)
	if r.entityContext(child) != &game.modules[0] {
		t.Fatal("a hidden descendant lost its new owner")
	}
	must(t, r.Manager().Activate(game, SceneActivationOptions{}))
	must(t, r.Dispatch())
	check(game, true, true)
}

func BenchmarkScopeUnrelatedMigration(b *testing.B) {
	compiled, _ := compileFixture(b, map[string]string{"resources/scenes/main.json": `{"modules":[]}`})
	r := newFixture(b, compiled, Registry{}, Options{})
	_, err := r.Manager().StartEntry()
	must(b, err)
	s := r.world.NewSpawner1[scene.Parent]()
	var entity ecs.Entity
	for range 10000 {
		entity = s.Spawn(scene.Parent{})
	}
	step := func() {
		must(b, r.world.Insert(entity, scopeProbe{}))
		r.SyncScopes()
		r.world.Remove[scopeProbe](entity)
		r.SyncScopes()
	}
	step()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		step()
	}
}
