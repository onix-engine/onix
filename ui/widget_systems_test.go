package ui

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/scene"
)

func TestWidgetsEnableBehaviorsPerWorld(t *testing.T) {
	world := ecs.NewWorld()
	other := ecs.NewWorld()
	RegisterRuntimeFeature[Widgets](other)
	SpawnButton(other, ButtonOptions{Width: 80, Height: 24, Label: "Play"})

	// Constructors can run before installation, but must not start a stage.
	area := SpawnScrollArea(world, ScrollAreaOptions{Width: 80, Height: 40, ContentHeight: 200})
	content := SpawnScrollContent(world, area, 0, 25)
	if err := SyncAfterLayout(world); err != nil {
		t.Fatal(err)
	}
	if got := world.GetRef[scene.UITransform](content).Translation.Y.Value; got != 25 {
		t.Fatalf("unscheduled scroll changed position to %v", got)
	}
	if runtimeSystemsFor(world).sync[0].run != nil {
		t.Fatal("creating a widget implicitly installed the control pass")
	}
	RegisterRuntimeFeature[Widgets](world)
	world.GetMut[scene.UIScroll](area).Position[1] = -10
	if err := SyncAfterLayout(world); err != nil {
		t.Fatal(err)
	}
	if got := world.GetRef[scene.UITransform](content).Translation.Y.Value; got != 15 {
		t.Fatalf("pre-existing scroll content at %v, want 15", got)
	}
	SpawnMenu(world, MenuOptions{Width: 80, Height: 24, Items: []string{"Open"}})
	SpawnSelector(world, SelectorOptions{Width: 80, Height: 24, Options: []string{"One"}})
	RegisterRuntimeFeature[Widgets](world)
	enabled := widgetsFor(world)
	if enabled.scroll == nil || enabled.menus == nil || enabled.selectors == nil || enabled.fields != nil {
		t.Fatal("late registration lost a behavior or enabled unrelated text editing")
	}
	buttons := widgetsFor(other)
	if buttons.scroll != nil || buttons.menus != nil || buttons.selectors != nil || buttons.fields != nil || buttons.joystick != nil {
		t.Fatal("button world inherited optional behaviors")
	}
}

func TestWidgetsCanStartEditingAfterInstallation(t *testing.T) {
	for _, mode := range []string{"spawn", "bind", "raw"} {
		t.Run(mode, func(t *testing.T) {
			world := ecs.NewWorld()
			state := input.NewState()
			world.InsertResource(state)
			RegisterRuntimeFeature[Widgets](world)
			if err := UpdateSystem("").Run(world); err != nil {
				t.Fatal(err)
			}
			var field ecs.Entity
			switch mode {
			case "spawn":
				field = SpawnTextarea(world, TextOptions{Width: 120, Height: 40, Value: "A"})
			case "bind":
				field = SpawnControl(world, ControlOptions{}, Button{})
				if err := BindControl(world, field, ControlOptions{Width: 120, Height: 40}, TextControl[Input]{Value: "A"}); err != nil {
					t.Fatal(err)
				}
			case "raw":
				fields := world.NewSpawner3[Control, Input, TextField]()
				field = fields.Spawn(Control{}, Input{}, TextField{Value: "A"})
				RegisterRuntimeFeature[AllWidgets](world)
				RegisterRuntimeFeature[AllWidgets](world)
			}
			if !FocusControl(world, field) {
				t.Fatal("could not focus field")
			}
			state.CommitText("!")
			if err := UpdateSystem("").Run(world); err != nil {
				t.Fatal(err)
			}
			if got := world.GetRef[TextField](field).Value; got != "A!" {
				t.Fatalf("edited value = %q, want A!", got)
			}
		})
	}
}
