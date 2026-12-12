package ui

import (
	"testing"

	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
)

func TestScrollAreaHiddenBarsKeepContentScrolling(t *testing.T) {
	world := newUIWorld(t)
	area := SpawnScrollArea(world, ScrollAreaOptions{
		Width: 100, Height: 80, ContentWidth: 200, ContentHeight: 160,
		ReserveScrollbarSpace: true, BarSize: -1, ThumbBarSize: 6,
	})
	content := SpawnScrollContent(world, area, 0, 0)
	var taps, cancels int
	if err := world.Insert(area, scene.InputHandler2D{Handle: func(ctx *scene.InputEventContext) {
		switch ctx.Event.Kind {
		case scene.InputEventTap:
			taps++
		case scene.InputEventCancel:
			cancels++
		}
	}}); err != nil {
		t.Fatal(err)
	}
	state, _ := world.GetResource[*input.State]()
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	metrics, _ := GetScrollAreaMetrics(world, area)
	if metrics != (ScrollMetrics{ViewportWidth: 100, ViewportHeight: 80, MaxScrollX: 100, MaxScrollY: 80}) {
		t.Fatalf("hidden bar metrics = %+v", metrics)
	}
	for entity, part := range world.Query[Relation[SurfaceStyle]]().All {
		if part.Ref().Owner == area && isScrollPart(world, entity) {
			if size, _ := world.Get[scene.Size2D](entity); size.Width != 0 || size.Height != 0 {
				t.Fatalf("hidden scrollbar part has size %+v", size)
			}
		}
	}
	if err := scene.SyncUIGlobalTransformSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	step := func() {
		t.Helper()
		if err := scene.DispatchInputEvents2DSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		if err := scene.UIScrollSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		finalizeScrollAreas(world)
		state.EndFrame()
	}
	state.MoveMouse(98, 40)
	state.ScrollMouse(-1, -1)
	step()
	if offset, _ := GetScrollAreaOffset(world, area); offset != (mgl32.Vec2{48, 48}) {
		t.Fatalf("wheel offset = %v", offset)
	}
	// A drag at the former track must move the content with the pointer.
	state.TouchStart(98, 40)
	step()
	state.TouchMove(88, 20)
	step()
	transform, _ := world.Get[scene.UITransform](content)
	if x, y := transform.Translation.X.Value, transform.Translation.Y.Value; x != -58 || y != -68 {
		t.Fatalf("content position after drag = (%v, %v)", x, y)
	}
	state.TouchEnd(88, 20)
	step()
	if cancels != 1 || taps != 0 {
		t.Fatalf("swipe produced %d cancels and %d taps", cancels, taps)
	}
	state.TouchStart(88, 20)
	step()
	state.TouchEnd(88, 20)
	step()
	if taps != 1 {
		t.Fatalf("tap count after touching stationary content = %d", taps)
	}
}

func TestScrollAreaReservedSpace(t *testing.T) {
	world := newUIWorld(t)
	area := SpawnScrollArea(world, ScrollAreaOptions{
		Width: 120, Height: 80, ContentWidth: 120, ContentHeight: 160,
		ReserveScrollbarSpace: true,
	})
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	metrics, _ := GetScrollAreaMetrics(world, area)
	if metrics != (ScrollMetrics{ViewportWidth: 110, ViewportHeight: 70, MaxScrollX: 10, MaxScrollY: 90, HorizontalVisible: true, VerticalVisible: true}) {
		t.Fatalf("metrics=%+v", metrics)
	}
	clip, _ := world.Get[scene.ClipRect2D](area)
	if clip.Width != 110 || clip.Height != 70 {
		t.Fatalf("clip=%+v", clip)
	}
	SetScrollAreaOffset(world, area, mgl32.Vec2{100, 200})
	if offset, _ := GetScrollAreaOffset(world, area); offset != (mgl32.Vec2{10, 90}) {
		t.Fatalf("offset=%v", offset)
	}
	for entity, access := range world.Query[Relation[SurfaceStyle]]().All {
		if access.Ref().Owner != area {
			continue
		}
		size, _ := world.Get[scene.Size2D](entity)
		if world.Has[Part[ScrollTrackHorizontalPart]](entity) && (size.Width != 110 || size.Height != 10) {
			t.Fatalf("horizontal track=%+v", size)
		}
		if world.Has[Part[ScrollTrackVerticalPart]](entity) && (size.Width != 10 || size.Height != 70) {
			t.Fatalf("vertical track=%+v", size)
		}
	}
	world.GetMut[ScrollArea](area).ReserveScrollbarSpace = false
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	metrics, _ = GetScrollAreaMetrics(world, area)
	if metrics.ViewportWidth != 120 || metrics.ViewportHeight != 80 || metrics.HorizontalVisible {
		t.Fatalf("overlay metrics=%+v", metrics)
	}
}
