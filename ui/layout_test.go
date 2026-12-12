package ui

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
)

func TestSyncUILayoutHorizontalPositionsChildren(t *testing.T) {
	world := ecs.NewWorld()
	parentBundle := ecs.NewBundle(4)
	parentBundle.Put(scene.NewUITransform())
	parentBundle.Put(scene.Size2D{Width: 200, Height: 80})
	parentBundle.Put(NewLayout())
	parentBundle.Put(scene.AnchorTopLeft)
	parent := world.Spawn(parentBundle)
	child := func(width float32) ecs.Entity {
		bundle := ecs.NewBundle(5)
		bundle.Put(scene.NewUITransform())
		bundle.Put(scene.Size2D{Width: width, Height: 20})
		bundle.Put(scene.AnchorTopLeft)
		bundle.Put(scene.Parent{Entity: parent})
		return world.Spawn(bundle)
	}
	one, two := child(30), child(40)
	value := world.GetMut[Layout](parent)
	value.Type, value.SpacingX = LayoutHorizontal, 7
	value.Padding = scene.UIRect{Left: scene.Px(10), Top: scene.Percent(6.25)}
	for _, scale := range []float32{1, 2} {
		world.InsertResource(scene.ViewportSize{Width: 800, Height: 600, ScaleFactor: scale})
		if err := UpdateLayout(world); err != nil {
			t.Fatal(err)
		}
		first, _ := world.Get[scene.UITransform](one)
		second, _ := world.Get[scene.UITransform](two)
		if got, want := first.Translation, scene.Px2(10*scale, 5); got != want {
			t.Fatalf("first child position at scale %g = %v, want %v", scale, got, want)
		}
		if got, want := second.Translation, scene.Px2(10*scale+37, 5); got != want {
			t.Fatalf("second child position at scale %g = %v, want %v", scale, got, want)
		}
	}
}

func TestSyncUILayoutUsesAuthoredSiblingOrder(t *testing.T) {
	world := ecs.NewWorld()
	parentBundle := ecs.NewBundle(4)
	parentBundle.Put(scene.NewUITransform())
	parentBundle.Put(scene.Size2D{Width: 100, Height: 40})
	parentBundle.Put(scene.AnchorTopLeft)
	parentBundle.Put(Layout{Type: LayoutHorizontal, AutoAlignment: true})
	parent := world.Spawn(parentBundle)
	spawnChild := func(order int, width float32) ecs.Entity {
		bundle := ecs.NewBundle(6)
		bundle.Put(scene.NewUITransform())
		bundle.Put(scene.Size2D{Width: width, Height: 10})
		bundle.Put(scene.AnchorTopLeft)
		bundle.Put(scene.Parent{Entity: parent})
		bundle.Put(scene.SiblingOrder(order))
		return world.Spawn(bundle)
	}
	second := spawnChild(1, 10)
	first := spawnChild(0, 20)
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	firstTransform, _ := world.Get[scene.UITransform](first)
	secondTransform, _ := world.Get[scene.UITransform](second)
	if x := firstTransform.Translation.Resolve(scene.UIResolveContext{}).X(); x != 0 {
		t.Fatalf("authored first child x = %v, want 0", x)
	}
	if x := secondTransform.Translation.Resolve(scene.UIResolveContext{}).X(); x != 20 {
		t.Fatalf("authored second child x = %v, want 20", x)
	}
}

func TestSyncUILayoutResizeChildrenFillsAvailableSpace(t *testing.T) {
	world := ecs.NewWorld()
	parentBundle := ecs.NewBundle(4)
	parentBundle.Put(scene.NewUITransform())
	parentBundle.Put(scene.Size2D{Width: 100, Height: 40})
	parentBundle.Put(scene.AnchorTopLeft)
	parentBundle.Put(Layout{Type: LayoutHorizontal, ResizeMode: LayoutResizeChildren})
	parent := world.Spawn(parentBundle)
	for range 2 {
		bundle := ecs.NewBundle(5)
		bundle.Put(scene.NewUITransform())
		bundle.Put(scene.Size2D{Width: 20, Height: 10})
		bundle.Put(scene.AnchorTopLeft)
		bundle.Put(scene.Parent{Entity: parent})
		world.Spawn(bundle)
	}
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	widths := make([]float32, 0, 2)
	for child, access := range world.Query[scene.Parent]().All {
		relation := access.Get()

		if relation.Entity != parent {
			continue
		}
		size, _ := world.Get[scene.Size2D](child)
		widths = append(widths, size.Width)
	}
	if len(widths) != 2 || widths[0] != 50 || widths[1] != 50 {
		t.Fatalf("resize-children widths = %v, want [50 50]", widths)
	}
}

func TestSyncUILayoutWidgetStretchesAndResolvesPercentMargins(t *testing.T) {
	world := ecs.NewWorld()
	parentBundle := ecs.NewBundle(3)
	parentBundle.Put(scene.NewUITransform())
	parentBundle.Put(scene.Size2D{Width: 200, Height: 100})
	parentBundle.Put(scene.AnchorTopLeft)
	parent := world.Spawn(parentBundle)
	childBundle := ecs.NewBundle(6)
	childBundle.Put(scene.NewUITransform())
	childBundle.Put(scene.Size2D{Width: 20, Height: 10})
	childBundle.Put(scene.AnchorTopLeft)
	childBundle.Put(scene.Parent{Entity: parent})
	childBundle.Put(scene.InputTarget2D{Width: 20, Height: 10})
	childBundle.Put(scene.InputBlocker2D{Width: 20, Height: 10})
	childBundle.Put(Widget{Enabled: true, AlignLeft: true, AlignRight: true, AlignTop: true, Left: scene.Percent(10), Right: scene.Px(20), Top: scene.Px(8)})
	child := world.Spawn(childBundle)
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	size, _ := world.Get[scene.Size2D](child)
	transform, _ := world.Get[scene.UITransform](child)
	if size.Width != 160 {
		t.Fatalf("widget width = %v, want 160", size.Width)
	}
	target, _ := world.Get[scene.InputTarget2D](child)
	if target.Width != 160 || target.Height != 10 {
		t.Fatalf("widget input target = (%v, %v), want (160, 10)", target.Width, target.Height)
	}
	blocker, _ := world.Get[scene.InputBlocker2D](child)
	if blocker.Width != 160 || blocker.Height != 10 {
		t.Fatalf("widget input blocker = (%v, %v), want (160, 10)", blocker.Width, blocker.Height)
	}
	position := transform.Translation.Resolve(scene.UIResolveContext{})
	if position.X() != 20 || position.Y() != 8 {
		t.Fatalf("widget position = %v, want (20, 8)", position)
	}
}

func TestSyncUILayoutWidgetAlignOnceAndWindowResize(t *testing.T) {
	world := ecs.NewWorld()
	parentBundle := ecs.NewBundle(3)
	parentBundle.Put(scene.NewUITransform())
	parentBundle.Put(scene.Size2D{Width: 100, Height: 50})
	parentBundle.Put(scene.AnchorTopLeft)
	parent := world.Spawn(parentBundle)
	childBundle := ecs.NewBundle(5)
	childBundle.Put(scene.NewUITransform())
	childBundle.Put(scene.Size2D{Width: 10, Height: 10})
	childBundle.Put(scene.AnchorTopLeft)
	childBundle.Put(scene.Parent{Entity: parent})
	childBundle.Put(Widget{Enabled: true, AlignRight: true, Right: scene.Px(4), AlignMode: WidgetAlignOnce})
	child := world.Spawn(childBundle)
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	widget, _ := world.Get[Widget](child)
	if !widget.Enabled {
		t.Fatal("align-once alignment changed the authored enabled state")
	}
	transform := world.GetMut[scene.UITransform](child)
	transform.Translation.X = scene.Px(20)
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if x := transform.Translation.Resolve(scene.UIResolveContext{}).X(); x != 20 {
		t.Fatalf("align-once moved on second pass to %v", x)
	}
	widgetMut := world.GetMut[Widget](child)
	widgetMut.Right = scene.Px(8)
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if x := transform.Translation.Resolve(scene.UIResolveContext{}).X(); x != 82 {
		t.Fatalf("align-once did not re-align after its constraint changed, got %v", x)
	}
	widgetMut.AlignMode = WidgetAlignOnWindowResize
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if x := transform.Translation.Resolve(scene.UIResolveContext{}).X(); x != 82 {
		t.Fatalf("window resize mode did not re-align, got %v", x)
	}
}

func TestSyncUILayoutGridDirections(t *testing.T) {
	world := ecs.NewWorld()
	parentBundle := ecs.NewBundle(4)
	parentBundle.Put(scene.NewUITransform())
	parentBundle.Put(scene.Size2D{Width: 100, Height: 100})
	parentBundle.Put(scene.AnchorTopLeft)
	parentBundle.Put(Layout{Type: LayoutGrid, CellSize: mgl32.Vec2{20, 20}, Constraint: LayoutConstraintFixedColumn, ConstraintNum: 2})
	parent := world.Spawn(parentBundle)
	children := make([]ecs.Entity, 0, 3)
	for range 3 {
		bundle := ecs.NewBundle(4)
		bundle.Put(scene.NewUITransform())
		bundle.Put(scene.Size2D{Width: 10, Height: 10})
		bundle.Put(scene.AnchorTopLeft)
		bundle.Put(scene.Parent{Entity: parent})
		children = append(children, world.Spawn(bundle))
	}
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	for index, child := range children {
		transform, _ := world.Get[scene.UITransform](child)
		position := transform.Translation.Resolve(scene.UIResolveContext{})
		wantX, wantY := float32(index%2*20), float32(index/2*20)
		if position.X() != wantX || position.Y() != wantY {
			t.Fatalf("child %d position = %v, want (%v, %v)", index, position, wantX, wantY)
		}
	}
}

func TestSyncUILayoutReverseDirections(t *testing.T) {
	world := ecs.NewWorld()
	parentBundle := ecs.NewBundle(4)
	parentBundle.Put(scene.NewUITransform())
	parentBundle.Put(scene.Size2D{Width: 100, Height: 80})
	parentBundle.Put(scene.AnchorTopLeft)
	parentBundle.Put(Layout{Type: LayoutHorizontal, HorizontalDirection: LayoutRightToLeft, Padding: scene.UIRect{Right: scene.Px(5)}, SpacingX: 3})
	parent := world.Spawn(parentBundle)
	children := make([]ecs.Entity, 0, 2)
	for _, width := range []float32{20, 10} {
		bundle := ecs.NewBundle(4)
		bundle.Put(scene.NewUITransform())
		bundle.Put(scene.Size2D{Width: width, Height: 10})
		bundle.Put(scene.AnchorTopLeft)
		bundle.Put(scene.Parent{Entity: parent})
		children = append(children, world.Spawn(bundle))
	}
	if err := SyncLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	one, _ := world.Get[scene.UITransform](children[0])
	two, _ := world.Get[scene.UITransform](children[1])
	if x := one.Translation.Resolve(scene.UIResolveContext{}).X(); x != 75 {
		t.Fatalf("right-to-left first x = %v, want 75", x)
	}
	if x := two.Translation.Resolve(scene.UIResolveContext{}).X(); x != 62 {
		t.Fatalf("right-to-left second x = %v, want 62", x)
	}
}
