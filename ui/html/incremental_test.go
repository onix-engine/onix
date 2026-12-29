package html

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/html/layout"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/scene"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
)

func incrementalHTMLFixture(tb testing.TB, source string) (*ecs.World, ecs.Entity) {
	tb.Helper()
	world := ecs.NewWorld()
	value := New(source)
	value.Width, value.Height, value.Font = 320, 200, notosanssc.NotoSansSCRegular
	bundle := ecs.NewBundle(1)
	bundle.Put(value)
	owner := world.Spawn(bundle)
	if err := Sync(world); err != nil {
		tb.Fatal(err)
	}
	return world, owner
}

func incrementalHTMLNode(tb testing.TB, world *ecs.World, owner ecs.Entity, id string) Node {
	tb.Helper()
	node, ok := NodeByID(world, owner, id)
	if !ok {
		tb.Fatalf("missing node %q", id)
	}
	return node
}

func incrementalSync(tb testing.TB, world *ecs.World) {
	tb.Helper()
	if err := Sync(world); err != nil {
		tb.Fatal(err)
	}
}

func TestHTMLMutationPaintIsLocalAndAllocationFree(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<style>.hot{color:#ff0000;background:#334455}#target{background:#112233}</style><div id="target">Target</div>`+strings.Repeat(`<div>Unchanged</div>`, 500))
	node := incrementalHTMLNode(t, world, owner, "target")
	before, _ := world.Get[htmlRenderState](owner)
	children := slices.Clone(before.Children)
	for range 2 {
		node.SetAttribute("class", "hot")
		incrementalSync(t, world)
		node.SetAttribute("class", "")
		incrementalSync(t, world)
	}
	allocations := testing.AllocsPerRun(100, func() {
		node.SetAttribute("class", "hot")
		if err := Sync(world); err != nil {
			panic(err)
		}
		node.SetAttribute("class", "")
		if err := Sync(world); err != nil {
			panic(err)
		}
	})
	after, _ := world.Get[htmlRenderState](owner)
	if allocations != 0 {
		t.Fatalf("warm class changes allocated %v objects", allocations)
	}
	if after.Boxes != before.Boxes || after.SyncStats.Layouts != 0 || after.SyncStats.Styled > 2 || after.SyncStats.PaintUpdated > 2 || after.SyncStats.PaintUpdated == 0 || after.SyncStats.Spawned != 0 || after.SyncStats.Despawned != 0 {
		t.Fatalf("local paint rebuilt or scanned unrelated branches: %+v", after.SyncStats)
	}
	if !slices.Equal(children, after.Children) {
		t.Fatal("paint changed entity identities")
	}
	node.SetAttribute("class", "hot")
	incrementalSync(t, world)
	after, _ = world.Get[htmlRenderState](owner)
	for _, entity := range after.RenderNodes[node.node.Children[0]].Entities {
		if text, ok := world.Get[scene.Text2D](entity); ok && text.Color != graphics.ColorFromRGB(255, 0, 0) {
			t.Fatalf("text paint = %v", text.Color)
		}
	}
}

func TestHTMLSiblingSelectorMutationRestylesOnlyLocalParent(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<style>.trigger + .target{color:#ff0000}</style><div id="scope"><span id="trigger"></span><span id="target" class="target">Target</span></div><section>`+strings.Repeat(`<div>Unrelated</div>`, 120)+`</section>`)
	trigger := incrementalHTMLNode(t, world, owner, "trigger")
	target := incrementalHTMLNode(t, world, owner, "target")
	trigger.SetAttribute("class", "trigger")
	incrementalSync(t, world)
	state, _ := world.Get[htmlRenderState](owner)
	if got, want := state.Styles[target.node].Color, style.ColorValue(style.Color{R: 255, A: 255}); got != want {
		t.Fatalf("sibling selector color = %#v, want %#v", got, want)
	}
	if state.SyncStats.Styled >= len(state.Styles)/4 {
		t.Fatalf("sibling mutation restyled beyond its local parent: styled=%d nodes=%d", state.SyncStats.Styled, len(state.Styles))
	}
}

func TestHTMLMutationBatchMergesAncestorRoots(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<style>.hot{color:red}.cold{color:blue}</style><div id="parent"><span id="child">A</span>B</div><div>Unrelated</div>`)
	parent := incrementalHTMLNode(t, world, owner, "parent")
	child := incrementalHTMLNode(t, world, owner, "child")
	child.SetAttribute("class", "hot")
	parent.SetAttribute("class", "cold")
	child.SetAttribute("class", "cold")
	parent.SetAttribute("class", "hot")
	incrementalSync(t, world)
	state, _ := world.Get[htmlRenderState](owner)
	if state.SyncStats.Styled != 4 || state.SyncStats.Layouts != 0 {
		t.Fatalf("batch work = %+v", state.SyncStats)
	}
	if state.Styles[child.node].Color != style.ColorValue(style.Color{B: 255, A: 255}) {
		t.Fatal("child override lost")
	}
}

func TestHTMLMutationReusesControlsTextAndScroll(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<div id="scroller" style="height:60px;overflow:auto"><div id="label">Short</div><input id="field" value="initial"/><div style="height:200px">Long</div></div>`)
	label := incrementalHTMLNode(t, world, owner, "label")
	field := incrementalHTMLNode(t, world, owner, "field")
	scroller := incrementalHTMLNode(t, world, owner, "scroller")
	state, _ := world.Get[htmlRenderState](owner)
	control := state.EntityGroups[htmlRenderIdentity{Node: field.node, Role: htmlRoleControl}].Bindings[0].Entity
	text := state.RenderNodes[label.node.Children[0]].Entities[0]
	clip := state.EntityGroups[htmlRenderIdentity{Node: scroller.node, Role: htmlRoleOverflow}].Bindings[0].Entity
	SetControlValue(world, control, "typed")
	live := world.GetMut[Control](control)
	live.SelectionAnchor, live.SelectionFocus = 1, 3
	input := world.GetMut[scene.InputState2D](control)
	input.Pressed, input.Hovered = true, true
	scroll := world.GetMut[scene.UIScroll](clip)
	scroll.Position[1] = -25
	label.SetText("Other")
	incrementalSync(t, world)
	state, _ = world.Get[htmlRenderState](owner)
	if state.SyncStats.Spawned != 0 || state.SyncStats.Despawned != 0 || state.SyncStats.Layouts != 1 {
		t.Fatalf("text mutation work = %+v", state.SyncStats)
	}
	if !world.IsAlive(control) || !world.IsAlive(text) || !world.IsAlive(clip) {
		t.Fatal("persistent primitives replaced")
	}
	live = world.GetMut[Control](control)
	input = world.GetMut[scene.InputState2D](control)
	scroll = world.GetMut[scene.UIScroll](clip)
	if ControlValue(world, control) != "typed" || live.SelectionAnchor != 1 || live.SelectionFocus != 3 || !input.Pressed || !input.Hovered || scroll.Position[1] != -25 {
		t.Fatalf("lost live state: control=%+v input=%+v scroll=%+v", live, input, scroll)
	}
	value, _ := world.Get[scene.Text2D](text)
	if value.Value.String() != "Other" {
		t.Fatalf("retained text = %q", value.Value.String())
	}
}

func TestHTMLMutationStructurePreservesSiblingsAndIndex(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<div id="parent"><button id="first">First</button><button id="second">Second</button></div>`)
	parent := incrementalHTMLNode(t, world, owner, "parent")
	first := incrementalHTMLNode(t, world, owner, "first")
	second := incrementalHTMLNode(t, world, owner, "second")
	state, _ := world.Get[htmlRenderState](owner)
	retained := slices.Clone(state.RenderNodes[second.node].Entities)
	removed := slices.Clone(state.RenderNodes[first.node].Entities)
	first.Remove()
	clone := second.Clone()
	clone.SetAttribute("id", "third")
	parent.Append(clone)
	if _, ok := NodeByID(world, owner, "first"); ok {
		t.Fatal("removed id still resolves before sync")
	}
	if _, ok := NodeByID(world, owner, "third"); !ok {
		t.Fatal("appended id missing before sync")
	}
	incrementalSync(t, world)
	for _, entity := range retained {
		if !world.IsAlive(entity) {
			t.Fatal("removing earlier sibling replaced later entity")
		}
	}
	for _, entity := range removed {
		if world.IsAlive(entity) {
			t.Fatal("removed primitive leaked")
		}
	}
	parent.SetText("Replacement")
	if _, ok := NodeByID(world, owner, "second"); ok {
		t.Fatal("SetText left stale descendant id")
	}
	incrementalSync(t, world)
	for _, entity := range retained {
		if world.IsAlive(entity) {
			t.Fatal("SetText did not delete subtree primitives")
		}
	}
}

// Compare incremental output with a fresh render of the final document. The
// oracle has no retained components, styles or layout caches to mask stale data.
func TestHTMLMutationMatchesFreshRender(t *testing.T) {
	cases := []struct {
		change              func(Node)
		name, before, after string
	}{
		{name: "inherited color", before: `<div id="target"><span>A</span>B</div>`, after: `<div id="target" style="color:red"><span>A</span>B</div>`, change: func(n Node) { n.SetAttribute("style", "color:red") }},
		{name: "background added", before: `<div id="target">A</div>`, after: `<div id="target" style="background:red">A</div>`, change: func(n Node) { n.SetAttribute("style", "background:red") }},
		{name: "background removed", before: `<div id="target" style="background:red">A</div>`, after: `<div id="target">A</div>`, change: func(n Node) { n.RemoveAttribute("style") }},
		{name: "decoration added", before: `<div id="target">A</div>`, after: `<div id="target" style="text-decoration:line-through">A</div>`, change: func(n Node) { n.SetAttribute("style", "text-decoration:line-through") }},
		{name: "mixed borders", before: `<div id="target" style="border-top:2px solid red">A</div>`, after: `<div id="target" style="border-top:2px solid blue">A</div>`, change: func(n Node) { n.SetAttribute("style", "border-top:2px solid blue") }},

		{name: "transparent border added", before: `<div id="target" style="border:2px solid transparent">A</div>`, after: `<div id="target" style="border:2px solid red">A</div>`, change: func(n Node) { n.SetAttribute("style", "border:2px solid red") }},
		{name: "border and text color", before: `<div id="target" style="border-top:2px solid red;color:red">A</div>`, after: `<div id="target" style="border-top:2px solid blue;color:blue">A</div>`, change: func(n Node) { n.SetAttribute("style", "border-top:2px solid blue;color:blue") }},
		{name: "transparent decoration", before: `<div id="target" style="color:transparent;text-decoration:line-through">A</div>`, after: `<div id="target" style="color:red;text-decoration:line-through">A</div>`, change: func(n Node) { n.SetAttribute("style", "color:red;text-decoration:line-through") }},
		{name: "text wrapping", before: `<div id="target" style="width:40px">A</div>`, after: `<div id="target" style="width:40px">Longer wrapping text</div>`, change: func(n Node) { n.SetText("Longer wrapping text") }},
		{name: "hidden", before: `<div id="target"><input value="A"/></div><div>B</div>`, after: `<div id="target" hidden><input value="A"/></div><div>B</div>`, change: func(n Node) { n.SetHidden(true) }},
		{name: "flex redistribution", before: `<div style="display:flex"><div id="target" style="width:20px">A</div><div style="flex:1">B</div></div>`, after: `<div style="display:flex"><div id="target" style="width:80px">A</div><div style="flex:1">B</div></div>`, change: func(n Node) { n.SetAttribute("style", "width:80px") }},
		{name: "overflow removed", before: `<div id="target" style="height:30px;overflow:auto"><div style="height:100px">A</div></div>`, after: `<div id="target" style="height:30px"><div style="height:100px">A</div></div>`, change: func(n Node) { n.SetAttribute("style", "height:30px") }},
		{name: "focusability removed", before: `<div id="target" tabindex="0"><span>A</span></div>`, after: `<div id="target"><span>A</span></div>`, change: func(n Node) { n.RemoveAttribute("tabindex") }},
		{name: "control type", before: `<input id="target" type="text" value="A"/>`, after: `<input id="target" type="checkbox" value="A"/>`, change: func(n Node) { n.SetAttribute("type", "checkbox") }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			world, owner := incrementalHTMLFixture(t, test.before)
			node := incrementalHTMLNode(t, world, owner, "target")
			test.change(node)
			incrementalSync(t, world)
			fresh, freshOwner := incrementalHTMLFixture(t, test.after)
			got, _ := world.Get[htmlRenderState](owner)
			want, _ := fresh.Get[htmlRenderState](freshOwner)
			compareHTMLLayout(t, got.Boxes, want.Boxes)
			if !equalHTMLPrimitiveSnapshots(htmlPrimitiveSnapshot(world, got), htmlPrimitiveSnapshot(fresh, want)) {
				t.Fatalf("generated primitives differ from fresh render\ngot: %#v\nwant: %#v", htmlPrimitiveSnapshot(world, got), htmlPrimitiveSnapshot(fresh, want))
			}
		})
	}
}

func compareHTMLLayout(t *testing.T, got, want *layout.Box) {
	t.Helper()
	if got == nil || want == nil {
		if got != want {
			t.Fatal("layout presence differs")
		}
		return
	}
	if !closeHTMLRect(got.Content, want.Content) || got.Border != want.Border || got.Margin != want.Margin || !reflect.DeepEqual(got.Style, want.Style) || len(got.Children) != len(want.Children) || len(got.TextFragments) != len(want.TextFragments) {
		t.Fatalf("layout differs for %s: got=%+v want=%+v", got.Node.Data, got, want)
	}
	for i, fragment := range got.TextFragments {
		expected := want.TextFragments[i]
		if !closeHTMLRect(fragment.Rect, expected.Rect) || fragment.Text != expected.Text || !reflect.DeepEqual(fragment.Style, expected.Style) {
			t.Fatal("text fragment differs from fresh layout")
		}
	}
	for i, child := range got.Children {
		compareHTMLLayout(t, child, want.Children[i])
	}
}

type htmlPrimitiveKey struct {
	variant     string
	slot        int
	order       uint32
	shadowIndex uint32
	role        htmlRenderRole
}
type htmlPrimitiveValue struct {
	Text            string
	Parent          htmlPrimitiveKey
	FocusOwner      htmlPrimitiveKey
	EditableOwner   htmlPrimitiveKey
	TargetReceiver  htmlPrimitiveKey
	BlockerReceiver htmlPrimitiveKey
	Blocker         scene.InputBlocker2D
	Target          scene.InputTarget2D
	Stack           scene.UIStackIndex
	Transform       scene.UITransform
	Shape           scene.Shape2D
	Color           graphics.ColorRGBA
	Clip            scene.ClipRect2D
	Size            scene.Size2D
	HasSprite       bool
	HasClip         bool
	HasBlocker      bool
	HasTarget       bool
	HasText         bool
}

func htmlPrimitiveSnapshot(world *ecs.World, state htmlRenderState) map[htmlPrimitiveKey]htmlPrimitiveValue {
	keys := make(map[ecs.Entity]htmlPrimitiveKey)
	for identity, group := range state.EntityGroups {
		for slot, binding := range group.Bindings {
			keys[binding.Entity] = htmlPrimitiveKey{order: identity.Node.Order, role: identity.Role, variant: identity.Variant, shadowIndex: identity.ShadowIndex, slot: slot}
		}
	}
	result := make(map[htmlPrimitiveKey]htmlPrimitiveValue)
	for entity, key := range keys {
		var value htmlPrimitiveValue
		value.Transform, _ = world.Get[scene.UITransform](entity)
		value.Size, _ = world.Get[scene.Size2D](entity)
		value.Stack, _ = world.Get[scene.UIStackIndex](entity)
		sprite, ok := world.Get[scene.Sprite2D](entity)
		value.Shape, value.HasSprite = sprite.Shape, ok
		text, ok := world.Get[scene.Text2D](entity)
		value.Text, value.Color, value.HasText = text.Value.String(), text.Color, ok
		value.Clip, value.HasClip = world.Get[scene.ClipRect2D](entity)
		value.Target, value.HasTarget = world.Get[scene.InputTarget2D](entity)
		value.TargetReceiver = keys[value.Target.Receiver]
		value.Target.Receiver = 0
		value.Blocker, value.HasBlocker = world.Get[scene.InputBlocker2D](entity)
		value.BlockerReceiver = keys[value.Blocker.Receiver]
		value.Blocker.Receiver = 0
		focus, _ := world.Get[FocusOwner](entity)
		value.FocusOwner = keys[focus.Entity]
		editable, _ := world.Get[EditableText](entity)
		value.EditableOwner = keys[editable.Editable]
		parent, _ := world.Get[scene.Parent](entity)
		value.Parent = keys[parent.Entity]
		result[key] = value
	}
	return result
}

func BenchmarkHTMLLocalClassMutation(b *testing.B) {
	for _, count := range []int{10, 1000, 10000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			world, owner := incrementalHTMLFixture(b, `<style>.hot{color:red}</style><div id="target">Target</div>`+strings.Repeat(`<div>Unchanged</div>`, count))
			node := incrementalHTMLNode(b, world, owner, "target")
			node.SetAttribute("class", "hot")
			incrementalSync(b, world)
			node.SetAttribute("class", "")
			incrementalSync(b, world)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if i&1 == 0 {
					node.SetAttribute("class", "hot")
				} else {
					node.SetAttribute("class", "")
				}
				if err := Sync(world); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestHTMLMutationPaintTopologySkipsLayout(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<div id="target">Target</div><input id="field"/>`)
	target := incrementalHTMLNode(t, world, owner, "target")
	initial, _ := world.Get[htmlRenderState](owner)
	target.SetAttribute("style", "background:red")
	incrementalSync(t, world)
	added, _ := world.Get[htmlRenderState](owner)
	if added.Boxes != initial.Boxes || added.SyncStats.Layouts != 0 || added.SyncStats.Spawned != 1 || added.SyncStats.Despawned != 0 {
		t.Fatalf("background addition work = %+v", added.SyncStats)
	}
	target.RemoveAttribute("style")
	incrementalSync(t, world)
	removed, _ := world.Get[htmlRenderState](owner)
	if removed.Boxes != initial.Boxes || removed.SyncStats.Layouts != 0 || removed.SyncStats.Spawned != 0 || removed.SyncStats.Despawned != 1 {
		t.Fatalf("background removal work = %+v", removed.SyncStats)
	}
}

func TestHTMLMutationClearsStaleScrollRouting(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<div id="target" style="height:30px;overflow:auto"><div style="height:100px">Content</div></div>`)
	target := incrementalHTMLNode(t, world, owner, "target")
	target.SetAttribute("style", "height:30px")
	incrementalSync(t, world)
	for entity, access := range world.Query[ScrollContent]().All {
		content := access.Get()

		t.Errorf("stale scroll binding on %d: %+v", entity, content)
	}
}

func TestHTMLMutationSharesLayoutInvalidationWithFocus(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<style>button:focus{width:150px}.hot{color:red}</style><button id="target">Target</button>`)
	node := incrementalHTMLNode(t, world, owner, "target")
	state, _ := world.Get[htmlRenderState](owner)
	control := state.EntityGroups[htmlRenderIdentity{Node: node.node, Role: htmlRoleControl}].Bindings[0].Entity
	SetFocusableFocusVisible(world, control, true, false)
	node.SetAttribute("class", "hot")
	incrementalSync(t, world)
	size, _ := world.Get[scene.Size2D](control)
	state, _ = world.Get[htmlRenderState](owner)
	if state.Styles[node.node].Width != style.LengthPx(150) || state.SyncStats.Layouts != 1 || size.Width < 150 {
		t.Fatalf("attribute update swallowed pending focus layout: width=%v", size.Width)
	}
}

// Translating retained fragments changes floating-point operation order.
func closeHTMLRect(a, b layout.Rect) bool {
	return math.Abs(a.X-b.X) < 1e-8 && math.Abs(a.Y-b.Y) < 1e-8 && math.Abs(a.Width-b.Width) < 1e-8 && math.Abs(a.Height-b.Height) < 1e-8
}

func equalHTMLPrimitiveSnapshots(a, b map[htmlPrimitiveKey]htmlPrimitiveValue) bool {
	if len(a) != len(b) {
		return false
	}
	for key, got := range a {
		want, exists := b[key]
		if !exists {
			return false
		}
		// ECS coordinates are float32; retained translation can differ at zero by a
		// few float64 ulps before conversion. Geometry itself is checked above.
		if math.Abs(float64(got.Transform.Translation.X.Value-want.Transform.Translation.X.Value)) < 1e-5 {
			got.Transform.Translation.X = want.Transform.Translation.X
		}
		if math.Abs(float64(got.Transform.Translation.Y.Value-want.Transform.Translation.Y.Value)) < 1e-5 {
			got.Transform.Translation.Y = want.Transform.Translation.Y
		}
		if got != want {
			return false
		}
	}
	return true
}

func TestHTMLTextUpdateRetainsUnaffectedLayout(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<div id="target">Before</div><div id="sibling">Unchanged</div>`+strings.Repeat(`<div>Other text</div>`, 100))
	target := incrementalHTMLNode(t, world, owner, "target")
	sibling := incrementalHTMLNode(t, world, owner, "sibling")
	before, _ := world.Get[htmlRenderState](owner)
	root, siblingBox := before.Boxes, before.boxForNode(sibling.node)
	glyph := &siblingBox.TextFragments[0].Glyphs[0]
	for i := 0; i < 20; i++ {
		value := "After"
		if i%2 != 0 {
			value = "Before"
		}
		target.SetText(value)
		incrementalSync(t, world)
		state, _ := world.Get[htmlRenderState](owner)
		if state.Boxes != root || state.boxForNode(sibling.node) != siblingBox || &siblingBox.TextFragments[0].Glyphs[0] != glyph {
			t.Fatal("unrelated layout/text storage replaced")
		}
		if state.SyncStats.Styled != 2 || state.SyncStats.LayoutWork.Reflowed != 2 || state.SyncStats.LayoutWork.Created != 0 || state.SyncStats.LayoutWork.Visited != 2 {
			t.Fatalf("local text update work: %+v", state.SyncStats)
		}
	}
}

func BenchmarkHTMLLocalTextMutation(b *testing.B) {
	for _, count := range []int{10, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			world, owner := incrementalHTMLFixture(b, `<div id="target">Before</div>`+strings.Repeat(`<div>Unchanged</div>`, count))
			target := incrementalHTMLNode(b, world, owner, "target")
			target.SetText("After")
			incrementalSync(b, world)
			target.SetText("Before")
			incrementalSync(b, world)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if i%2 == 0 {
					target.SetText("After")
				} else {
					target.SetText("Before")
				}
				if err := Sync(world); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestHTMLWarmTextMutationAllocations(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<div id="target">Before</div>`+strings.Repeat(`<div>Unchanged</div>`, 10))
	target := incrementalHTMLNode(t, world, owner, "target")
	update := func() {
		target.SetText("After")
		incrementalSync(t, world)
		target.SetText("Before")
		incrementalSync(t, world)
	}
	for i := 0; i < 10; i++ {
		update()
	}
	if allocations := testing.AllocsPerRun(100, update); allocations != 0 {
		t.Fatalf("warm text mutation allocated %v times", allocations)
	}
}
