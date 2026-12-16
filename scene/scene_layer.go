package scene

import "github.com/onix-engine/onix/ecs"

// SceneLayer separates camera content and orders complete scenes before local
// world/UI order. Descendants inherit the scene root's layer.
type SceneLayer struct {
	ID, Order uint64
	Overlay   bool
}

func LayerForEntity(world *ecs.World, entity ecs.Entity) SceneLayer {
	for remaining := world.EntityCount() + 1; entity != 0 && remaining > 0; remaining-- {
		if layer, ok := world.Get[SceneLayer](entity); ok {
			return layer
		}
		parent, ok := world.Get[Parent](entity)
		if !ok {
			break
		}
		entity = parent.Entity
	}
	return SceneLayer{}
}

// Camera extraction needs the nearest scene layer as well as visibility up to
// the root. A fallback already knows its layer and passes nil.
func cameraVisible(world *ecs.World, entity ecs.Entity, rendering bool, layer *SceneLayer) bool {
	if !rendering {
		if !IsInteractive(world, entity) {
			return false
		}
		if layer != nil {
			*layer = LayerForEntity(world, entity)
		}
		return true
	}
	for remaining := world.EntityCount() + 1; entity != 0 && remaining > 0; remaining-- {
		if v := world.GetRef[Visibility](entity); v != nil && !v.Visible {
			return false
		}
		// Scene roots pause simulation while retained backgrounds stay visible.
		// Module-local activity still disables that module's authored cameras.
		a := world.GetRef[Activity](entity)
		paused := a != nil && !a.Active
		if layer != nil || paused {
			if current := world.GetRef[SceneLayer](entity); current != nil {
				if layer != nil {
					*layer = *current
					layer = nil
				}
			} else if paused {
				return false
			}
		}
		parent, ok := world.Get[Parent](entity)
		if !ok {
			return true
		}
		entity = parent.Entity
	}
	return entity == 0
}
