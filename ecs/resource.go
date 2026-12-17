package ecs

import "reflect"

type resourceSlot[T any] struct {
	// Slots are identified by pointer. Omit the otherwise generated equality
	// function for each resource and its change ticks.
	_       [0]func()
	value   T
	added   Tick
	changed Tick
}

func (world *World) InsertResource[T any](resource T) {
	slot := world.resourceSlotFor[T]()
	world.mutationVersion++
	tick := world.mutationTick()
	if slot == nil {
		slot = &resourceSlot[T]{added: tick}
		storeTyped[any](&world.resources, reflect.TypeFor[T](), slot)
	}
	slot.value = resource
	slot.changed = tick
}

func (world *World) GetResource[T any]() (value T, ok bool) {
	if ref := world.GetResourceRef[T](); ref != nil {
		return *ref, true
	}
	return
}

// GetResourceRef borrows the resource for reading without marking it changed.
func (world *World) GetResourceRef[T any]() *T {
	if slot := world.resourceSlotFor[T](); slot != nil {
		return &slot.value
	}
	return nil
}

// ResourceChangeTick returns the last write tick, or zero for a missing resource.
func (world *World) ResourceChangeTick[T any]() Tick {
	if slot := world.resourceSlotFor[T](); slot != nil {
		return slot.changed
	}
	return 0
}

// GetResourceMut marks an existing resource changed and returns its address.
// Only a missing resource returns nil, even when T itself is a pointer.
func (world *World) GetResourceMut[T any]() *T {
	slot := world.resourceSlotFor[T]()
	if slot == nil {
		return nil
	}
	slot.changed = world.mutationTick()
	world.mutationVersion++
	return &slot.value
}

func (world *World) RemoveResource[T any]() (value T, ok bool) {
	if slot := world.resourceSlotFor[T](); slot != nil {
		delete(world.resources, reflect.TypeFor[T]())
		world.mutationVersion++
		return slot.value, true
	}
	return
}

func (context *SystemContext) ResourceAdded[T any]() bool {
	slot := context.contextResourceSlot[T]()
	return slot != nil && newTickWindow(context.lastRun, context.thisRun).contains(slot.added)
}

func (context *SystemContext) ResourceChanged[T any]() bool {
	slot := context.contextResourceSlot[T]()
	return slot != nil && newTickWindow(context.lastRun, context.thisRun).contains(slot.changed)
}

func (world *World) resourceSlotFor[T any]() *resourceSlot[T] {
	requireWorld(world)
	if value, ok := world.resources[reflect.TypeFor[T]()]; ok {
		return value.(*resourceSlot[T])
	}
	return nil
}

func (context *SystemContext) contextResourceSlot[T any]() *resourceSlot[T] {
	if context == nil || context.World == nil {
		return nil
	}
	return context.World.resourceSlotFor[T]()
}
