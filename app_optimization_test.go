package onix

import (
	"slices"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/scene"
)

func TestUpdateTransformIsPropagatedBeforeRender(t *testing.T) {
	app := NewApp()
	if err := app.InstallSystems[Transforms](); err != nil {
		t.Fatal(err)
	}
	spawner := app.World.NewSpawner1[scene.Transform]()
	entity := spawner.Spawn(scene.NewTransform())
	if err := app.AddSystem(StageUpdate, ecs.SystemConfig{Name: "move", System: func(context *ecs.SystemContext) error {
		pose := context.World.GetMut[scene.Transform](entity)
		pose.Translation[0] = 42
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.AddSystem(StageRender, ecs.SystemConfig{Name: "observe", After: []string{"sync_render_transform"}, System: func(context *ecs.SystemContext) error {
		pose, ok := context.World.Get[scene.GlobalTransform](entity)
		if !ok || pose.Matrix[12] != 42 {
			t.Fatalf("render observed stale transform: %+v", pose)
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Step(); err != nil {
		t.Fatal(err)
	}
}

func TestPhysicsSystemSetsShareTransformPropagation(t *testing.T) {
	app := NewApp()
	if err := app.InstallSystems[Physics2D](); err != nil {
		t.Fatal(err)
	}
	if err := app.InstallSystems[Physics3D](); err != nil {
		t.Fatal(err)
	}
	order, err := app.Schedule(StageFixedPostUpdate).Order()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(order, []string{"sync_physics_transform"}) {
		t.Fatalf("duplicate propagation: %v", order)
	}
}

func TestLateUITransformIsPropagatedBeforeExtraction(t *testing.T) {
	app := NewApp()
	if err := app.InstallSystems[UIWidgets](); err != nil {
		t.Fatal(err)
	}
	if err := app.InstallSystems[Render2D](); err != nil {
		t.Fatal(err)
	}
	spawner := app.World.NewSpawner1[scene.UITransform]()
	entity := spawner.Spawn(scene.NewUITransform())
	if err := app.AddSystem(StagePostUpdate, ecs.SystemConfig{Name: "late_ui_move", After: []string{"sync_ui_global_transform_after_layout"}, System: func(context *ecs.SystemContext) error {
		pose := context.World.GetMut[scene.UITransform](entity)
		pose.Translation.X = scene.Px(42)
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := app.AddSystem(StageRender, ecs.SystemConfig{Name: "observe_ui", After: []string{"sync_render_ui_transform"}, Before: []string{"extract_cameras"}, System: func(context *ecs.SystemContext) error {
		pose, ok := context.World.Get[scene.UIGlobalTransform](entity)
		if !ok || pose.Matrix[12] != 42 {
			t.Fatalf("render observed stale UI transform: %+v", pose)
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Step(); err != nil {
		t.Fatal(err)
	}
}

func TestRenderSynchronizationOrderAcrossInstallationOrders(t *testing.T) {
	for _, rendererFirst := range []bool{false, true} {
		app := NewApp()
		if rendererFirst {
			if err := app.InstallSystems[Render2D](); err != nil {
				t.Fatal(err)
			}
		}
		if err := app.InstallSystems[UIWidgets](); err != nil {
			t.Fatal(err)
		}
		if !rendererFirst {
			if err := app.InstallSystems[Render2D](); err != nil {
				t.Fatal(err)
			}
		}
		order, err := app.Schedule(StageRender).Order()
		if err != nil {
			t.Fatal(err)
		}
		world, ui, cameras := slices.Index(order, "sync_render_transform"), slices.Index(order, "sync_render_ui_transform"), slices.Index(order, "extract_cameras")
		if world < 0 || ui <= world || cameras <= ui {
			t.Fatalf("renderer first=%v, order=%v", rendererFirst, order)
		}
	}
}

func TestModuleAndUIShareRenderTransform(t *testing.T) {
	for _, first := range []bool{true, false} {
		app := NewApp()
		install := func() {
			if err := app.InstallSystems[UIHTML](); err != nil {
				t.Fatal(err)
			}
		}
		if first {
			install()
		}
		if _, err := app.LoadModules[module.BaseContent](appModuleFixture(t, "{}"), module.Registry{}, module.Options{}); err != nil {
			t.Fatal(err)
		}
		if !first {
			install()
		}
		order, err := app.Schedule(StageRender).Order()
		if err != nil {
			t.Fatal(err)
		}
		ui := slices.Index(order, "sync_render_ui_transform")
		if ui <= slices.Index(order, "sync_render_transform") || ui >= slices.Index(order, "extract_cameras") || slices.Contains(order, "sync_module_render_ui_transform") {
			t.Fatal(order)
		}
		app.Destroy()
	}
}
