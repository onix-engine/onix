package scene

import (
	"math"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
)

func TestUIScrollOverlayThumbDragUsesPaintedTrack(t *testing.T) {
	for axis := range 2 {
		world := ecs.NewWorld()
		state := input.NewState()
		world.InsertResource(state)
		bundle := ecs.NewBundle(6)
		bundle.Put(NewUITransform())
		bundle.Put(UIGlobalTransform{Matrix: mgl32.Ident4()})
		bundle.Put(Visibility{Visible: true})
		bundle.Put(AnchorTopLeft)
		bundle.Put(Size2D{Width: 100, Height: 100})
		bundle.Put(UIScroll{
			ViewportSize: mgl32.Vec2{100, 100}, ContentSize: mgl32.Vec2{300, 300},
			ScrollbarSize: 10, ScrollbarMinThumbSize: 20, ScrollbarOverlay: true,
			Horizontal: true, Vertical: true,
		})
		area := world.Spawn(bundle)
		// Both tracks are 90px, with a 30px thumb. A 30px drag must
		// scroll halfway through the 200px range, even outside the track.
		point := mgl32.Vec2{15, 95}
		if axis == 1 {
			point = mgl32.Vec2{95, 15}
		}
		state.PressMouse(input.MouseLeft, float64(point.X()), float64(point.Y()))
		if err := UIScrollSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		state.EndFrame()
		point[axis] += 30
		point[1-axis] -= 50
		state.MoveMouse(float64(point.X()), float64(point.Y()))
		if err := UIScrollSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		scroll, _ := world.Get[UIScroll](area)
		if math.Abs(float64(scroll.Position[axis]+100)) > 0.001 || scroll.Position[1-axis] != 0 {
			t.Fatalf("axis %d overlay drag = %v, want -100 on the dragged axis", axis, scroll.Position)
		}
		if scroll.scrollbarAxis(scroll.geometry(Size2D{}), 95, 95) != uiScrollDragContent {
			t.Fatal("shared scrollbar corner accepted a thumb drag")
		}
	}
}

func TestUIScrollScrollbarDragFollowsPointerDirection(t *testing.T) {
	world := ecs.NewWorld()
	state := input.NewState()
	world.InsertResource(state)
	request := &RenderRequest{}
	world.InsertResource(request)
	world.InsertResource(ViewportSize{Width: 320, Height: 240, ScaleFactor: 1})

	bundle := ecs.NewBundle(7)
	bundle.Put(UITransformFromXY(10, 20))
	bundle.Put(UIGlobalTransform{Matrix: mgl32.Translate3D(10, 20, 0)})
	bundle.Put(Visibility{Visible: true})
	bundle.Put(AnchorTopLeft)
	bundle.Put(Size2D{Width: 100, Height: 100})
	bundle.Put(UIScroll{
		Position:              mgl32.Vec2{0, -40},
		ViewportSize:          mgl32.Vec2{100, 100},
		ContentSize:           mgl32.Vec2{100, 300},
		ScrollbarSize:         10,
		ScrollbarMinThumbSize: 24,
		Vertical:              true,
	})
	area := world.Spawn(bundle)

	state.PressMouse(input.MouseLeft, 105, 45)
	if err := UIScrollSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if request.Take() {
		t.Fatal("stationary scrollbar press requested a render")
	}
	state.EndFrame()
	state.MoveMouse(105, 75)
	if err := UIScrollSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if !request.Take() {
		t.Fatal("scrollbar drag did not request a render")
	}

	scroll, _ := world.Get[UIScroll](area)
	if offset := -scroll.Position.Y(); offset <= 40 {
		t.Fatalf("downward scrollbar drag offset = %.1f, want greater than 40", offset)
	}
	if offset := -scroll.Position.Y(); offset < 120 || offset > 140 {
		t.Fatalf("downward scrollbar drag offset = %.1f, want about 130", offset)
	}
}

func TestUIScrollRequestsRenderOnlyWhenPositionChanges(t *testing.T) {
	world := ecs.NewWorld()
	state := input.NewState()
	state.MoveMouse(50, 50)
	world.InsertResource(state)
	request := &RenderRequest{}
	world.InsertResource(request)
	bundle := ecs.NewBundle(2)
	bundle.Put(UITransformFromXY(0, 0))
	bundle.Put(Size2D{Width: 100, Height: 100})
	bundle.Put(Visibility{Visible: true})
	bundle.Put(UIScroll{
		ViewportSize: mgl32.Vec2{100, 100},
		ContentSize:  mgl32.Vec2{100, 300},
		Vertical:     true,
		ConsumeWheel: true,
	})
	area := world.Spawn(bundle)
	system := UIScrollSystem("")
	for _, test := range []struct {
		name     string
		position float32
		momentum float32
		wheel    float64
		want     float32
	}{
		{name: "idle", position: -40, want: -40},
		{name: "momentum", position: -40, momentum: -5, want: -45},
		{name: "clamped momentum", position: -200, momentum: -5, want: -200},
		{name: "wheel", position: -40, wheel: -1, want: -50},
		{name: "clamped wheel", position: -200, wheel: -1, want: -200},
		{name: "content shrunk", position: -250, want: -200},
	} {
		t.Run(test.name, func(t *testing.T) {
			scroll := world.GetMut[UIScroll](area)
			scroll.Position[1], scroll.Momentum[1] = test.position, test.momentum
			state.ScrollMouse(0, test.wheel)
			if err := system.Run(world); err != nil {
				t.Fatal(err)
			}
			state.EndFrame()
			if scroll.Position.Y() != test.want {
				t.Fatalf("position=%v, want %v", scroll.Position.Y(), test.want)
			}
			if rendered := request.Take(); rendered != (test.position != test.want) {
				t.Fatalf("render requested=%v for position %v -> %v", rendered, test.position, test.want)
			}
		})
	}
	if allocations := testing.AllocsPerRun(50, func() {
		scroll := world.GetMut[UIScroll](area)
		scroll.Position[1], scroll.Momentum[1] = -40, -5
		if err := system.Run(world); err != nil {
			t.Fatal(err)
		}
		request.Take()
	}); allocations != 0 {
		t.Fatalf("scroll render request allocations=%v", allocations)
	}
}

// The middle button pans a scroll container without the left button's press
// semantics, and releases without momentum, matching VS Code's editor pan.
func TestUIScrollMiddleDragPansContent(t *testing.T) {
	world := ecs.NewWorld()
	state := input.NewState()
	world.InsertResource(state)
	world.InsertResource(&RenderRequest{})
	bundle := ecs.NewBundle(5)
	bundle.Put(UITransformFromXY(0, 0))
	bundle.Put(UIGlobalTransform{Matrix: mgl32.Translate3D(0, 0, 0)})
	bundle.Put(Visibility{Visible: true})
	bundle.Put(Size2D{Width: 100, Height: 100})
	bundle.Put(UIScroll{
		ViewportSize: mgl32.Vec2{100, 100},
		ContentSize:  mgl32.Vec2{100, 300},
		Vertical:     true,
		DisableDrag:  true,
	})
	area := world.Spawn(bundle)
	system := UIScrollSystem("")

	state.MoveMouse(50, 50)
	state.PressMouse(input.MouseMiddle, 50, 50)
	if err := system.Run(world); err != nil {
		t.Fatal(err)
	}
	if state.Pointer().Down {
		t.Fatal("middle button must not read as a pointer press")
	}
	state.EndFrame()
	state.MoveMouse(50, 20)
	if err := system.Run(world); err != nil {
		t.Fatal(err)
	}
	scroll, _ := world.Get[UIScroll](area)
	if scroll.Position.Y() != -30 {
		t.Fatalf("middle drag position = %v, want -30", scroll.Position)
	}

	state.ReleaseMouse(input.MouseMiddle, 50, 20)
	for range 2 {
		state.EndFrame()
		if err := system.Run(world); err != nil {
			t.Fatal(err)
		}
	}
	scroll, _ = world.Get[UIScroll](area)
	if scroll.Position.Y() != -30 {
		t.Fatalf("position after release = %v, want it held at -30 with no momentum", scroll.Position)
	}
}

func TestUIScrollConsumesWheelWhenHoveredWithoutOverflow(t *testing.T) {
	world := ecs.NewWorld()
	state := input.NewState()
	state.MoveMouse(20, 20)
	world.InsertResource(state)
	bundle := ecs.NewBundle(4)
	bundle.Put(UITransformFromXY(0, 0))
	bundle.Put(Visibility{Visible: true})
	bundle.Put(UIScroll{
		ViewportSize: mgl32.Vec2{100, 100},
		ContentSize:  mgl32.Vec2{100, 100},
		Vertical:     true,
		ConsumeWheel: true,
	})
	world.Spawn(bundle)

	state.ScrollMouse(0, -1)
	if err := UIScrollSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if wheel := state.Pointer().WheelY; wheel != 0 {
		t.Fatalf("hovered non-scrollable container left wheel=%v, want consumed", wheel)
	}
}

func TestUIScrollTextSelectionKeepsWheelAndScrollbar(t *testing.T) {
	world := ecs.NewWorld()
	state := input.NewState()
	world.InsertResource(state)
	bundle := ecs.NewBundle(5)
	bundle.Put(UIGlobalTransform{Matrix: mgl32.Ident4()})
	bundle.Put(Visibility{Visible: true})
	bundle.Put(AnchorTopLeft)
	bundle.Put(Size2D{Width: 100, Height: 100})
	bundle.Put(UIScroll{Position: mgl32.Vec2{0, -40}, ViewportSize: mgl32.Vec2{100, 100}, ContentSize: mgl32.Vec2{100, 300}, Vertical: true, ScrollbarSize: 10, DisableContentDrag: true})
	area := world.Spawn(bundle)
	system := UIScrollSystem("")
	step := func() {
		t.Helper()
		if err := system.Run(world); err != nil {
			t.Fatal(err)
		}
		state.EndFrame()
	}
	state.PressMouse(input.MouseLeft, 30, 70)
	step()
	state.MoveMouse(30, 20)
	step()
	state.ReleaseMouse(input.MouseLeft, 30, 20)
	step()
	scroll := world.GetMut[UIScroll](area)
	if scroll.Position.Y() != -40 || scroll.Momentum.Y() != 0 {
		t.Fatal("text selection panned the content")
	}
	state.ScrollMouse(0, -1)
	step()
	if scroll.Position.Y() >= -40 {
		t.Fatal("wheel scrolling was disabled")
	}
	scroll.Position[1] = -40
	state.PressMouse(input.MouseLeft, 95, 20)
	step()
	state.MoveMouse(95, 50)
	step()
	if scroll.Position.Y() >= -40 {
		t.Fatal("scrollbar dragging was disabled")
	}
}

func TestUIScrollRevisionsTrackChangesOnly(t *testing.T) {
	w := ecs.NewWorld()
	state := input.NewState()
	w.InsertResource(state)
	spawner := w.NewSpawner3[UITransform, Visibility, UIScroll]()
	area := spawner.Spawn(NewUITransform(), Visibility{Visible: true}, UIScroll{
		Vertical: true, ViewportSize: mgl32.Vec2{100, 100}, ContentSize: mgl32.Vec2{100, 300},
		Momentum: mgl32.Vec2{0, -5},
	})
	check := func(wantY float32, changed bool) {
		t.Helper()
		before := componentValueVersion[UIScroll](w)
		if err := UIScrollSystem("").Run(w); err != nil {
			t.Fatal(err)
		}
		after := componentValueVersion[UIScroll](w)
		if got := w.GetRef[UIScroll](area).Position.Y(); got != wantY || (before != after) != changed {
			t.Errorf("position=%v revision=%d -> %d, want position=%v changed=%v", got, before, after, wantY, changed)
		}
		state.EndFrame()
	}
	state.MoveMouse(200, 200)
	check(-5, true)
	w.GetMut[UIScroll](area).Momentum = mgl32.Vec2{}
	state.MoveMouse(20, 20)
	check(-5, false)
	state.ScrollMouse(0, 1)
	check(0, true)
	state.ScrollMouse(0, 1)
	check(0, false)
}

func TestUIScrollWheelUsesReceivingAncestorStepAndInheritedState(t *testing.T) {
	w := ecs.NewWorld()
	state := input.NewState()
	state.MoveMouse(30, 30)
	w.InsertResource(state)
	spawner := w.NewSpawner3[UITransform, Visibility, UIScroll]()
	parent := spawner.Spawn(NewUITransform(), Visibility{Visible: true}, UIScroll{
		Vertical: true, WheelStep: 48, ViewportSize: mgl32.Vec2{100, 100}, ContentSize: mgl32.Vec2{100, 300},
	})
	child := spawner.Spawn(NewUITransform(), Visibility{Visible: true}, UIScroll{
		Horizontal: true, WheelStep: 7, ViewportSize: mgl32.Vec2{90, 90}, ContentSize: mgl32.Vec2{200, 90},
	})
	if err := w.Insert(child, Parent{Entity: parent}); err != nil {
		t.Fatal(err)
	}
	if err := w.Insert(parent, Activity{}); err != nil {
		t.Fatal(err)
	}
	check := func(x, y float32, consumed bool) {
		t.Helper()
		state.ScrollMouse(-1, -1)
		if err := UIScrollSystem("").Run(w); err != nil {
			t.Fatal(err)
		}
		gotX, gotY := w.GetRef[UIScroll](child).Position.X(), w.GetRef[UIScroll](parent).Position.Y()
		if gotX != x || gotY != y || (state.Pointer().WheelX == 0) != consumed {
			t.Errorf("child X=%v parent Y=%v wheel=%v, want %v/%v consumed=%v", gotX, gotY, state.Pointer().WheelX, x, y, consumed)
		}
		state.EndFrame()
	}
	check(0, 0, false)
	w.GetMut[Activity](parent).Active = true
	w.GetMut[Visibility](parent).Visible = false
	check(0, 0, false)
	w.GetMut[Visibility](parent).Visible = true
	check(-7, -48, true)
	delta := float64(1)
	if allocs := testing.AllocsPerRun(50, func() {
		state.ScrollMouse(delta, delta)
		if err := UIScrollSystem("").Run(w); err != nil {
			t.Fatal(err)
		}
		state.EndFrame()
		delta = -delta
	}); allocs != 0 {
		t.Fatalf("warm nested wheel allocations = %v", allocs)
	}
}

func TestUIScrollHitUsesLocalBoundsAndResolvedViewport(t *testing.T) {
	w := ecs.NewWorld()
	state := input.NewState()
	w.InsertResource(state)
	spawner := w.NewSpawner5[UIGlobalTransform, Anchor, Visibility, UIScroll, Size2D]()
	area := spawner.Spawn(UIGlobalTransform{Matrix: mgl32.Translate3D(100, 100, 0)}, AnchorCenter,
		Visibility{Visible: true}, UIScroll{Vertical: true, ContentSize: mgl32.Vec2{100, 300}, ScrollbarSize: 10},
		Size2D{Width: 100, Height: 100})
	check := func(x, y float64, wantY float32, bar bool) {
		t.Helper()
		state.MoveMouse(x, y)
		state.ScrollMouse(0, -1)
		if err := UIScrollSystem("").Run(w); err != nil {
			t.Fatal(err)
		}
		if got := w.GetRef[UIScroll](area).Position.Y(); got != wantY || UIScrollScrollbarActive(w, area, 1) != bar {
			t.Errorf("at (%v,%v) position=%v active=%v, want %v/%v", x, y, got, UIScrollScrollbarActive(w, area, 1), wantY, bar)
		}
		state.EndFrame()
	}
	check(170, 100, 0, false)
	check(60, 100, -10, false)
	check(145, 100, -20, true)
	w.GetMut[UIGlobalTransform](area).Matrix = mgl32.Translate3D(100, 100, 0).Mul4(mgl32.HomogRotate3DZ(math.Pi / 4))
	check(160, 160, -20, false)
	check(100, 100, -30, false)
	w.GetMut[UIGlobalTransform](area).Matrix = mgl32.Scale3D(0, 1, 1)
	check(0, 20, -30, false)
}

func TestUIScrollHitBeforeAndAfterTransformSync(t *testing.T) {
	w := ecs.NewWorld()
	state := input.NewState()
	w.InsertResource(state)
	w.InsertResource(ViewportSize{ScaleFactor: 2})
	spawner := w.NewSpawner4[UITransform, Anchor, Visibility, UIScroll]()
	area := spawner.Spawn(UITransformFromXY(50, 50), AnchorCenter, Visibility{Visible: true}, UIScroll{
		ViewportSize: mgl32.Vec2{100, 100}, ContentSize: mgl32.Vec2{100, 300}, Vertical: true, ScrollbarSize: 10,
	})
	state.MoveMouse(145, 100)
	for _, synced := range []bool{false, true} {
		if synced {
			if err := SyncUIGlobalTransformSystem("").Run(w); err != nil {
				t.Fatal(err)
			}
		}
		if !UIScrollScrollbarActive(w, area, 1) || UIScrollScrollbarActive(w, area, 0) {
			t.Fatalf("vertical bar not resolved from viewport, synced=%v", synced)
		}
	}
}
