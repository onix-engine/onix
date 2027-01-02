package scene

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
)

const defaultUIScrollStep = 10

// UIScroll stores allocation-free scrolling state for an absolute-positioned
// UI viewport. Position is the non-positive offset applied by the caller to
// its content transform.
type UIScroll struct {
	Position     mgl32.Vec2
	Momentum     mgl32.Vec2
	ViewportSize mgl32.Vec2
	ContentSize  mgl32.Vec2
	WheelStep    float32
	// ScrollbarSize enables native scrollbar-thumb dragging for this viewport.
	// Zero disables thumb hit testing and leaves content scrolling available.
	ScrollbarSize         float32
	ScrollbarMinThumbSize float32
	// Overlay bars lie inside the viewport without reserving content space.
	ScrollbarOverlay bool
	DisableInput     bool
	DisableDrag      bool
	// DisableContentDrag leaves left-button gestures to text selection while
	// preserving touch scrolling, scrollbar dragging, the wheel and middle-button panning.
	DisableContentDrag bool
	ConsumeWheel       bool
	Horizontal         bool
	Vertical           bool

	pointerOrigin mgl32.Vec2
	scrollOrigin  mgl32.Vec2
	momentumTime  float32
	dragging      bool
	dragAxis      uint8
}

const (
	uiScrollDragContent uint8 = iota
	uiScrollDragHorizontal
	uiScrollDragVertical
	// uiScrollDragPan is the middle-button gesture: content dragging that skips the
	// scrollbar probe and releases without momentum.
	uiScrollDragPan
)

func UIScrollSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "ui_scroll"
	}
	return ecs.SystemConfig{Name: name, System: updateUIScroll}
}

func GetUIScrollOffset(world *ecs.World, entity ecs.Entity) (mgl32.Vec2, bool) {
	scroll, ok := world.Get[UIScroll](entity)
	if !ok {
		return mgl32.Vec2{}, false
	}
	return scroll.Position, true
}

type uiScrollGeometry struct {
	size, viewport, limit mgl32.Vec2
}

func (s *UIScroll) geometry(size Size2D) uiScrollGeometry {
	g := uiScrollGeometry{size: mgl32.Vec2{size.Width, size.Height}, viewport: s.ViewportSize}
	if g.viewport == (mgl32.Vec2{}) {
		g.viewport = g.size
	}
	for axis, enabled := range [2]bool{s.Horizontal, s.Vertical} {
		if g.size[axis] <= 0 {
			g.size[axis] = g.viewport[axis]
		}
		if enabled {
			g.limit[axis] = max(s.ContentSize[axis]-g.viewport[axis], 0)
		}
	}
	return g
}

func (g uiScrollGeometry) clamp(axis int, position float32) float32 {
	return min(max(position, -g.limit[axis]), 0)
}

type uiScrollCandidate struct {
	entity   ecs.Entity
	depth    int
	stack    UIStackIndex
	geometry uiScrollGeometry
	axis     uint8
	captured bool
}

func (c uiScrollCandidate) above(other uiScrollCandidate) bool {
	if other.entity == 0 {
		return true
	}
	if c.captured != other.captured {
		return c.captured
	}
	if c.stack != other.stack {
		return c.stack > other.stack
	}
	if c.depth != other.depth {
		return c.depth > other.depth
	}
	return c.entity > other.entity
}

func updateUIScroll(context *ecs.SystemContext) error {
	world := context.World
	if world == nil {
		return nil
	}
	inputState, ok := world.GetResource[*input.State]()
	if !ok || inputState == nil {
		return nil
	}
	pointer := inputState.Pointer()
	wheel := pointer.WheelX != 0 || pointer.WheelY != 0
	panHeld := inputState.MouseHeld(input.MouseMiddle)
	hierarchy := HierarchyFor(world)
	request, _ := world.GetResource[*RenderRequest]()
	var selected uiScrollCandidate

	for entity, access := range world.Query[UIScroll](ecs.With[Visibility]()).All {
		if hierarchy.flags(entity) != hierarchyEnabled {
			continue
		}
		scroll := access.Get()
		size, _ := world.Get[Size2D](entity)
		geometry := scroll.geometry(size)
		previous := scroll.Position
		scroll.advance(geometry, pointer.Down, panHeld, wheel)
		ecs.CommitComponent(access, scroll)
		if scroll.Position != previous {
			request.Request()
		}
		if scroll.DisableInput || !(wheel || pointer.Down || panHeld) ||
			geometry.limit == (mgl32.Vec2{}) && !(scroll.ConsumeWheel && wheel) {
			continue
		}
		candidate := uiScrollCandidate{entity: entity, geometry: geometry, captured: scroll.dragging}
		if !candidate.captured {
			axis, hit := scroll.hitTest(world, entity, geometry, pointer.X, pointer.Y)
			if !hit {
				continue
			}
			candidate.axis = axis
		}
		candidate.stack, _ = world.Get[UIStackIndex](entity)
		candidate.depth = hierarchy.Depth(entity)
		if candidate.above(selected) {
			selected = candidate
		}
	}

	if selected.entity == 0 {
		return nil
	}
	scroll, _ := world.Get[UIScroll](selected.entity)
	previous := scroll.Position
	wheelMoved := false
	if wheel {
		wheelMoved = selected.applyWheel(world, hierarchy, &scroll, mgl32.Vec2{pointer.WheelX, pointer.WheelY})
		if wheelMoved || scroll.ConsumeWheel {
			inputState.ConsumePointerWheel()
		}
	}
	if pointer.Down && !scroll.DisableDrag || panHeld {
		scroll.drag(selected.geometry, selected.axis, pointer, panHeld, uiScrollScaleFactor(world), frameDeltaSeconds(world))
	}
	world.SetIfChanged(selected.entity, scroll)
	if scroll.Position != previous || wheelMoved {
		request.Request()
		if scroll.dragging && scroll.dragAxis == uiScrollDragContent && pointer.Device == input.PointerDeviceTouch {
			// Allow small finger movements during a tap.
			const touchSlop = 8
			if scroll.Position.Sub(scroll.scrollOrigin).LenSqr() > touchSlop*touchSlop {
				cancelScrolledTouch(world, selected.entity, pointer)
			}
		}
	}
	return nil
}

func (s *UIScroll) advance(g uiScrollGeometry, down, panHeld, wheel bool) {
	disabled := s.DisableInput || s.DisableDrag && s.dragAxis != uiScrollDragPan
	held := down
	if s.dragAxis == uiScrollDragPan {
		held = panHeld
	}
	if disabled {
		s.Momentum = mgl32.Vec2{}
	}
	if s.dragging && (disabled || !held) {
		if !disabled && s.dragAxis == uiScrollDragContent && s.momentumTime > 0 {
			for axis, delta := range s.Position.Sub(s.scrollOrigin) {
				if absFloat32(delta) > 10 {
					s.Momentum[axis] = delta / (s.momentumTime * 25)
				}
			}
		}
		s.pointerOrigin, s.scrollOrigin = mgl32.Vec2{}, mgl32.Vec2{}
		s.momentumTime, s.dragging, s.dragAxis = 0, false, uiScrollDragContent
	}
	s.Position = s.Position.Add(s.Momentum)
	s.Momentum = s.Momentum.Mul(.95)
	for axis, enabled := range [2]bool{s.Horizontal, s.Vertical} {
		if !enabled || absFloat32(s.Momentum[axis]) < .1 || wheel {
			s.Momentum[axis] = 0
		}
		s.Position[axis] = g.clamp(axis, s.Position[axis])
	}
}

// Each axis belongs to the nearest ancestor with overflow on that axis, even
// at the end of its range. A captured drag never chains to another container.
func (c uiScrollCandidate) applyWheel(world *ecs.World, hierarchy *Hierarchy, scroll *UIScroll, delta mgl32.Vec2) bool {
	moved := scroll.wheel(c.geometry, &delta)
	if c.captured {
		return moved
	}
	// The selected entity has already passed the inherited activity and visibility check.
	for entity := hierarchy.Parent(c.entity); entity != 0 && delta != (mgl32.Vec2{}); entity = hierarchy.Parent(entity) {
		parent, ok := world.Get[UIScroll](entity)
		if !ok || parent.DisableInput {
			continue
		}
		size, _ := world.Get[Size2D](entity)
		if parent.wheel(parent.geometry(size), &delta) {
			world.SetIfChanged(entity, parent)
			moved = true
		}
	}
	return moved
}

func (s *UIScroll) wheel(g uiScrollGeometry, delta *mgl32.Vec2) bool {
	step := s.WheelStep
	if step <= 0 {
		step = defaultUIScrollStep
	}
	before := s.Position
	for axis, limit := range g.limit {
		if limit > 0 && delta[axis] != 0 {
			s.Position[axis] = g.clamp(axis, s.Position[axis]+delta[axis]*step)
			delta[axis] = 0
		}
	}
	return before != s.Position
}

func (s *UIScroll) drag(g uiScrollGeometry, axis uint8, pointer input.Pointer, pan bool, scale, deltaTime float32) {
	position := mgl32.Vec2{pointer.X, pointer.Y}
	if !s.dragging {
		if pan {
			axis = uiScrollDragPan
		} else if !pointer.Pressed {
			axis = uiScrollDragContent
		}
		if axis == uiScrollDragContent && pointer.Device != input.PointerDeviceTouch && s.DisableContentDrag {
			return
		}
		s.pointerOrigin, s.scrollOrigin = position, s.Position
		s.dragging, s.dragAxis = true, axis
		if axis == uiScrollDragHorizontal || axis == uiScrollDragVertical {
			s.Momentum = mgl32.Vec2{}
		}
		return
	}
	old := s.Position
	drag := position.Sub(s.pointerOrigin).Mul(1 / scale)
	switch s.dragAxis {
	case uiScrollDragHorizontal, uiScrollDragVertical:
		i := s.dragAxis - uiScrollDragHorizontal
		track := UIScrollTrackSize(s, g.viewport)[i]
		thumb := ScrollThumbSize(track, g.viewport[i], s.ContentSize[i], s.ScrollbarMinThumbSize)
		s.Position[i] = s.scrollOrigin[i] - drag[i]*scrollMaxThumbRatio(track, thumb, g.limit[i])
	default:
		s.Position = s.scrollOrigin.Add(drag)
	}
	for i := range g.limit {
		s.Position[i] = g.clamp(i, s.Position[i])
	}
	moved := s.Position.Sub(old)
	if s.dragAxis != uiScrollDragContent {
		s.momentumTime = 0
	} else if absFloat32(moved.X()) < .1 && absFloat32(moved.Y()) < .1 && s.momentumTime > .15 {
		s.pointerOrigin, s.scrollOrigin = position, s.Position
		s.momentumTime = 0
	} else {
		s.momentumTime += deltaTime
	}
}

func uiScrollScaleFactor(world *ecs.World) float32 {
	if viewport, ok := world.GetResource[ViewportSize](); ok && viewport.ScaleFactor > 0 {
		return viewport.ScaleFactor
	}
	return 1
}

// UIScrollTrackSize excludes the shared corner when both overlay bars are visible.
func UIScrollTrackSize(scroll *UIScroll, viewport mgl32.Vec2) mgl32.Vec2 {
	if scroll.ScrollbarOverlay {
		if scroll.Vertical {
			viewport[0] = max(viewport[0]-scroll.ScrollbarSize, 0)
		}
		if scroll.Horizontal {
			viewport[1] = max(viewport[1]-scroll.ScrollbarSize, 0)
		}
	}
	return viewport
}

func (s *UIScroll) hitTest(world *ecs.World, entity ecs.Entity, g uiScrollGeometry, x, y float32) (uint8, bool) {
	if g.size.X() <= 0 || g.size.Y() <= 0 {
		return 0, false
	}
	transform, _ := world.Get[UIGlobalTransform](entity)
	if transform.Matrix == (mgl32.Mat4{}) {
		authored := world.GetRef[UITransform](entity)
		if authored == nil {
			return 0, false
		}
		viewport, _ := world.GetResource[ViewportSize]()
		transform.Matrix = authored.LocalMatrix(UIResolveContext{
			ScaleFactor: viewport.ScaleFactor, BaseSize: g.size, Viewport: mgl32.Vec2{viewport.Width, viewport.Height},
		})
	}
	base := quadBaseTransform(transform.Matrix, anchorForEntity2D(world, entity), g.size.X(), g.size.Y(), true)
	local := base.Inv().Mul4x1(mgl32.Vec4{x, y, 0, 1})
	if local.W() == 0 {
		return 0, false
	}
	local = local.Mul(1 / local.W())
	if !(local.X() >= 0 && local.X() <= g.size.X() && local.Y() >= 0 && local.Y() <= g.size.Y()) {
		return 0, false
	}
	axis := s.scrollbarAxis(g, local.X(), local.Y())
	if transform.clip.containsPoint(x, y) {
		return axis, true
	}
	// Classic bars sit outside their own content clip, but still inherit
	// the enclosing container's clip, just like their visuals.
	if s.ScrollbarOverlay || axis == uiScrollDragContent {
		return 0, false
	}
	parent, _ := world.Get[Parent](entity)
	ancestor, _ := world.Get[UIGlobalTransform](parent.Entity)
	return axis, ancestor.clip.containsPoint(x, y)
}

func (s *UIScroll) scrollbarAxis(g uiScrollGeometry, x, y float32) uint8 {
	bar := s.ScrollbarSize
	if bar <= 0 {
		return uiScrollDragContent
	}
	track := UIScrollTrackSize(s, g.viewport)
	if g.limit.Y() > 0 && x >= max(g.size.X(), g.viewport.X())-bar && y <= track.Y() {
		return uiScrollDragVertical
	}
	if g.limit.X() > 0 && y >= max(g.size.Y(), g.viewport.Y())-bar && x <= track.X() {
		return uiScrollDragHorizontal
	}
	return uiScrollDragContent
}

// ActiveScrollbars reports hover or capture for both axes in one hit test.
// The caller supplies the area's current Size2D alongside its scroll state.
func (s *UIScroll) ActiveScrollbars(world *ecs.World, entity ecs.Entity, size Size2D) (active [2]bool) {
	if s.ScrollbarSize <= 0 || s.DisableInput {
		return active
	}
	captured := s.dragging && (s.dragAxis == uiScrollDragHorizontal || s.dragAxis == uiScrollDragVertical)
	state, _ := world.GetResource[*input.State]()
	if (!captured && state == nil) || !IsInteractive(world, entity) {
		return active
	}
	if captured {
		active[s.dragAxis-uiScrollDragHorizontal] = true
	}
	if state != nil {
		pointer := state.Pointer()
		if axis, hit := s.hitTest(world, entity, s.geometry(size), pointer.X, pointer.Y); hit && axis != uiScrollDragContent {
			active[axis-uiScrollDragHorizontal] = true
		}
	}
	return active
}

// UIScrollScrollbarActive keeps a thumb expanded while hovered or captured.
// axis is 0 for horizontal and 1 for vertical.
func UIScrollScrollbarActive(world *ecs.World, entity ecs.Entity, axis uint8) bool {
	scroll := world.GetRef[UIScroll](entity)
	if scroll == nil || axis >= 2 {
		return false
	}
	size, _ := world.Get[Size2D](entity)
	return scroll.ActiveScrollbars(world, entity, size)[axis]
}

// ScrollThumbSize resolves the proportional scrollbar thumb within its track.
func ScrollThumbSize(trackSize, viewportSize, contentSize, minThumbSize float32) float32 {
	if trackSize <= 0 {
		return 0
	}
	if contentSize <= 0 || viewportSize <= 0 || contentSize <= viewportSize {
		return trackSize
	}
	if minThumbSize <= 0 {
		minThumbSize = 24
	}
	return min(max(trackSize*(viewportSize/contentSize), minThumbSize), trackSize)
}

func scrollMaxThumbRatio(trackSize, thumbSize, maxScroll float32) float32 {
	if maxScroll <= 0 || trackSize <= thumbSize {
		return 0
	}
	return maxScroll / (trackSize - thumbSize)
}
