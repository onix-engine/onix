package ui

import (
	"errors"
	"unicode/utf8"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/scene"
)

// Variant associates an entity with one strongly typed owner state.
type Variant[T comparable] struct {
	State   T
	Entity  ecs.Entity
	Enabled bool
}

// Variants stores the authored entities controlled by one state domain.
type Variants[T comparable] struct {
	Items []Variant[T]
}

type ControlVariant uint8

const (
	VariantAlways ControlVariant = iota
	VariantInputNormal
	VariantUnfocusedNormal
	VariantClosedNormal
	VariantHovered
	VariantUnfocusedHovered
	VariantClosedHovered
	VariantPressed
	VariantFocused
	VariantChecked
	VariantOpen
	VariantOpenEnabled
)

// Relation links a control part to its owner. T identifies the relation's
// domain, while semantic purpose is represented by a separate Part marker.
type Relation[T any] struct {
	Owner ecs.Entity
}

// Part is a zero-sized, strongly typed semantic marker.
type Part[T any] struct{}

// Indexed adds an ordinal to a repeated part.
type Indexed[T any] struct{ Value int }

type (
	BodyPart                  struct{}
	TitlePart                 struct{}
	LabelPart                 struct{}
	IconPart                  struct{}
	ValuePart                 struct{}
	ItemPart                  struct{}
	TrackPart                 struct{}
	KnobPart                  struct{}
	FillPart                  struct{}
	ThumbPart                 struct{}
	PanelPart                 struct{}
	CaretPart                 struct{}
	SelectionPart             struct{}
	IncrementPart             struct{}
	DecrementPart             struct{}
	SelectorListPart          struct{}
	FrameBorderPart           struct{}
	SelectorPanelPart         struct{}
	SelectorScrollTrackPart   struct{}
	SelectorScrollThumbPart   struct{}
	MenuPanelPart             struct{}
	ContextMenuPanelPart      struct{}
	ScrollTrackHorizontalPart struct{}
	ScrollTrackVerticalPart   struct{}
	ScrollThumbHorizontalPart struct{}
	ScrollThumbVerticalPart   struct{}
	VirtualJoystickTrackPart  struct{}
	VirtualJoystickKnobPart   struct{}
)

type ControlOptions struct {
	X, Y          float32
	Width, Height float32
	StackIndex    int
	Disabled      bool
	PassThrough   bool
}

// Both native and authored fields use the same editing state. Password
// masking belongs to single-line inputs only.
func newTextMode[T TextControlMode](field *TextField, wrap bool, padding float32) T {
	var mode T
	if area, ok := any(&mode).(*Textarea); ok {
		area.Wrap, area.Padding = wrap, padding
		field.Password = false
	}
	return mode
}

func (opts ControlOptions) textField(value, placeholder string, password bool, maxRunes int, fontSize, dpi float64) (TextField, scene.ClipRect2D) {
	field := TextField{
		Value: value, Placeholder: placeholder, Password: password, Caret: utf8.RuneCountInString(value),
		MaxRunes: maxRunes, FontSize: fontSize, DPI: dpi,
	}
	return field, scene.ClipRect2D{Width: opts.Width, Height: opts.Height}
}

func (control TextControl[T]) bindControl(world *ecs.World, entity ecs.Entity, opts ControlOptions) error {
	field, clip := opts.textField(control.Value, control.Placeholder, control.Password, control.MaxRunes, control.FontSize, control.DPI)
	mode := newTextMode[T](&field, control.Wrap, control.Padding)
	enableWidget[TextField](world)
	if err := world.Insert(entity, field); err != nil {
		return err
	}
	if _, multiline := any(mode).(Textarea); multiline {
		world.Discard(entity, ecs.Type[Input]())
	} else {
		world.Discard(entity, ecs.Type[Textarea]())
	}
	if err := world.Insert(entity, mode); err != nil {
		return err
	}
	if err := world.Insert(entity, clip); err != nil {
		return err
	}
	if field.Password {
		return world.Insert(entity, textFieldMaskCache{})
	}
	world.Discard(entity, ecs.Type[textFieldMaskCache]())
	return nil
}

// Fresh controls can assemble the whole entity before spawning. Existing
// entities keep their authored transform, visuals and interaction state.
func (opts ControlOptions) components() (scene.Size2D, scene.InputTarget2D) {
	size := scene.Size2D{Width: opts.Width, Height: opts.Height}
	target := scene.InputTarget2D{
		Width: opts.Width, Height: opts.Height,
		Disabled: opts.Disabled, PassThrough: opts.PassThrough,
	}
	return size, target
}

func insertControlBinding[T any](world *ecs.World, entity ecs.Entity, opts ControlOptions, component T) error {
	// Concrete calls let Go drop the other bindings, even when the runtime
	// needs their component types for queries.
	switch binding := any(component).(type) {
	case ScrollArea:
		return binding.bindControl(world, entity, opts)
	case VirtualJoystick:
		return binding.bindControl(world, entity, opts)
	case TextControl[Input]:
		return binding.bindControl(world, entity, opts)
	case TextControl[Textarea]:
		return binding.bindControl(world, entity, opts)
	case *ScrollArea:
		return binding.bindControl(world, entity, opts)
	case *VirtualJoystick:
		return binding.bindControl(world, entity, opts)
	case *TextControl[Input]:
		return binding.bindControl(world, entity, opts)
	case *TextControl[Textarea]:
		return binding.bindControl(world, entity, opts)
	}
	if err := world.Insert(entity, component); err != nil {
		return err
	}
	enableWidget[T](world)
	return nil
}

// SpawnControl creates a behavior-only control root. Parts are ordinary
// child entities linked by the behavior that owns them.
func SpawnControl[T any](world *ecs.World, opts ControlOptions, component T) ecs.Entity {
	entity := world.Spawn(newInteractiveBundle(opts, 0))
	_ = insertControlBinding(world, entity, opts, component)
	return entity
}

// BindControl installs reusable control behavior on an existing static entity.
func BindControl[T any](world *ecs.World, entity ecs.Entity, opts ControlOptions, component T) error {
	if err := bindControlRoot(world, entity, opts); err != nil {
		return err
	}
	if err := insertControlBinding(world, entity, opts, component); err != nil {
		return err
	}
	setUIStackIndex(world, entity, opts.StackIndex)
	return nil
}

// Keep the common ECS writes independent of the behavior's type.
func bindControlRoot(world *ecs.World, entity ecs.Entity, opts ControlOptions) error {
	if world == nil || entity == 0 {
		return errors.New("UI control target is invalid")
	}
	if !world.Has[Control](entity) {
		if err := world.Insert(entity, Control{}); err != nil {
			return err
		}
	}
	size, target := opts.components()
	if err := world.Insert(entity, target); err != nil {
		return err
	}
	if !world.Has[scene.InputState2D](entity) {
		if err := world.Insert(entity, scene.InputState2D{}); err != nil {
			return err
		}
	}
	return world.Insert(entity, size)
}

func BindVariant[T comparable](world *ecs.World, owner ecs.Entity, variant Variant[T]) error {
	if variant.Entity == 0 {
		return errors.New("UI variant entity is zero")
	}
	if variants := world.GetMut[Variants[T]](owner); variants != nil {
		for index := range variants.Items {
			if variants.Items[index].Entity == variant.Entity {
				variants.Items[index] = variant
				return nil
			}
		}
		variants.Items = append(variants.Items, variant)
		return nil
	}
	return world.Insert(owner, Variants[T]{Items: []Variant[T]{variant}})
}

func UnbindVariant[T comparable](world *ecs.World, owner, entity ecs.Entity) {
	variants := world.GetMut[Variants[T]](owner)
	if variants == nil {
		return
	}
	for index := range variants.Items {
		if variants.Items[index].Entity != entity {
			continue
		}
		variants.Items = append(variants.Items[:index], variants.Items[index+1:]...)
		break
	}
	if len(variants.Items) == 0 {
		world.Discard(owner, ecs.Type[Variants[T]]())
	}
}

func BindRelation[T any](world *ecs.World, entity, owner ecs.Entity) error {
	if err := world.Insert(entity, Relation[T]{Owner: owner}); err != nil {
		return err
	}
	enableWidget[Relation[T]](world)
	return nil
}

func BindPart[T any](world *ecs.World, entity ecs.Entity) error {
	if world.Has[Part[T]](entity) {
		return nil
	}
	return world.Insert(entity, Part[T]{})
}

func FindPart[P, T any](world *ecs.World, owner ecs.Entity) (ecs.Entity, bool) {
	result := partEntities[P, T](world)[owner]
	return result, result != 0
}

type partIndex[P, T any] struct {
	entities    map[ecs.Entity]ecs.Entity
	retention   reuse.MapRetention
	versions    [2]uint64
	idle        uint8
	initialized bool
	used        bool
}

func (index *partIndex[P, T]) MaintainCache() {
	if !index.used {
		if index.idle < reuse.RetentionFrames {
			index.idle++
		}
		if index.idle == reuse.RetentionFrames {
			index.entities = nil
			index.retention = reuse.MapRetention{}
			index.initialized = false
		}
		return
	}
	index.used, index.idle = false, 0
	index.entities = index.retention.Trim(index.entities, 64)
}

// Cache entities, never component pointers. Column migration changes these
// versions too, preserving the first match in the current query order.
func partEntities[P, T any](world *ecs.World) map[ecs.Entity]ecs.Entity {
	index := world.FrameValue[partIndex[P, T], partIndex[P, T]]()
	index.used = true
	var versions [2]uint64
	versions[0], _ = world.ComponentRevision[Relation[T]]()
	versions[1], _ = world.ComponentRevision[Part[P]]()
	if index.initialized && index.versions == versions {
		return index.entities
	}
	if index.entities == nil {
		index.entities = make(map[ecs.Entity]ecs.Entity)
	}
	index.retention.Record(len(index.entities))
	clear(index.entities)
	for entity, access := range world.Query[Relation[T]](ecs.With[Part[P]]()).All {
		relation := access.Get()

		if _, exists := index.entities[relation.Owner]; !exists {
			index.entities[relation.Owner] = entity
		}
	}
	index.versions, index.initialized = versions, true
	return index.entities
}

func syncControlVariants(world *ecs.World) {
	for entity, access := range world.Query[Variants[ControlVariant]]().All {
		visible := hierarchyVisible(world, entity)
		state := readVariantState(world, entity)
		for _, variant := range access.Ref().Items {
			setVisible(world, variant.Entity, visible && variant.Enabled && state.matches(variant.State))
		}
	}
}

type variantState struct {
	hovered, pressed, disabled, focused, checked, open bool
}

func readVariantState(world *ecs.World, entity ecs.Entity) variantState {
	pointer := world.GetRef[scene.InputState2D](entity)
	target := world.GetRef[scene.InputTarget2D](entity)
	field := world.GetRef[TextField](entity)
	toggle := world.GetRef[Toggle[bool]](entity)
	menu := world.GetRef[Menu](entity)
	selector := world.GetRef[Selector](entity)
	return variantState{
		hovered: pointer != nil && pointer.Hovered, pressed: pointer != nil && pointer.Pressed,
		disabled: target != nil && target.Disabled, focused: field != nil && field.Focused,
		checked: toggle != nil && toggle.Value, open: menu != nil && menu.Open || selectorIsOpen(world, entity, selector),
	}
}

func (s variantState) matches(variant ControlVariant) bool {
	switch variant {
	case VariantAlways:
		return true
	case VariantInputNormal:
		return !s.hovered && !s.pressed
	case VariantUnfocusedNormal:
		return !s.hovered && !s.pressed && !s.focused
	case VariantClosedNormal:
		return !s.hovered && !s.pressed && !s.open
	case VariantHovered:
		return s.hovered && !s.pressed && !s.disabled
	case VariantUnfocusedHovered:
		return s.hovered && !s.pressed && !s.focused && !s.disabled
	case VariantClosedHovered:
		return s.hovered && !s.pressed && !s.open && !s.disabled
	case VariantPressed:
		return s.pressed && !s.disabled
	case VariantFocused:
		return s.focused && !s.disabled
	case VariantChecked:
		return s.checked
	case VariantOpen:
		return s.open
	case VariantOpenEnabled:
		return s.open && !s.disabled
	default:
		return false
	}
}
