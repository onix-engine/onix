package ui

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
)

type ScrollMetrics struct {
	ViewportWidth     float32
	ViewportHeight    float32
	MaxScrollX        float32
	MaxScrollY        float32
	HorizontalVisible bool
	VerticalVisible   bool
}

func MeasureScrollArea(width, height, contentWidth, contentHeight float32) ScrollMetrics {
	return (ScrollArea{Width: width, Height: height, ContentWidth: contentWidth, ContentHeight: contentHeight}).Measure()
}

func (area ScrollArea) bindControl(world *ecs.World, entity ecs.Entity, opts ControlOptions) error {
	if area.Width <= 0 {
		area.Width = opts.Width
	}
	if area.Height <= 0 {
		area.Height = opts.Height
	}
	area.StackIndex = opts.StackIndex
	enableWidget[ScrollArea](world)
	if err := world.Insert(entity, area); err != nil {
		return err
	}
	return installScrollAreaGeometry(world, entity, &area)
}

func installScrollAreaGeometry(world *ecs.World, entity ecs.Entity, area *ScrollArea) error {
	metrics := area.Measure()
	if err := world.Insert(entity, scene.Size2D{Width: area.Width, Height: area.Height}); err != nil {
		return err
	}
	if err := world.Insert(entity, scene.UIScroll{
		Position:              mgl32.Vec2{},
		ViewportSize:          mgl32.Vec2{metrics.ViewportWidth, metrics.ViewportHeight},
		ContentSize:           mgl32.Vec2{area.ContentWidth, area.ContentHeight},
		WheelStep:             scrollWheelStep(area.WheelStep),
		ScrollbarSize:         scrollBarSize(area.BarSize),
		ScrollbarMinThumbSize: scrollMinThumbSize(area.MinThumbSize),
		DisableInput:          area.Controlled,
		DisableDrag:           area.DisableDrag,
		Horizontal:            metrics.MaxScrollX > 0,
		Vertical:              metrics.MaxScrollY > 0,
	}); err != nil {
		return err
	}
	if !world.Has[scene.ClipRect2D](entity) {
		return world.Insert(entity, scene.ClipRect2D{})
	}
	return nil
}

// GetScrollAreaMetrics derives viewport and range data from the current area configuration.
func GetScrollAreaMetrics(world *ecs.World, entity ecs.Entity) (ScrollMetrics, bool) {
	area, ok := world.Get[ScrollArea](entity)
	if !ok {
		return ScrollMetrics{}, false
	}
	return area.Measure(), true
}

// GetScrollAreaOffset exposes positive content offsets while UIScroll
// retains Clay's non-positive child-offset convention internally.
func GetScrollAreaOffset(world *ecs.World, entity ecs.Entity) (mgl32.Vec2, bool) {
	offset, ok := scene.GetUIScrollOffset(world, entity)
	return offset.Mul(-1), ok
}

// SetScrollAreaOffset updates the single UIScroll state and clamps it to
// the area's current range.
func SetScrollAreaOffset(world *ecs.World, entity ecs.Entity, offset mgl32.Vec2) bool {
	metrics, ok := GetScrollAreaMetrics(world, entity)
	if !ok {
		return false
	}
	offset[0] = min(max(offset.X(), 0), metrics.MaxScrollX)
	offset[1] = min(max(offset.Y(), 0), metrics.MaxScrollY)
	scroll := world.GetMut[scene.UIScroll](entity)
	if scroll == nil {
		return false
	}
	scroll.Position = offset.Mul(-1)
	scroll.Momentum = mgl32.Vec2{}
	return true
}

// SetSelectorScrollOffset updates the selector list's single UIScroll
// state using a positive content offset.
func SetSelectorScrollOffset(world *ecs.World, selector ecs.Entity, offset float32) bool {
	updated := false
	for _, access := range world.Query2[SelectorList, scene.UIScroll]().All {
		list := access.A.Mut()
		scroll := access.B.Mut()

		if list.Selector != selector {
			continue
		}
		offset = max(offset, 0)
		scroll.Position[1] = -offset
		scroll.Momentum = mgl32.Vec2{}
		updated = true
		break
	}
	return updated
}

// Measure derives the viewport and scroll range without allocating.
func (area ScrollArea) Measure() ScrollMetrics {
	width, height := max(area.Width, 0), max(area.Height, 0)
	contentWidth, contentHeight := max(area.ContentWidth, 0), max(area.ContentHeight, 0)
	horizontal, vertical := contentWidth > width, contentHeight > height
	viewportWidth, viewportHeight := width, height
	showBars := area.BarSize >= 0
	if area.ReserveScrollbarSpace && showBars {
		bar := scrollBarSize(area.BarSize)
		// A gutter may introduce overflow on the opposite axis. Each axis
		// can become visible only once, so two updates reach the fixed point.
		for range 2 {
			viewportWidth, viewportHeight = width, height
			if vertical {
				viewportWidth = max(width-bar, 0)
			}
			if horizontal {
				viewportHeight = max(height-bar, 0)
			}
			horizontal = contentWidth > viewportWidth
			vertical = contentHeight > viewportHeight
		}
	}
	return ScrollMetrics{
		ViewportWidth: viewportWidth, ViewportHeight: viewportHeight,
		MaxScrollX:        max(contentWidth-viewportWidth, 0),
		MaxScrollY:        max(contentHeight-viewportHeight, 0),
		HorizontalVisible: showBars && horizontal, VerticalVisible: showBars && vertical,
	}
}

func scrollBarSize(size float32) float32 {
	if size == 0 {
		return 10
	}
	return max(size, 0)
}

func scrollWheelStep(step float32) float32 {
	if step > 0 {
		return step
	}
	return 48
}

func scrollMinThumbSize(size float32) float32 {
	if size > 0 {
		return size
	}
	return 24
}

func scrollThumbBarSize(size, barSize float32) float32 {
	if size > 0 {
		return size
	}
	return scrollBarSize(barSize)
}

func scrollHoverBarSize(size, thumbBarSize, barSize float32) float32 {
	if size > 0 {
		return size
	}
	base := scrollThumbBarSize(thumbBarSize, barSize)
	return max(base+4, base)
}

// Resolve the painted interval in track coordinates for both drawing and hit testing.
func scrollThumb(track, viewport, content, minimum, offset float32) (position, size float32) {
	size = scene.ScrollThumbSize(track, viewport, content, minimum)
	if distance := content - viewport; distance > 0 && track > size {
		position = (track - size) * (offset / distance)
	}
	return position, size
}

// A part is resolved once per sync, without adding a component to the entity.
type scrollPart uint8

const (
	scrollTrackX scrollPart = iota + 1
	scrollTrackY
	scrollThumbX
	scrollThumbY
)

func (part scrollPart) vertical() bool {
	return part == scrollTrackY || part == scrollThumbY
}

func (part scrollPart) thumb() bool {
	return part == scrollThumbX || part == scrollThumbY
}

func scrollPartFor(world *ecs.World, entity ecs.Entity) scrollPart {
	switch {
	case world.Has[Part[ScrollTrackHorizontalPart]](entity):
		return scrollTrackX
	case world.Has[Part[ScrollTrackVerticalPart]](entity):
		return scrollTrackY
	case world.Has[Part[ScrollThumbHorizontalPart]](entity):
		return scrollThumbX
	case world.Has[Part[ScrollThumbVerticalPart]](entity):
		return scrollThumbY
	}
	return 0
}

type scrollGeometry struct {
	X, Y, Width, Height float32
	state               ControlState
	visible             bool
}

// Authored sprites keep their size when hidden. Native surfaces instead collapse to zero.
func (area *ScrollArea) scrollbarGeometry(world *ecs.World, owner ecs.Entity, part scrollPart) scrollGeometry {
	m := area.Measure()
	bar := scrollBarSize(area.BarSize)
	length, content := m.ViewportWidth, area.ContentWidth
	edge := max(area.Height-bar, 0)
	vertical := part.vertical()
	g := scrollGeometry{visible: m.HorizontalVisible}
	if vertical {
		length, content = m.ViewportHeight, area.ContentHeight
		edge = max(area.Width-bar, 0)
		g.visible = m.VerticalVisible
	}
	pos := float32(0)
	if part.thumb() {
		offset, _ := GetScrollAreaOffset(world, owner)
		value, hover, drag := offset.X(), area.HoverHorizontal, area.DraggingHorizontal
		if vertical {
			value, hover, drag = offset.Y(), area.HoverVertical, area.DraggingVertical
		}
		g.state = ControlState{Hovered: hover || drag, Pressed: drag}
		thickness := scrollThumbBarSize(area.ThumbBarSize, area.BarSize)
		if g.state.Hovered {
			thickness = scrollHoverBarSize(area.HoverBarSize, area.ThumbBarSize, area.BarSize)
		}
		pos, length = scrollThumb(length, length, content, area.MinThumbSize, value)
		edge += (bar - thickness) * .5
		bar = thickness
	}
	if !vertical {
		g.X, g.Y, g.Width, g.Height = pos, edge, length, bar
	} else {
		g.X, g.Y, g.Width, g.Height = edge, pos, bar, length
	}
	return g
}
