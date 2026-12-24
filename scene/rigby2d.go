package scene

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/rigby2d"
)

type Rigby2D struct {
	Player *rigby2d.Player
}

func Rigby2DModelMatrix(transform mgl32.Mat4, ui bool) mgl32.Mat4 {
	// Rigby2D emits Y-down vertices. Only world space needs a Y flip.
	if !ui {
		return transform.Mul4(mgl32.Scale3D(1, -1, 1))
	}
	return transform
}

func UpdateRigby2DSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "update_rigby2d"
	}
	return ecs.SystemConfig{Name: name, System: updateRigby2D}
}

func updateRigby2D(context *ecs.SystemContext) error {
	delta := frameDeltaSeconds(context.World)
	if delta <= 0 {
		return nil
	}
	hierarchy := HierarchyFor(context.World)
	for entity, access := range context.World.Query[Rigby2D]().All {
		if access.Ref().Player != nil && hierarchy.IsActive(entity) {
			access.Mut().Player.Update(delta)
		}
	}
	return nil
}
