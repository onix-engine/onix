package module

import (
	"slices"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
)

type structuralChanges struct {
	pendingEntities map[ecs.Entity]pendingEntity
	dirtyEntities   []*Context
	despawnEntities []ecs.Entity
	commands        []structuralCommand
	privateCommands int
	queryDepth      int
	busy            bool
	loading         bool
	orderDirty      bool
	disposedDirty   bool
}

type structuralCommand struct {
	context *Context
	scene   *Scene
	entity  ecs.Entity
	parent  ecs.Entity
}

// Track the latest parent of reserved and reparented entities. A cycle check
// then walks only the ancestor chain, independently of the command count.
type pendingEntity struct {
	owner  *Context
	parent ecs.Entity
}

func (r *Runtime) privateParent(entity ecs.Entity) ecs.Entity {
	if node, ok := r.pendingEntities[entity]; ok {
		return node.parent
	}
	parent, _ := r.world.Get[scene.Parent](entity)
	return parent.Entity
}

func (r *Runtime) command(command structuralCommand) error {
	if !r.commandSpace() {
		return ErrCommandFull
	}
	r.commands = append(r.commands, command)
	if !r.busy && !r.loading {
		return r.flushStructural()
	}
	if command.parent != 0 {
		r.pendingEntities[command.entity] = pendingEntity{owner: command.context, parent: command.parent}
	}
	return nil
}

func (s *Scene) Dispose() error {
	if s == nil || !s.context.live || s.context.disposing || s.disposeQueued || s.runtime.closed {
		return nil
	}
	r := s.runtime
	if s != r.preparing && (r.preparing != nil || r.manager.switching && r.busy) {
		return ErrBusy
	}
	if !s.runtime.commandSpace() {
		return ErrCommandFull
	}
	s.disposeQueued = true
	return s.runtime.command(structuralCommand{scene: s})
}

// An Install query may make its own ECS writes visible, but state delivery
// and module destruction must wait until every instance has been bound.
func (r *Runtime) finishTraversal() error {
	r.busy = false
	if r.loading {
		return r.flushPrivateCommands()
	}
	return r.flushStructural()
}

// Lifecycle hooks share one boundary. Failed hooks cannot publish a provisional
// snapshot, but reserved entities and structural commands still need a commit.
func (r *Runtime) finishLifecycle(err error) error {
	r.busy = false
	if err != nil {
		r.clearChanges()
	}
	if len(r.changes) == 0 && len(r.commands) == 0 && r.privateCommands == 0 {
		return err
	}
	return joinError(err, r.flushStructural())
}

func (r *Runtime) flushPrivateCommands() error {
	err := r.world.FlushCommands()
	r.privateCommands = 0
	return err
}

func (r *Runtime) flushStructural() error {
	result := r.flushStates()
	result = joinError(result, r.flushPrivateCommands())
	if len(r.commands) != 0 {
		r.SyncScopes()
	}

	r.busy = true // Destroy hooks may enqueue more changes; never recurse.
	for i := 0; i < len(r.commands); i++ {
		command := r.commands[i]
		if command.scene != nil {
			result = joinError(result, r.disposeScene(command.scene))
		} else if command.parent != 0 {
			result = joinError(result, r.reparentPrivate(command))
		} else if command.entity != 0 {
			r.despawnPrivate(command.context, command.entity)
		} else {
			c := command.context
			for j := c.end - 1; j >= c.index; j-- {
				result = joinError(result, r.disposeContext(&c.scene.modules[j]))
			}
		}
	}
	clear(r.commands)
	r.commands = r.commands[:0]
	clear(r.pendingEntities)
	for _, c := range r.dirtyEntities {
		c.entities = slices.DeleteFunc(c.entities, func(entity ecs.Entity) bool { return !r.world.IsAlive(entity) })
		c.entitiesDirty = false
	}
	clear(r.dirtyEntities)
	r.dirtyEntities = r.dirtyEntities[:0]
	r.busy = false
	r.pruneDisposed()
	if r.orderDirty {
		result = joinError(result, r.syncDrawOrder())
		r.orderDirty = false
	}
	if r.preparing == nil && !r.loading && !r.manager.switching {
		result = joinError(result, r.manager.flush())
	}
	r.SyncScopes()
	return result
}

func (r *Runtime) commandSpace() bool {
	return len(r.commands)+r.privateCommands < r.options.CommandCapacity
}

func (r *Runtime) claimPrivateCommands(count int) error {
	if len(r.commands)+r.privateCommands+count > r.options.CommandCapacity {
		return ErrCommandFull
	}
	r.privateCommands += count
	return nil
}

func (r *Runtime) despawnPrivate(c *Context, root ecs.Entity) {
	if !r.world.IsAlive(root) {
		return
	}
	// Cached adjacency includes procedural descendants and visits each once.
	r.despawnEntities = append(r.despawnEntities[:0], root)
	hierarchy := scene.HierarchyFor(r.world)
	for i := 0; i < len(r.despawnEntities); i++ {
		for child := hierarchy.FirstChild(r.despawnEntities[i]); child != 0; child = hierarchy.NextSibling(child) {
			childIndex, _ := child.Index()
			node := &r.scopeNodes[childIndex]
			if node.owner == c && r.world.IsAlive(child) {
				r.despawnEntities = append(r.despawnEntities, child)
			}
		}
	}
	r.scopeRetention[2].Record(len(r.despawnEntities))
	for i := len(r.despawnEntities) - 1; i >= 0; i-- {
		entity := r.despawnEntities[i]
		if r.world.IsAlive(entity) {
			r.releaseContent(entity)
			r.world.Despawn(entity)
		}
	}
	if !c.entitiesDirty {
		c.entitiesDirty = true
		r.dirtyEntities = append(r.dirtyEntities, c)
	}
	c.dirtyDrawOrder()
}

func (r *Runtime) reparentPrivate(command structuralCommand) error {
	if !command.context.Alive() || !r.world.IsAlive(command.entity) || !r.world.IsAlive(command.parent) {
		return nil
	}
	return r.world.Insert(command.entity, scene.Parent{Entity: command.parent})
}

// Procedural visuals with their own paint order keep it across module changes.
type explicitPainterOrder struct{}

func (r *Runtime) syncDrawOrder() error {
	// The inherited group fixes module placement. Local edits only renumber
	// that module and never rewrite later modules or parked scenes.
	for _, s := range r.scenes {
		for i := range s.modules {
			c := &s.modules[i]
			if !c.live || !c.orderDirty {
				continue
			}
			for index, entity := range c.entities {
				if r.world.Has[explicitPainterOrder](entity) {
					continue
				}
				var err error
				if c.ui {
					err = setPainterOrder(r.world, entity, scene.UIStackIndex(index+1))
				} else {
					err = setPainterOrder(r.world, entity, scene.RenderOrder2D(index+1))
				}
				if err != nil {
					return err
				}
			}
			c.orderDirty = false
		}
	}
	return nil
}

func setPainterOrder[T comparable](world *ecs.World, entity ecs.Entity, order T) error {
	if current, ok := world.Get[T](entity); ok && current == order {
		return nil
	}
	return world.Insert(entity, order)
}
