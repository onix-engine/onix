package ui

import (
	"math"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func isContextMenuPick(world *ecs.World, entity ecs.Entity) bool {
	if entity == 0 {
		return false
	}
	return world.Has[ContextMenuItem](entity)
}

func closeContextMenus(world *ecs.World) {
	for _, access := range world.Query[ContextMenu]().All {
		menu := access.Mut()

		menu.Open = false
	}
}

func closeOtherSelectors(world *ecs.World, picked ecs.Entity) {
	keep := ecs.Entity(0)
	if world.Has[Selector](picked) {
		keep = picked
	} else if item, ok := world.Get[SelectorItem](picked); ok {
		keep = item.Owner
	}
	for entity, access := range world.Query[Selector]().All {
		if entity != keep {
			if world.Has[htmlui.Control](entity) {
				SetHTMLSelectOpen(world, entity, false)
			} else if access.Ref().Open {
				access.Mut().Open = false
			}
		}
	}
}

func selectorItemHeight(selector *Selector, control *scene.InputTarget2D) float32 {
	if selector.ItemHeight > 0 {
		return selector.ItemHeight
	}
	return control.Height
}

func selectorPopupGap(world *ecs.World, entity ecs.Entity) float32 {
	if p := popupFor(world, entity); p != nil && p.authoredFont {
		return htmlSelectorPopupGap
	}
	return 0
}

func selectorListHorizontalLayout(viewport *scene.ViewportSize, transform *scene.UIGlobalTransform, width float32) (float32, float32) {
	if viewport == nil || viewport.Width <= 0 || transform == nil {
		return width, 0
	}
	direction := transform.Matrix.Col(0)
	if direction.X() <= 1e-6 || abs32(direction.Y()) > 1e-6 {
		return width, 0
	}
	origin := transform.Matrix.Col(3)
	width = min(width, viewport.Width/direction.X())
	x := max(-origin.X(), min(float32(0), viewport.Width-origin.X()-width*direction.X()))
	return width, x / direction.X()
}

func selectorListVerticalLayout(viewport *scene.ViewportSize, transform *scene.UIGlobalTransform, control *scene.InputTarget2D, height, gap float32, upward bool) (float32, bool) {
	if viewport == nil || viewport.Width <= 0 || viewport.Height <= 0 {
		return height, upward
	}
	if transform == nil {
		return min(height, viewport.Height), upward
	}
	direction := transform.Matrix.Col(1).Vec2()
	if abs32(direction.X())+abs32(direction.Y()) <= 1e-6 {
		// The first UI sync can precede global transform propagation.
		return min(height, viewport.Height), upward
	}
	// Project the control's two top corners and extend them along its local Y axis.
	topLeft := transform.Matrix.Col(3).Vec2()
	topRight := topLeft.Add(transform.Matrix.Col(0).Vec2().Mul(control.Width))
	down := direction.Mul(control.Height)
	below := min(
		selectorRaySpace(topLeft.Add(down), direction.X(), direction.Y(), viewport.Width, viewport.Height),
		selectorRaySpace(topRight.Add(down), direction.X(), direction.Y(), viewport.Width, viewport.Height),
	)
	above := min(
		selectorRaySpace(topLeft, -direction.X(), -direction.Y(), viewport.Width, viewport.Height),
		selectorRaySpace(topRight, -direction.X(), -direction.Y(), viewport.Width, viewport.Height),
	)
	above, below = max(above-gap, 0), max(below-gap, 0)
	preferred, other := below, above
	if upward {
		preferred, other = above, below
	}
	if height > preferred && (height <= other || other > preferred) {
		upward = !upward
		preferred = other
	}
	return min(height, max(preferred, 0)), upward
}

func selectorRaySpace(origin mgl32.Vec2, dx, dy, width, height float32) float32 {
	space := float32(math.Inf(1))
	for _, axis := range [][3]float32{{origin.X(), dx, width}, {origin.Y(), dy, height}} {
		position, direction, limit := axis[0], axis[1], axis[2]
		if position < 0 || position > limit {
			return 0
		}
		switch {
		case direction > 0:
			space = min(space, (limit-position)/direction)
		case direction < 0:
			space = min(space, -position/direction)
		}
	}
	if math.IsInf(float64(space), 1) {
		return 0
	}
	return max(space, 0)
}

func abs32(value float32) float32 {
	if value < 0 {
		return -value
	}
	return value
}

func hierarchyVisible(world *ecs.World, entity ecs.Entity) bool {
	for remaining := world.EntityCount() + 1; entity != 0 && remaining > 0; remaining-- {
		if visibility := world.GetRef[scene.Visibility](entity); visibility != nil && !visibility.Visible {
			return false
		}
		parent, ok := world.Get[scene.Parent](entity)
		if !ok {
			return true
		}
		entity = parent.Entity
	}
	return entity == 0
}

func setTabSubtreeVisible(world *ecs.World, parentChildren []tabParentChild, childRanges map[ecs.Entity]tabChildRange, entity ecs.Entity, visible bool) {
	setVisible(world, entity, visible)
	for _, relation := range tabChildren(parentChildren, childRanges, entity) {
		setTabSubtreeVisible(world, parentChildren, childRanges, relation.child, visible)
	}
}

func inputCoordsForUI(screenX, screenY float32) (float32, float32) {
	return screenX, screenY
}

func selectorIsOpen(world *ecs.World, entity ecs.Entity, selector *Selector) bool {
	if control := world.GetRef[htmlui.Control](entity); control != nil {
		return control.Open
	}
	return selector != nil && selector.Open
}
