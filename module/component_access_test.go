package module

import (
	"errors"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/ui"
)

func TestVisualSlotOnlyChangesThroughSlot(t *testing.T) {
	f := visualTestFixture(t, true)
	must(t, f.label.SetVisual(f.output))
	c := f.client
	content := c.Content()
	e, err := content.Element("label")
	must(t, err)
	revision := f.label.Revision()
	leases := f.pool.Leases()
	for _, err := range []error{
		c.Set(f.label.Root(), scene.RenderOutput2D{}),
		c.Remove[scene.RenderOutput2D](f.label.Root()),
		content.Insert(e, scene.RenderOutput2D{}),
		content.BindControl("label", scene.RenderOutput2D{}),
	} {
		if !errors.Is(err, ErrOwnership) {
			t.Fatalf("visual write returned %v", err)
		}
	}
	if content.Ref[scene.RenderOutput2D](e) != nil || content.Mut[scene.RenderOutput2D](e) != nil ||
		content.SetIfChanged(e, scene.RenderOutput2D{}) || content.Has[scene.RenderOutput2D](e) {
		t.Fatal("raw output lease exposed")
	}
	for range content.Query[scene.RenderOutput2D]() {
		t.Fatal("output exposed via query")
	}
	for range content.Query2[scene.Visibility, scene.RenderOutput2D]() {
		t.Fatal("output exposed via paired query")
	}
	value, ok := f.label.Visual()
	actual, exists := f.r.world.Get[scene.RenderOutput2D](e)
	if !ok || !value.Valid() || !exists || actual.Handle != value || revision.stale() || f.pool.Leases() != leases {
		t.Fatal("slot and entity diverged")
	}
	must(t, f.label.SetVisual(RenderOutputHandle{}))
	if f.pool.Leases() != leases-1 || !revision.stale() {
		t.Fatal("clearing the slot did not release its lease")
	}
}

func TestContentProtectsEngineHierarchyAndBundles(t *testing.T) {
	r, a, b := boundaryContent(t)
	if _, ok := a.Get[scene.Parent](a.Root()); ok || a.Ref[scene.Parent](a.Root()) != nil {
		t.Fatal("placement proxy exposed")
	}
	if a.Mut[scene.Activity](a.Root()) != nil || a.SetIfChanged(a.Root(), scene.UIStackIndex(300)) ||
		!errors.Is(a.Insert(a.Root(), scene.SiblingOrder(5)), ErrOwnership) {
		t.Fatal("engine activity or order is writable")
	}
	if err := a.Insert(a.Root(), scene.InputRoute2D{}); !errors.Is(err, ErrOwnership) {
		t.Fatal("module was able to register a callback receiving the engine world")
	}
	must(t, r.world.Insert(a.Root(), scene.InputRoute2D{}))
	if a.Has[scene.InputRoute2D](a.Root()) || a.Mut[scene.InputRoute2D](a.Root()) != nil {
		t.Fatal("module acquired an engine input route")
	}
	before := r.world.EntityCount()
	for _, build := range []func(){
		func() {
			bundle := ecs.NewBundle(1)
			bundle.Put(scene.RenderOutput2D{})
			a.Spawn(bundle)
		},
		func() {
			bundle := ecs.NewBundle(1)
			bundle.PutEntity(func(ecs.Entity) scene.RenderOutput2D {
				t.Fatal("built an engine-owned component")
				return scene.RenderOutput2D{}
			})
			a.Spawn(bundle)
		},
		func() {
			bundle := ecs.NewBundle(1)
			bundle.PutEntity(func(ecs.Entity) scene.Parent { return scene.Parent{Entity: b.Root()} })
			a.Spawn(bundle)
		},
		func() { a.SpawnNode(ui.NodeOptions{}, scene.RenderOutput2D{}) },
		func() { a.SpawnNode(ui.NodeOptions{}, scene.InputRoute2D{}) },
	} {
		func() {
			defer func() {
				if recover() != ErrOwnership || r.world.EntityCount() != before {
					t.Fatal("protected spawn did not fail before mutation")
				}
			}()
			build()
		}()
	}
}
