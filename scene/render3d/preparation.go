package render3d

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
)

// QueueMaterialUploads resolves registered generic materials and submesh slots
// with the same readers as rendering, without acquiring GPU handles.
func QueueMaterialUploads(queue *graphics.UploadQueue, world *ecs.World, entity ecs.Entity) {
	state, _ := world.GetResource[*World]()
	queue.AddMaterial3D(state.materialFor(world, entity, -1))
	if state == nil {
		// Before registration a mesh may not yet be attached. Warm all authored slots.
		if material := world.GetRef[Material[graphics.StandardMaterial]](entity); material != nil {
			for slot := range material.Materials {
				queue.AddMaterial3D(state.materialFor(world, entity, slot))
			}
		}
	} else if mesh := world.GetRef[Mesh](entity); mesh != nil && mesh.Mesh != nil {
		for _, part := range mesh.Mesh.Submeshes {
			queue.AddMaterial3D(state.materialFor(world, entity, int(part.Material)))
		}
	}
}
