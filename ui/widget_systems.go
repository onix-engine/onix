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
	tabs      *tabSystems
	checkbox  *checkboxSystems
	progress  *progressSystems
	number    *numberSystems
	groups    func(*ecs.World, *Skin)
	grid      *gridSystems
}

type checkboxSystems struct {
	reset    func(*ecs.World)
	activate func(*ecs.World, ecs.Entity)
	part     func(*ecs.World, ecs.Entity, ecs.Entity, bool, scene.UITransform, *Skin) scene.UITransform
	defaults func(*Skin, Theme)
}

var nativeCheckbox = checkboxSystems{resetCheckboxes, activateCheckbox, syncCheckboxElement, (*Skin).setCheckboxDefaults}

type progressSystems struct {
	reset   func(*ecs.World)
	pointer func(*ecs.World, *scene.InputEvent)
	sync    func(*ecs.World, *Skin)
}

var nativeProgress = progressSystems{resetProgress, updateProgressPointer, syncProgress}

type numberSystems struct {
	reset func(*ecs.World)
	wheel func(*ecs.World, ecs.Entity, float32) bool
	step  func(*ecs.World, ecs.Entity, int, bool) bool
	sync  func(*ecs.World)
}

var nativeNumber = numberSystems{resetNumberInputs, updateFocusedNumberInputWheel, stepNumberInput, syncNumberInputs}

type tabSystems struct {
	sync     func(*ecs.World, *Skin)
	item     func(*ecs.World, ecs.Entity, TabItem, controlView, *Skin, bool, ControlState) SurfaceStyle
	defaults func(*Skin, Theme)
}

var nativeTabs = tabSystems{syncTabs, syncTabItemSurface, (*Skin).setTabDefaults}

type scrollSystems struct {
	prepare  func(*ecs.World)
	finalize func(*ecs.World)
	part     func(*ecs.World, ecs.Entity, ecs.Entity, surfaceRow, *Skin, scrollPart)
}

var nativeScroll = scrollSystems{prepare: prepareNativeScrollAreas, finalize: finalizeNativeScrollAreas, part: syncScrollAreaElement}

type fieldSystems struct {
	input     *textEditingHandlers
	prepare   func(*ecs.World)
	content   func(*ecs.World, ecs.Entity, ecs.Entity, scene.Text2D, Theme, bool) scene.Text2D
	layout    func(*ecs.World, ecs.Entity, ecs.Entity, scene.UITransform, controlView) (scene.UITransform, bool)
	positions func(*ecs.World)
	part      func(fieldParts, *ecs.World, ecs.Entity, ecs.Entity, surfaceRow, *Skin, scrollPart) fieldParts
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
	part: syncMenuPanelElement,
}

type selectorSystems struct {
	metrics func(*ecs.World, bool) map[ecs.Entity]selectorMetrics
	sync    func(*ecs.World, map[ecs.Entity]selectorMetrics, bool, *Skin)
	part    func(*ecs.World, ecs.Entity, ecs.Entity, surfaceRow, *Skin, map[ecs.Entity]selectorMetrics) bool
}

var nativeSelectors = selectorSystems{metrics: formSelectorMetrics, sync: syncSelectors, part: syncSelectorPopupPart}

type gridSystems struct {
	sync     func(*ecs.World, *Skin)
	defaults func(*Skin, Theme)
}

var nativeGrid = gridSystems{syncImageGridSurfaces, (*Skin).setGridDefaults}

type joystickSystems struct {
	defaults func(*Skin, Theme)
	input    func(*ecs.World, *scene.InputEvent)
	sync     func(*ecs.World, *Skin)
}

var nativeJoystick = joystickSystems{(*Skin).setJoystickDefaults, updateVirtualJoystickInput, syncVirtualJoysticks}

func widgetsFor(world *ecs.World) *widgetSystems {
	return &runtimeSystemsFor(world).widgets
}

// Register by component type, so a constructor and a binding pull in exactly
// the same systems.
func enableWidget[T any](world *ecs.World) {
	switch any(*new(T)).(type) {
	case Toggle[bool]:
		widgetsFor(world).checkbox = &nativeCheckbox
	case Progress:
		widgetsFor(world).progress = &nativeProgress
	case NumberInput:
		widgets := widgetsFor(world)
		widgets.number = &nativeNumber
		widgets.fields = &nativeFields
	case TextField, Textarea:
		widgetsFor(world).fields = &nativeFields
	case Menu, ContextMenu:
		widgetsFor(world).menus = &nativeMenus
	case Selector:
		widgetsFor(world).selectors = &nativeSelectors
	case Tab:
		widgetsFor(world).tabs = &nativeTabs
	case ButtonGroup:
		widgetsFor(world).groups = syncButtonGroups
	case ImageGrid:
		widgetsFor(world).grid = &nativeGrid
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
		checkbox: &nativeCheckbox, progress: &nativeProgress, number: &nativeNumber,
		authored: syncAuthoredControlParts, scroll: &nativeScroll, fields: &nativeFields, menus: &nativeMenus, selectors: &nativeSelectors,
		joystick: &nativeJoystick, tabs: &nativeTabs, groups: syncButtonGroups, grid: &nativeGrid,
	}
}
