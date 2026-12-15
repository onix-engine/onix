package ecs

import "reflect"

// ComponentType identifies a component without constructing or boxing a value.
type ComponentType struct {
	typ reflect.Type
}

func Type[T any]() ComponentType {
	return ComponentType{typ: reflect.TypeFor[T]()}
}

// PreparedRemoval removes a component set in one archetype migration.
// Copies share the same world-bound transition cache. Missing types are ignored.
type PreparedRemoval struct {
	binding *patchBinding
}

// PrepareRemoval registers the supplied types and binds a reusable removal set.
// Duplicate descriptors are harmless; an empty set never changes an entity.
func (world *World) PrepareRemoval(types ...ComponentType) PreparedRemoval {
	return PreparedRemoval{binding: newPatchBinding(world, nil, types)}
}

func componentTypeMask(world *World, types []ComponentType) componentMask {
	var mask componentMask
	for _, component := range types {
		if component.typ == nil {
			panic("ecs: uninitialized component type")
		}
		mask = maskWith(mask, world.identifyComponent(component.typ))
	}
	return mask
}

// Reserve prepares populated or preallocated source archetypes and reserves
// each destination for capacity entities. Unused shapes still need warming.
func (r PreparedRemoval) Reserve(capacity int) { r.binding.reserve(capacity) }

// Apply returns whether any components were removed. It is allocation-free
// once the source transition and destination capacity have been prepared.
// Cleanup hooks see the complete source row and run before storage is moved.
// Hook panics do not move the row; external side effects are not rolled back.
func (r PreparedRemoval) Apply(entity Entity) bool {
	return r.binding.finish(r.binding.begin(entity))
}

// Queue schedules one batch removal in the bound world.
func (r PreparedRemoval) Queue(commands *Commands, entity Entity) {
	commands.queuePatch(entity, r.binding, r)
}

func (r PreparedRemoval) apply(_ *World, entity Entity) error {
	r.Apply(entity)
	return nil
}
