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
	if buttons.scroll != nil || buttons.menus != nil || buttons.selectors != nil || buttons.fields != nil || buttons.joystick != nil ||
		buttons.checkbox != nil || buttons.progress != nil || buttons.number != nil || buttons.tabs != nil {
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

func TestOptionalWidgetsJoinRunningWorld(t *testing.T) {
	world := ecs.NewWorld()
	world.InsertResource(input.NewState())
	progress := SpawnProgress(world, ProgressOptions{Width: 100, Height: 8, Max: 10, Value: 4})
	RegisterRuntimeFeature[Widgets](world)
	if err := Sync(world); err != nil {
		t.Fatal(err)
	}
	fill := world.GetRef[Progress](progress).Fill
	if width := world.GetRef[scene.Size2D](fill).Width; width != 40 {
		t.Fatalf("progress before registration has fill width %v", width)
	}
	skin := skinFor(world, DefaultTheme())
	if skin.Checkbox.Mark.Hovered != nil || skin.Tab.Item.Off.Hovered != nil {
		t.Fatal("progress initialized unrelated widget styles")
	}

	check := SpawnCheckbox(world, CheckboxOptions{Width: 100, Height: 24})
	tabs := SpawnTab(world, TabOptions{Width: 120, Height: 80, Items: []TabItemSpec{{Label: "A"}, {Label: "B"}}})
	panel := SpawnTabPanel(world, tabs, TabPanelOptions{Index: 1})
	number := SpawnNumberInput(world, NumberInputOptions{Width: 100, Height: 24, Value: "4", Step: 2})
	RegisterRuntimeFeature[Widgets](world)
	world.GetMut[Tab](tabs).Selected = 1
	world.GetMut[Progress](progress).Changed = true
	if !FocusControl(world, number) {
		t.Fatal("number input could not receive focus")
	}
	world.WriteMessage(scene.InputEvent{Kind: scene.InputEventWheel, Entity: number, WheelY: 1})
	world.WriteMessage(scene.InputEvent{Kind: scene.InputEventTap, Entity: check})
	if err := UpdateSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if err := Sync(world); err != nil {
		t.Fatal(err)
	}
	if skin.Checkbox.Mark.Hovered == nil || skin.Tab.Item.Off.Hovered == nil {
		t.Fatal("late controls did not complete the cached style")
	}
	assertVisibility(t, world, panel, true)
	if !world.GetRef[Toggle[bool]](check).Value || !world.GetRef[Toggle[bool]](check).Changed {
		t.Fatal("checkbox did not respond to tap")
	}
	if got := world.GetRef[TextField](number).Value; got != "6" || !world.GetRef[NumberInput](number).Changed {
		t.Fatalf("number input after wheel = %q, want 6", got)
	}
	if world.GetRef[Progress](progress).Changed {
		t.Fatal("progress change flag was not reset")
	}
	if err := UpdateSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if world.GetRef[Toggle[bool]](check).Changed || world.GetRef[NumberInput](number).Changed {
		t.Fatal("change flags survived the next frame")
	}
}
