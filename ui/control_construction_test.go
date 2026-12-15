package ui

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/scene"
)

func TestControlConstructionSharesInteractionAndPreservesAuthoredState(t *testing.T) {
	world := ecs.NewWorld()
	opts := ControlOptions{X: 12, Y: 8, Width: 90, Height: 32, StackIndex: 7, Disabled: true, PassThrough: true}
	button := SpawnButton(world, ButtonOptions{
		X: opts.X, Y: opts.Y, Width: opts.Width, Height: opts.Height, Theme: Theme{StackIndex: opts.StackIndex},
		Disabled: opts.Disabled, PassThrough: opts.PassThrough, Label: "Save",
	})
	plain := SpawnControl(world, opts, Button{})
	transform := scene.UITransformFromXY(20, 40)
	state := scene.InputState2D{Hovered: true, Pressed: true}
	authored := world.NewSpawner4[scene.UITransform, scene.InputState2D, Control, scene.Visibility]()
	bound := authored.Spawn(transform, state, Control{Selected: true}, scene.Visibility{})
	before := world.EntityCount()
	if err := BindControl(world, bound, opts, Button{}); err != nil {
		t.Fatal(err)
	}
	for _, entity := range []ecs.Entity{button, plain, bound} {
		if !world.Has[Button](entity) || !world.Has[Control](entity) || !world.Has[scene.InputState2D](entity) {
			t.Fatalf("incomplete control %v", entity)
		}
		if got := world.GetRef[scene.InputTarget2D](entity); got == nil || !got.Disabled || !got.PassThrough || got.Width != 90 || got.Height != 32 {
			t.Fatalf("input target = %+v", got)
		}
		if *world.GetRef[scene.Size2D](entity) != (scene.Size2D{Width: 90, Height: 32}) || *world.GetRef[scene.UIStackIndex](entity) != 7 {
			t.Fatal("inconsistent geometry")
		}
		if world.Has[Part[BodyPart]](entity) != (entity == button) {
			t.Fatal("only the complete button should own a body")
		}
	}
	if world.EntityCount() != before || *world.GetRef[scene.UITransform](bound) != transform || world.GetRef[scene.Visibility](bound).Visible {
		t.Fatal("binding replaced authored visuals")
	}
	if *world.GetRef[scene.InputState2D](bound) != state || !world.GetRef[Control](bound).Selected {
		t.Fatal("binding replaced interaction state")
	}
	if _, ok := world.GetResource[*runtimeSystems](); ok {
		t.Fatal("plain buttons forced runtime initialization")
	}
}

func TestControlConstructionSharesTextModes(t *testing.T) {
	world := ecs.NewWorld()
	opts := ControlOptions{Width: 140, Height: 36}
	text := TextOptions{Width: opts.Width, Height: opts.Height, Value: "你好", Password: true, Wrap: true}
	input := SpawnInput(world, text)
	area := SpawnTextarea(world, text)
	single := TextControl[Input]{Value: text.Value, Password: true}
	bound := SpawnControl(world, opts, single)
	check := func(native ecs.Entity) {
		t.Helper()
		if *world.GetRef[TextField](native) != *world.GetRef[TextField](bound) || *world.GetRef[scene.ClipRect2D](native) != *world.GetRef[scene.ClipRect2D](bound) {
			t.Fatal("field or clip differs from native control")
		}
		if world.Has[Input](bound) != (native == input) || world.Has[Textarea](bound) != (native == area) || world.Has[textFieldMaskCache](bound) != (native == input) || world.Has[nativeFieldVisuals](bound) {
			t.Fatal("unexpected text mode, password cache or generated visuals")
		}
	}
	check(input)
	if err := BindControl(world, bound, opts, TextControl[Textarea]{Value: text.Value, Password: true, Wrap: true, Padding: 6}); err != nil {
		t.Fatal(err)
	}
	check(area)
	if got := world.GetRef[Textarea](bound); !got.Wrap || got.Padding != 6 {
		t.Fatal("multiline options were lost")
	}
	if err := BindControl(world, bound, opts, single); err != nil {
		t.Fatal(err)
	}
	check(input)
}

func TestControlConstructionInheritsButtonStyles(t *testing.T) {
	world := ecs.NewWorld()
	style := ButtonStyle{Body: NewStateStyle(ColorSurface(graphics.White))}
	button := SpawnButton(world, ButtonOptions{Style: &style})
	menu := SpawnMenu(world, MenuOptions{Style: &MenuStyle{Trigger: style}})
	group := SpawnButtonGroup(world, ButtonGroupOptions[int]{
		Style: &ButtonGroupStyle{Button: style}, Items: []ButtonGroupItem[int]{{Label: "One"}},
	})
	for _, entity := range []ecs.Entity{button, menu, world.GetRef[ButtonGroup](group).Buttons[0]} {
		if world.Has[StyleOverride[ButtonStyle]](entity) != (entity == button) {
			t.Fatalf("incorrect style ownership for %v", entity)
		}
		if world.GetRef[scene.UIShape2D[scene.UIBackground]](entity).Shape != style.Body.Normal.Background {
			t.Fatalf("incorrect initial surface for %v", entity)
		}
	}
}

func TestControlConstructionScrollParts(t *testing.T) {
	world := ecs.NewWorld()
	field := SpawnTextarea(world, TextOptions{Radius: 4})
	area := SpawnScrollArea(world, ScrollAreaOptions{Radius: 6})
	for _, owner := range []ecs.Entity{field, area} {
		track, _ := FindPart[ScrollTrackHorizontalPart, SurfaceStyle](world, owner)
		thumb, _ := FindPart[ScrollThumbVerticalPart, SurfaceStyle](world, owner)
		for _, part := range []ecs.Entity{track, thumb} {
			clip, ok := world.Get[scene.ClipExempt2D](part)
			if !ok || clip.ParentOnly != (owner == area) {
				t.Fatalf("unexpected scroll clipping for %v", part)
			}
			radius, ok := world.Get[CornerRadius](part)
			if ok != (owner == area) || ok && radius != 6 {
				t.Fatalf("unexpected scroll radius for %v", part)
			}
		}
	}
}

func TestButtonInitialLabelGeometry(t *testing.T) {
	world := newUIWorld(t)
	for _, opts := range []ButtonOptions{
		{Label: "Save", Width: 120, Height: 32},
		{Label: "AV 保存", FontSize: 13.5, DPI: 93, Height: 35},
		{Label: "Default", FontSize: -1, Width: 120, Height: 40},
		{Label: "AV", Icon: IconStyle{Fallback: "+", Width: 14}, ContentAlign: ButtonContentCenter, Width: 98, Height: 36},
	} {
		button := SpawnButton(world, opts)
		label, ok := FindPart[LabelPart, scene.Text2D](world, button)
		if !ok {
			t.Fatal("missing button label")
		}
		text := world.GetRef[scene.Text2D](label)
		transform := world.GetRef[scene.UITransform](label)
		_, lineHeight, ok := scene.MeasureTextValue2D(text, text.Value)
		if !ok || transform.Translation.Y.Value != (opts.Height-lineHeight)*.5 {
			t.Fatalf("label %q has y=%v for line height %v", opts.Label, transform.Translation.Y.Value, lineHeight)
		}
		face := text.Font.FontFace(text.FontSize, text.DPI)
		width, _, _ := text.Font.MeasureString(face, opts.Label)
		if opts.Width == 0 && world.GetRef[scene.Size2D](button).Width != float32(width)+28 {
			t.Fatalf("auto-sized button %q has incorrect width", opts.Label)
		}
	}
}

func TestButtonDefaultsStayIndependent(t *testing.T) {
	world := ecs.NewWorld()
	first := SpawnButton(world, ButtonOptions{})
	world.GetMut[scene.Visibility](first).Visible = false
	*world.GetMut[scene.Anchor](first) = scene.AnchorCenter
	world.GetMut[scene.UIGlobalTransform](first).Matrix[0] = 2
	for _, target := range []*ecs.World{world, ecs.NewWorld()} {
		button := SpawnButton(target, ButtonOptions{})
		if !target.GetRef[scene.Visibility](button).Visible || *target.GetRef[scene.Anchor](button) != scene.AnchorTopLeft ||
			*target.GetRef[scene.UIGlobalTransform](button) != (scene.UIGlobalTransform{}) {
			t.Fatal("new button inherited changes to an earlier button")
		}
	}
}

// Include the first layout so moving work out of the constructor is visible.
func BenchmarkButtonFirstSync(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		world := ecs.NewWorld()
		RegisterRuntimeFeature[Widgets](world)
		for range 20 {
			SpawnButton(world, ButtonOptions{Width: 120, Height: 32, Label: "Save"})
		}
		if err := Sync(world); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkControlConstruction(b *testing.B) {
	for _, name := range []string{"Button", "Bind", "Text", "Menu", "Scroll", "Number"} {
		b.Run(name, func(b *testing.B) {
			opts := ControlOptions{Width: 120, Height: 32}
			items := []string{"Copy", "Paste", "Delete"}
			b.ReportAllocs()
			for b.Loop() {
				world := ecs.NewWorld()
				for range 20 {
					switch name {
					case "Button":
						SpawnButton(world, ButtonOptions{Width: 120, Height: 32, Label: "Save"})
					case "Bind":
						if err := BindControl(world, spawnAnchor(world, 0, 0), opts, Button{}); err != nil {
							b.Fatal(err)
						}
					case "Text":
						SpawnTextarea(world, TextOptions{Width: 120, Height: 60, Value: "abc"})
					case "Menu":
						SpawnMenu(world, MenuOptions{Width: 120, Height: 32, Items: items})
					case "Scroll":
						SpawnScrollArea(world, ScrollAreaOptions{Width: 120, Height: 32, ContentHeight: 200})
					case "Number":
						SpawnNumberInput(world, NumberInputOptions{Width: 120, Height: 32, Value: "2"})
					}
				}
			}
		})
	}
}
