package ui

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
)

// Constructors install the work their controls need on this world. These
// slots do not schedule systems. Widgets owns one pass in each stage, even
// when controls were created before installation or share a world with HTML.
type widgetSystems struct {
	fields    *fieldSystems
	scroll    *scrollSystems
	authored  func(*ecs.World)
	menus     *menuSystems
	selectors *selectorSystems
	joystick  *joystickSystems
	tabs      func(*ecs.World, *Skin)
	groups    func(*ecs.World, *Skin)
	grid      func(*ecs.World, *Skin)
}

type scrollSystems struct {
	prepare  func(*ecs.World)
	finalize func(*ecs.World)
	part     func(*ecs.World, ecs.Entity, ecs.Entity, surfaceRow, *Skin)
}

var nativeScroll = scrollSystems{prepare: prepareNativeScrollAreas, finalize: finalizeNativeScrollAreas, part: syncScrollAreaElement}

type fieldSystems struct {
	input     *textEditingHandlers
	prepare   func(*ecs.World)
	content   func(*ecs.World, ecs.Entity, ecs.Entity, scene.Text2D, Theme, bool) scene.Text2D
	layout    func(*ecs.World, ecs.Entity, ecs.Entity, scene.UITransform, controlView) (scene.UITransform, bool)
	positions func(*ecs.World)
	part      func(fieldParts, *ecs.World, ecs.Entity, ecs.Entity, surfaceRow, *Skin) fieldParts
}

var nativeFields = fieldSystems{
	input:     &textEditingInput,
	prepare:   prepareFields,
	content:   syncValueText,
	layout:    layoutFieldText,
	positions: syncAuthoredTextPositions,
	part:      fieldParts.sync,
}

// Passing ECS accessors by value keeps temporary geometry on the stack
// across optional handler calls.
type surfaceRow = ecs.Components3[Relation[SurfaceStyle], scene.UITransform, scene.Size2D]

type menuSystems struct {
	metrics    func(*ecs.World) syncMetrics
	indicators func(*ecs.World, *Skin)
	sync       func(*ecs.World, syncMetrics)
	part       func(*ecs.World, ecs.Entity, ecs.Entity, surfaceRow, *Skin, syncMetrics) bool
}

var nativeMenus = menuSystems{
	metrics:    collectSyncMetrics,
	indicators: syncMenuIndicators,
	sync: func(world *ecs.World, metrics syncMetrics) {
		syncMenus(world, metrics)
		syncContextMenus(world, metrics)
	},
	part: func(world *ecs.World, entity, owner ecs.Entity, row surfaceRow, skin *Skin, metrics syncMetrics) bool {
		transform, size := row.B.Get(), row.C.Get()
		switch {
		case world.Has[Part[MenuPanelPart]](entity):
			syncMenuPanelElement(world, entity, owner, &transform, &size, skin, metrics.menus)
		case world.Has[Part[ContextMenuPanelPart]](entity):
			syncContextMenuPanelElement(world, entity, owner, &transform, &size, skin, metrics.contextMenus)
		default:
			return false
		}
		ecs.CommitComponent(row.B, transform)
		return true
	},
}

type selectorSystems struct {
	metrics func(*ecs.World, bool) map[ecs.Entity]selectorMetrics
	sync    func(*ecs.World, map[ecs.Entity]selectorMetrics, bool, *Skin)
	part    func(*ecs.World, ecs.Entity, ecs.Entity, surfaceRow, *Skin, map[ecs.Entity]selectorMetrics) bool
}

var nativeSelectors = selectorSystems{metrics: formSelectorMetrics, sync: syncSelectors, part: syncSelectorPopupPart}

type joystickSystems struct {
	input func(*ecs.World, *scene.InputEvent)
	sync  func(*ecs.World, *Skin)
}

var nativeJoystick = joystickSystems{updateVirtualJoystickInput, syncVirtualJoysticks}

func widgetsFor(world *ecs.World) *widgetSystems {
	return &runtimeSystemsFor(world).widgets
}

// Register by component type, so a constructor and a binding pull in exactly
// the same systems.
func enableWidget[T any](world *ecs.World) {
	switch any(*new(T)).(type) {
	case TextField, Textarea, NumberInput:
		widgetsFor(world).fields = &nativeFields
	case Menu, ContextMenu:
		widgetsFor(world).menus = &nativeMenus
	case Selector:
		widgetsFor(world).selectors = &nativeSelectors
	case Tab:
		widgetsFor(world).tabs = syncTabs
	case ButtonGroup:
		widgetsFor(world).groups = syncButtonGroups
	case ImageGrid:
		widgetsFor(world).grid = syncImageGridSurfaces
	case ScrollArea, ScrollContent:
		widgetsFor(world).scroll = &nativeScroll
	case VirtualJoystick:
		widgetsFor(world).joystick = &nativeJoystick
	case Relation[Control]:
		widgetsFor(world).authored = syncAuthoredControlParts
	}
}

// AllWidgets enables all native widget behaviors for worlds that populate
// components directly through ECS instead of using the UI constructors.
type AllWidgets struct{}

func (AllWidgets) registerRuntime(systems *runtimeSystems) {
	Widgets{}.registerRuntime(systems)
	systems.widgets = widgetSystems{
		authored: syncAuthoredControlParts, scroll: &nativeScroll, fields: &nativeFields, menus: &nativeMenus, selectors: &nativeSelectors,
		joystick: &nativeJoystick, tabs: syncTabs, groups: syncButtonGroups, grid: syncImageGridSurfaces,
	}
}
