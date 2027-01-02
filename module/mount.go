package module

import (
	"errors"
	"slices"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/startup"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

func (r *Runtime) initContext(c *Context, s *Scene, index int, mod *project.CompiledMod, enabled bool) {
	r.nextIdentity++
	if r.nextIdentity == 0 {
		panic("module: instance identity exhausted")
	}
	*c = Context{index: index, runtime: r, scene: s, definition: mod, identity: r.nextIdentity, live: true, enabled: enabled, orderDirty: mod != nil && mod.Space != project.CoordinateSpaceNone}
}

// mount runs inside the manager's isolated preparation batch. Only activation
// makes a fully prepared scene visible and eligible for updates.
func (r *Runtime) mount(p *project.CompiledScene) (*Scene, error) {
	id := p.ID
	s := &Scene{runtime: r, compiled: p, modules: make([]Context, len(p.Instances)), instances: make(map[string]int, len(p.Instances)), state: SceneLoading}
	r.preparing = s
	s.layer = scene.SceneLayer{ID: r.nextIdentity + 1, Order: r.nextIdentity + 1}
	r.scopeDirty = true
	r.loading = true
	// prepareScene releases the isolated queues and payload buffers on return.
	fail := func(err error) (*Scene, error) {
		r.loading = false
		cleanup := r.disposeScene(s)
		r.pruneDisposed()
		r.commands = slices.DeleteFunc(r.commands, func(command structuralCommand) bool {
			return command.scene == s || command.context != nil && command.context.scene == s
		})
		for entity, node := range r.pendingEntities {
			if node.owner.scene == s {
				delete(r.pendingEntities, entity)
			}
		}
		return nil, wrapErrors(err, cleanup)
	}
	r.initContext(&s.context, s, -1, nil, true)
	r.scenes = append(r.scenes, s)
	s.uiRoot = r.spawnTransform(p.Transform, true, 0, 0, true)
	s.worldRoot = r.spawnTransform(p.Transform, false, 0, 0, true)
	_ = r.world.Insert(s.uiRoot, s.layer)
	_ = r.world.Insert(s.worldRoot, s.layer)
	for i := range p.Instances {
		instance := &p.Instances[i]
		if int(instance.Mod) >= len(r.compiled.Mods) || instance.Parent >= int32(i) || instance.Parent < -1 ||
			instance.PlacementParent >= int32(i) || instance.PlacementParent < -1 {
			return fail(ErrInvalid)
		}
		c := &s.modules[i]
		r.initContext(c, s, i, &r.compiled.Mods[instance.Mod], instance.Enabled)
		c.name, c.end = instance.ID, i+1
		if err := r.mountInstance(c, instance); err != nil {
			return fail(errutil.Wrap(string(c.definition.ID)+": ", err))
		}
		s.instances[instance.ID] = i
	}
	for i := len(s.modules) - 1; i >= 0; i-- {
		if parent := p.Instances[i].Parent; parent >= 0 {
			s.modules[parent].end = max(s.modules[parent].end, s.modules[i].end)
		}
	}
	r.orderDirty = true
	r.SyncScopes()
	// All instances exist before Install so startup messages can address any module.
	for i := -1; i < len(s.modules); i++ {
		c := &s.context
		install := r.registry.scenes[id]
		if i == -1 && p.Behavior != "" && install == nil {
			return fail(errors.New(string(id) + ": behavior " + p.Behavior + " has no registration"))
		}
		if i >= 0 {
			c = &s.modules[i]
			install = r.registry.mods[c.definition.ID]
			if c.definition.Behavior != "" && install == nil {
				return fail(errors.New(string(c.definition.ID) + ": behavior " + c.definition.Behavior + " has no registration"))
			}
			if c.root != 0 {
				if err := r.installContent(c); err != nil {
					return fail(err)
				}
			}
			startup.Mark("module resources")
		}
		c.installing = true
		if install != nil {
			if err := install(c); err != nil {
				c.installing = false
				return fail(errutil.Wrap(c.name+" install: ", err))
			}
		}
		c.installing = false
		if i >= 0 {
			startup.Mark("module install")
		}
		s.hasEnter = s.hasEnter || c.enter != nil
		s.hasResume = s.hasResume || c.resume != nil
		s.hasLeave = s.hasLeave || c.exit != nil || c.suspend != nil
	}
	if err := s.connectPorts(); err != nil {
		return fail(err)
	}
	r.loading = false
	r.scopeDirty = true
	if err := r.flushStructural(); err != nil {
		return fail(err)
	}
	if !s.Alive() {
		return nil, ErrDisposed
	}
	return s, nil
}

func (r *Runtime) mountInstance(c *Context, instance *project.CompiledModInstance) error {
	definition, s := c.definition, c.scene
	if err := r.acquireResources(c); err != nil {
		return err
	}
	if definition.Space == project.CoordinateSpaceNone {
		if len(definition.Mounts) != 0 || len(definition.Elements) != 0 {
			return ErrInvalid
		}
		return r.mountSlots(c, instance)
	}
	c.ui = definition.Space != project.CoordinateSpaceWorld
	c.visible = instance.Visible
	parent := s.worldRoot
	if c.ui {
		parent = s.uiRoot
	}
	if instance.PlacementParent >= 0 {
		parent = s.modules[instance.PlacementParent].placement
	}
	// Child placement inherits placement, never its parent's local content.
	c.placement = r.spawnTransform(instance.Placement, c.ui, parent, c.index+1, instance.Visible)
	var err error
	c.root, err = r.spawnContent(c, definition.Transform, definition.Components, c.placement, 0, c.ui, c.visible)
	if err != nil {
		return errutil.Wrap("content: ", err)
	}
	privateCount := len(definition.Elements) + len(definition.Mounts)
	c.entities = make([]ecs.Entity, 1, 1+privateCount)
	c.entities[0] = c.root
	if privateCount > 0 {
		c.elements = make(map[string]ecs.Entity, privateCount)
	}
	_ = r.world.Insert(c.root, entityOwner{context: c})
	_ = r.world.Insert(c.root, scene.PainterGroup2D(c.identity))
	if err := r.mountSlots(c, instance); err != nil {
		return err
	}
	elementBase := len(c.entities)
	for j := range definition.Elements {
		element := &definition.Elements[j]
		ui := element.Space == project.CoordinateSpaceUI
		if ui != c.ui {
			installAlternateTransform(r.world, c.root, definition.Transform, ui)
			installAlternateTransform(r.world, c.placement, instance.Placement, ui)
			installAlternateTransform(r.world, s.uiRoot, s.compiled.Transform, false)
			installAlternateTransform(r.world, s.worldRoot, s.compiled.Transform, true)
		}
		parent := c.root
		if element.Parent >= 0 {
			if int(element.Parent) >= j {
				return ErrInvalid
			}
			parent = c.entities[elementBase+int(element.Parent)]
		}
		entity, err := r.spawnContent(c, element.Transform, element.Components, parent, j+elementBase, ui, c.visible && element.Visible)
		if err != nil {
			return errutil.Wrap("element "+element.ID+": ", err)
		}
		_ = r.world.Insert(entity, entityOwner{context: c})
		_ = r.world.Insert(entity, scene.Name{Value: element.ID})
		c.elements[element.ID] = entity
		c.entities = append(c.entities, entity)
	}
	return nil
}

func (r *Runtime) mountSlots(c *Context, instance *project.CompiledModInstance) error {
	definition := c.definition
	c.slots = make([]slotState, len(definition.Slots))
	if len(instance.Slots) != len(c.slots) {
		return ErrInvalid
	}
	mount := 0
	for j := range definition.Slots {
		slot := &definition.Slots[j]
		if instance.Slots[j].Type != slot.Type {
			return ErrType
		}
		c.slots[j] = slotState{value: instance.Slots[j].Clone(), revision: 1}
		if slot.Type != project.VisualValue {
			continue
		}
		if mount >= len(definition.Mounts) || definition.Mounts[mount].Slot != uint32(j) {
			return ErrInvalid
		}
		entity := r.spawnTransform(definition.Mounts[mount].Placement, c.ui, c.root, mount+1, instance.Visible)
		mount++
		_ = r.world.Insert(entity, entityOwner{context: c})
		c.entities = append(c.entities, entity)
		c.slots[j].entity = entity
		c.elements[slot.Name] = entity
		// Reserve the component so lease replacement never changes archetypes.
		if err := r.world.Insert(entity, scene.RenderOutput2D{}); err != nil {
			return err
		}
		_ = r.world.Insert(entity, scene.Activity{Active: c.enabled})
	}
	if mount != len(definition.Mounts) {
		return ErrInvalid
	}
	return nil
}
