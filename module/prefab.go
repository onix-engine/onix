package module

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
)

// Prefab is a reusable ECS bundle scoped to one module instance. Copies share
// the prepared binding. Its parent must remain owned by the same instance.
type Prefab struct {
	owner                      *Context
	prepared                   ecs.PreparedBundle
	parent                     ecs.Entity
	resetParent, resetActivity bool
}

// PreparePrefab checks private components once and prepares the archetype.
// Static component values are copied as in ecs.Bundle. Use PutEntity for values
// that must be constructed separately for each entity.
func (c *Content) PreparePrefab(bundle ecs.Bundle) Prefab {
	p := c.bindBundle(&bundle)
	p.prepared = c.context.runtime.world.PrepareBundle(bundle)
	return p
}

// SpawnPrefab has the same command boundary and panic behavior as Spawn.
func (c *Content) SpawnPrefab(p Prefab) ecs.Entity {
	if c == nil || !c.context.Alive() {
		panic(ErrDisposed)
	}
	if p.owner != c.context || p.parent != c.Root() && !c.owns(p.parent) {
		panic(ErrOwnership)
	}
	return p.spawn(ecs.Bundle{})
}

// Spawn creates a private entity. The module supplies its activity, ownership
// and default parent. A supplied parent must be a static, owned entity.
func (c *Content) Spawn(bundle ecs.Bundle) ecs.Entity {
	p := c.bindBundle(&bundle)
	return p.spawn(bundle)
}

func (c *Content) bindBundle(bundle *ecs.Bundle) Prefab {
	if c == nil || !c.context.Alive() {
		panic(ErrDisposed)
	}
	if c.Root() == 0 {
		panic(ErrOwnership)
	}
	p := Prefab{owner: c.context, parent: c.Root()}
	var hasParent, explicitOrder bool
	for component := range bundle.Components {
		switch componentPolicy(component.Type()) {
		case engineComponent:
			panic(ErrOwnership)
		case parentComponent:
			parent, ok := component.Value[scene.Parent]()
			if !ok || parent.Entity != 0 && !c.owns(parent.Entity) {
				panic(ErrOwnership)
			}
			hasParent = true
			if parent.Entity == 0 {
				p.resetParent = true
			} else {
				p.parent = parent.Entity
			}
		case activityComponent:
			p.resetActivity = true
		case orderComponent:
			explicitOrder = true
		}
	}
	if explicitOrder {
		bundle.Put(explicitPainterOrder{})
	}
	if !hasParent {
		bundle.Put(scene.Parent{Entity: p.parent})
	}
	bundle.Put(entityOwner{context: c.context})
	if !p.resetActivity {
		bundle.Put(scene.Activity{Active: c.context.enabled})
	}
	return p
}

func (p Prefab) spawn(bundle ecs.Bundle) ecs.Entity {
	r := p.owner.runtime
	var entity ecs.Entity
	if r.busy {
		count := 1
		if p.resetParent {
			count++
		}
		if p.resetActivity {
			count++
		}
		if err := r.claimPrivateCommands(count); err != nil {
			panic(err)
		}
		commands := r.world.Commands()
		if p.prepared != (ecs.PreparedBundle{}) {
			entity = commands.SpawnPrepared(p.prepared)
		} else {
			entity = commands.Spawn(bundle)
		}
		if p.resetParent {
			commands.Insert(entity, scene.Parent{Entity: p.parent})
		}
		if p.resetActivity {
			commands.Insert(entity, scene.Activity{Active: p.owner.enabled})
		}
	} else {
		if p.prepared != (ecs.PreparedBundle{}) {
			entity = r.world.SpawnPrepared(p.prepared)
		} else {
			entity = r.world.Spawn(bundle)
		}
		if p.resetParent {
			_ = r.world.Insert(entity, scene.Parent{Entity: p.parent})
		}
		if p.resetActivity {
			_ = r.world.Insert(entity, scene.Activity{Active: p.owner.enabled})
		}
	}
	p.owner.trackSpawn(entity, p.parent)
	return entity
}
