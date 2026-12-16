package ui

import (
	"strings"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
	"github.com/onix-engine/onix/ui/html"
)

func TestRuntimeSystemsRequireExplicitFeatures(t *testing.T) {
	world := ecs.NewWorld()
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if _, ok := world.GetResource[*runtimeSystems](); ok {
		t.Fatal("UI sync installed an implicit runtime profile")
	}

	RegisterRuntimeFeature[Widgets](world)
	systems, ok := world.GetResource[*runtimeSystems]()
	if !ok || systems == nil || systems.update[0].run == nil || systems.sync[0].run == nil || systems.afterLayout[0].run == nil {
		t.Fatal("widget runtime systems were not registered")
	}
	RegisterRuntimeFeature[Widgets](world)
	if systems.update[1].run != nil || systems.sync[1].run != nil || systems.afterLayout[1].run != nil {
		t.Fatal("widget runtime systems were registered twice")
	}
}

func TestHTMLAndAllWidgetsSyncDoesNotAllocateAfterWarmup(t *testing.T) {
	world := ecs.NewWorld()
	RegisterRuntimeFeature[HTMLRenderer](world)
	RegisterRuntimeFeature[AllWidgets](world)
	if err := Sync(world); err != nil {
		t.Fatal(err)
	}
	if allocations := testing.AllocsPerRun(100, func() {
		if err := Sync(world); err != nil {
			t.Fatal(err)
		}
	}); allocations != 0 {
		t.Fatalf("combined sync allocated %.0f objects, want 0", allocations)
	}
}

func TestExplicitHTMLSyncEnablesWidgetBridge(t *testing.T) {
	world := ecs.NewWorld()
	RegisterRuntimeFeature[Widgets](world)
	areas := world.NewSpawner1[scene.UIScroll]()
	area := areas.Spawn(scene.UIScroll{Position: mgl32.Vec2{0, -10}})
	contents := world.NewSpawner2[html.ScrollContent, scene.UITransform]()
	content := contents.Spawn(html.ScrollContent{Area: area, Y: 30}, scene.NewUITransform())
	checkY := func(want float32) {
		t.Helper()
		if err := SyncAfterLayout(world); err != nil {
			t.Fatal(err)
		}
		if got := world.GetRef[scene.UITransform](content).Translation.Y.Value; got != want {
			t.Fatalf("HTML scroll position = %v, want %v", got, want)
		}
	}
	checkY(0)
	if err := SyncHTML(world); err != nil {
		t.Fatal(err)
	}
	checkY(20)
	RegisterRuntimeFeature[HTMLRenderer](world)
	world.GetMut[scene.UIScroll](area).Position[1] = -15
	checkY(15)
	if allocations := testing.AllocsPerRun(100, func() { checkY(15) }); allocations != 0 {
		t.Fatalf("warm scroll sync allocated %g objects", allocations)
	}
}

func TestHTMLAndWidgetsShareOneControlPass(t *testing.T) {
	for _, order := range []string{"html first", "widgets first", "all widgets first", "upgrade widgets"} {
		t.Run(order, func(t *testing.T) {
			world := ecs.NewWorld()
			world.InsertResource(input.NewState())
			checkbox := SpawnCheckbox(world, CheckboxOptions{Width: 100, Height: 24})
			tap := func(entity ecs.Entity) {
				t.Helper()
				world.WriteMessage(scene.InputEvent{Entity: entity, Kind: scene.InputEventTap})
				if err := UpdateSystem("").Run(world); err != nil {
					t.Fatal(err)
				}
			}
			switch order {
			case "html first":
				RegisterRuntimeFeature[HTMLRenderer](world)
				tap(checkbox)
				if world.GetRef[Toggle[bool]](checkbox).Value {
					t.Fatal("HTML alone activated a native checkbox")
				}
				RegisterRuntimeFeature[Widgets](world)
			case "widgets first":
				RegisterRuntimeFeature[Widgets](world)
				RegisterRuntimeFeature[HTMLRenderer](world)
			case "all widgets first":
				RegisterRuntimeFeature[AllWidgets](world)
				RegisterRuntimeFeature[HTMLRenderer](world)
			case "upgrade widgets":
				RegisterRuntimeFeature[HTMLRenderer](world)
				RegisterRuntimeFeature[Widgets](world)
				RegisterRuntimeFeature[AllWidgets](world)
			}
			RegisterRuntimeFeature[HTMLRenderer](world)
			RegisterRuntimeFeature[Widgets](world)
			systems := runtimeSystemsFor(world)
			for _, stage := range [...][runtimeSystemCapacity]runtimeStep{systems.update, systems.sync, systems.afterLayout} {
				count := 0
				for _, step := range stage {
					if step.controls {
						count++
					}
				}
				if count != 1 {
					t.Fatalf("registered %d control passes, want 1", count)
				}
			}
			surface := html.New(`<select id="choice"><option>One</option><option>Two</option></select>`)
			surface.Width, surface.Height = 150, 60
			surface.Font = notosanssc.NotoSansSCRegular
			bundle := ecs.NewBundle(1)
			bundle.Put(surface)
			owner := world.Spawn(bundle)
			if err := Sync(world); err != nil {
				t.Fatal(err)
			}
			selectEntity := htmlControlByID(t, world, owner, "choice")
			tap(selectEntity)
			if !world.GetRef[html.Control](selectEntity).Open {
				t.Fatal("HTML select did not open on tap")
			}
			tap(checkbox)
			if !world.GetRef[Toggle[bool]](checkbox).Value {
				t.Fatal("native checkbox did not toggle on tap")
			}
		})
	}
}

func TestHTMLRendererSynchronizesHTMLComponents(t *testing.T) {
	world := ecs.NewWorld()
	component := html.New(`<div>runtime html</div>`)
	component.Width, component.Height = 160, 80
	component.Font = notosanssc.NotoSansSCRegular
	bundle := ecs.NewBundle(1)
	bundle.Put(component)
	owner := world.Spawn(bundle)

	RegisterRuntimeFeature[HTMLRenderer](world)
	if err := Sync(world); err != nil {
		t.Fatal(err)
	}
	found := false
	for entity, access := range world.Query[scene.Text2D]().All {
		text := access.Get()

		parent, ok := world.Get[scene.Parent](entity)
		if ok && parent.Entity == owner && strings.Contains(text.Value.String(), "runtime") {
			found = true
		}
	}
	if !found {
		t.Fatal("HTML runtime did not create a text visual")
	}
}

func BenchmarkRuntimeFrame(b *testing.B) {
	for _, profile := range []string{"Widgets", "HTML", "Mixed"} {
		b.Run(profile, func(b *testing.B) {
			world := ecs.NewWorld()
			world.InsertResource(input.NewState())
			theme := DefaultTheme()
			theme.Font = notosanssc.NotoSansSCRegular
			world.InsertResource(theme)
			if profile != "HTML" {
				RegisterRuntimeFeature[Widgets](world)
				for range 32 {
					SpawnButton(world, ButtonOptions{Width: 120, Height: 32, Label: "Play"})
				}
			}
			if profile != "Widgets" {
				RegisterRuntimeFeature[HTMLRenderer](world)
				surface := html.New(`<div style="height:48px;overflow:auto"><button>hello</button><input value="test"><select><option>Hello</option></select><div style="height:500px">text</div></div>`)
				surface.Width, surface.Height, surface.Font = 320, 200, theme.Font
				spawner := world.NewSpawner1[html.Surface]()
				spawner.Spawn(surface)
			}
			stages := [...]ecs.SystemConfig{UpdateSystem(""), SyncSystem(""), SyncAfterLayoutSystem("")}
			frame := func() {
				for i := range stages {
					if err := stages[i].Run(world); err != nil {
						b.Fatal(err)
					}
				}
			}
			for range 10 {
				frame()
			}
			b.ReportAllocs()
			for b.Loop() {
				frame()
			}
		})
	}
}

func TestControlVariantsIndependentOfFeatureOrder(t *testing.T) {
	for _, order := range []string{"AW", "WA", "HAW", "WHA", "AH", "HA", "A"} {
		t.Run(order, func(t *testing.T) {
			world := ecs.NewWorld()
			for _, feature := range order {
				switch feature {
				case 'A':
					RegisterRuntimeFeature[AuthoredControls](world)
				case 'W':
					RegisterRuntimeFeature[Widgets](world)
				case 'H':
					RegisterRuntimeFeature[HTMLRenderer](world)
				}
			}
			visuals := world.NewSpawner1[scene.Visibility]()
			checked := visuals.Spawn(scene.Visibility{})
			owners := world.NewSpawner2[Toggle[bool], Variants[ControlVariant]]()
			owner := owners.Spawn(Toggle[bool]{}, Variants[ControlVariant]{Items: []Variant[ControlVariant]{
				{Entity: checked, State: VariantChecked, Enabled: true},
			}})
			for _, value := range []bool{true, false} {
				world.GetMut[Toggle[bool]](owner).Value = value
				if err := Sync(world); err != nil {
					t.Fatal(err)
				}
				if err := SyncAfterLayout(world); err != nil {
					t.Fatal(err)
				}
				assertVisibility(t, world, checked, value)
			}
		})
	}
}

func TestAfterLayoutSkipsOnlyUnchangedControlPass(t *testing.T) {
	world := ecs.NewWorld()
	RegisterRuntimeFeature[Widgets](world)
	systems := runtimeSystemsFor(world)
	calls := 0
	systems.afterLayout[0].run = func(*ecs.SystemContext) error { calls++; return nil }
	run := func(f func(*ecs.World) error) {
		t.Helper()
		if err := f(world); err != nil {
			t.Fatal(err)
		}
	}
	run(Sync)
	run(SyncAfterLayout)
	if calls != 0 {
		t.Fatal("repeated unchanged control work")
	}
	run(Sync)
	world.InsertResource(scene.ViewportSize{Width: 40})
	run(SyncAfterLayout)
	run(Sync)
	world.SetQueryScope(&ecs.QueryScope{})
	run(SyncAfterLayout)
	run(SyncAfterLayout)
	if calls != 3 {
		t.Fatalf("missed layout, scope or independent sync, got %d calls", calls)
	}
}

func TestControlSizesRespectScopeChanges(t *testing.T) {
	world := ecs.NewWorld()
	spawn := world.NewSpawner3[Control, scene.InputTarget2D, scene.Size2D]()
	a := spawn.Spawn(Control{}, scene.InputTarget2D{Width: 20}, scene.Size2D{})
	b := spawn.Spawn(Control{}, scene.InputTarget2D{Width: 30}, scene.Size2D{})
	scope := &ecs.QueryScope{}
	scope.Reset([]ecs.Entity{a})
	world.SetQueryScope(scope)
	syncControls(world)
	if world.GetRef[scene.Size2D](a).Width != 20 || world.GetRef[scene.Size2D](b).Width != 0 {
		t.Fatal("sync crossed scope")
	}
	scope.Reset([]ecs.Entity{b})
	syncControls(world)
	if world.GetRef[scene.Size2D](b).Width != 30 {
		t.Fatal("scope change left stale size")
	}
}
