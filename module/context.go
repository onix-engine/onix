package module

import (
	"cmp"
	"errors"
	"io/fs"
	"slices"
	"strconv"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

// Context deliberately exposes neither the global World nor foreign entities.
// One stable context is allocated at mount and reused for every callback.
type Context struct {
	enter         func(SceneStartup) error
	destroy       func() error
	definition    *project.CompiledMod
	update        func(Tick) error
	resume        func(SceneStartup) error
	resources     *privateResources
	elements      map[string]ecs.Entity
	exit          func() error
	content       *Content
	runtime       *Runtime
	frameUpdate   func(Tick) error
	scene         *Scene
	message       func(Message) error
	suspend       func() error
	name          string
	nodeBundle    ecs.PreparedBundle
	entities      []ecs.Entity
	ownedEntities []ecs.Entity
	managed       []ManagedResource
	inputs        inputPort
	slots         []slotState
	placement     ecs.Entity
	root          ecs.Entity
	end           int
	index         int
	delivery      uint64
	identity      uint64
	stateRank     uint32
	enabled       bool
	orderDirty    bool
	entitiesDirty bool
	disposeQueued bool
	disposing     bool
	installing    bool
	live          bool
	visible       bool
	ui            bool
	nodePrepared  bool
}

type entityOwner struct {
	context *Context
}

// Entity is an ownership-bound handle; it cannot be converted into an ECS ID.
type Entity struct {
	owner  *Context
	entity ecs.Entity
}

func (c *Context) dirtyDrawOrder() {
	c.orderDirty = true
	c.runtime.orderDirty = true
}

func (c *Context) Switch(request SceneSwitchRequest) error {
	if !c.Alive() {
		return ErrDisposed
	}
	if c.definition != nil {
		return ErrOwnership
	}
	return c.runtime.manager.enqueue(c.scene, request)
}

func (c *Context) Name() string {
	if c == nil {
		return ""
	}
	return c.name
}

func (c *Context) Generation() uint64 { return c.identity }

// Root returns the content root, or a zero handle for scenes and nonspatial modules.
func (c *Context) Root() Entity {
	if c == nil || !c.live || c.root == 0 {
		return Entity{}
	}
	return Entity{c, c.root}
}

// Element resolves only authored private content inside this module.
func (c *Context) Element(name string) (Entity, error) {
	if !c.Alive() {
		return Entity{}, ErrDisposed
	}
	e := c.elements[name]
	if e == 0 || !c.runtime.world.IsAlive(e) {
		return Entity{}, errors.New("module: private element " + strconv.Quote(name) + " does not exist")
	}
	return Entity{c, e}, nil
}

// Resource returns a typed, privately declared resource installed by a feature.
func (c *Context) Resource[T any](kind, name string) (T, error) {
	if !c.Alive() || c.resources == nil {
		var zero T
		return zero, ErrDisposed
	}
	return c.resources.store.LoadNamedResource[T](kind, name)
}

func (c *Context) Alive() bool  { return c != nil && c.live && !c.disposing && !c.runtime.closed }
func (c *Context) Active() bool { return c.Alive() && c.enabled && c.scene.state == SceneActive }

func (c *Context) running() bool {
	return c.Alive() && c.scene.running()
}
func (s *Scene) running() bool {
	if target := s.runtime.preparing; target != nil {
		return target == s
	}
	return s.state == SceneActive
}
func (c *Context) acceptsEvent(kind eventKind) bool {
	return c.Alive() && c.enabled && (c.scene.running() || kind == switchEvent && c.scene.state == SceneSuspended)
}
func (c *Context) owns(e Entity) bool {
	return e.owner == c && c.ownsEntity(e.entity)
}

func (c *Context) ownsEntity(e ecs.Entity) bool {
	return c != nil && c.live && e != 0 && (c.runtime.pendingEntities[e].owner == c || c.runtime.entityContext(e) == c)
}

// Context and Content use the same permissions. Only value reads may expose
// bookkeeping such as activity. References and query access allow mutation.
type componentAccess uint8

const (
	privateComponent componentAccess = iota
	engineComponent
	parentComponent
	activityComponent
	orderComponent
)

func componentPolicy(t ecs.ComponentType) componentAccess {
	switch t {
	case ecs.Type[scene.Parent]():
		return parentComponent
	case ecs.Type[scene.Activity]():
		return activityComponent
	case ecs.Type[scene.UIStackIndex](), ecs.Type[scene.RenderOrder2D]():
		return orderComponent
	case ecs.Type[entityOwner](), ecs.Type[explicitPainterOrder](), ecs.Type[scene.SceneLayer](),
		ecs.Type[scene.PainterGroup2D](), ecs.Type[scene.SiblingOrder](), ecs.Type[scene.UITargetCamera](),
		ecs.Type[scene.InputHandler2D](), ecs.Type[scene.InputRoute2D](), ecs.Type[scene.RenderOutput2D]():
		return engineComponent
	default:
		return privateComponent
	}
}

func protectedComponent[T any]() bool {
	return componentPolicy(ecs.Type[T]()) != privateComponent
}

func (c *Context) writable[T any](entity ecs.Entity) bool {
	switch componentPolicy(ecs.Type[T]()) {
	case privateComponent:
		return true
	case orderComponent:
		return c.runtime.world.Has[explicitPainterOrder](entity)
	}
	return false
}

func (c *Context) Get[T any](e Entity) (T, bool) {
	var zero T
	if !c.owns(e) {
		return zero, false
	}
	switch componentPolicy(ecs.Type[T]()) {
	case engineComponent:
		return zero, false
	case parentComponent:
		parent, ok := c.runtime.world.Get[scene.Parent](e.entity)
		if !ok || !c.ownsEntity(parent.Entity) {
			return zero, false
		}
		return any(parent).(T), true
	}
	return c.runtime.world.Get[T](e.entity)
}

// Set replaces existing components immediately; archetype changes are commands
// applied after the batch/update traversal. Transform writes affect local content.
func (c *Context) Set[T any](e Entity, value T) error {
	if c != nil && c.disposing {
		return ErrDisposed
	}
	if !c.owns(e) || !c.writable[T](e.entity) {
		return ErrOwnership
	}
	return c.insertPrivate(e.entity, value)
}

func (c *Context) insertPrivate[T any](entity ecs.Entity, value T) error {
	if !c.Alive() {
		return ErrDisposed
	}
	if c.runtime.busy {
		if current := c.runtime.world.GetMut[T](entity); current != nil {
			*current = value
			return nil
		}
		if err := c.runtime.claimPrivateCommands(1); err != nil {
			return err
		}
		c.runtime.world.Commands().Insert(entity, value)
		return nil
	}
	return c.runtime.world.Insert(entity, value)
}

func (c *Context) Remove[T any](e Entity) error {
	if c != nil && c.disposing {
		return ErrDisposed
	}
	if !c.owns(e) || protectedComponent[T]() {
		return ErrOwnership
	}
	if c.runtime.busy {
		if err := c.runtime.claimPrivateCommands(1); err != nil {
			return err
		}
		c.runtime.world.Commands().Remove[T](e.entity)
	} else {
		c.runtime.world.Discard(e.entity, ecs.Type[T]())
	}
	return nil
}

// Each visits this module's private entity list only. Values are read copies;
// returning false stops iteration. Entities spawned during traversal wait until
// the boundary before becoming visible to queries.
func (c *Context) Each[T any](visit func(Entity, T) bool) (err error) {
	if c == nil || !c.live || visit == nil || protectedComponent[T]() {
		return ErrInvalid
	}
	if !c.runtime.busy {
		c.runtime.busy = true
		defer func() { err = c.runtime.finishTraversal() }()
	}
	length := len(c.entities)
	for i := 0; i < length; i++ {
		entity := c.entities[i]
		if value, ok := c.runtime.world.Get[T](entity); ok && !visit(Entity{c, entity}, value) {
			return
		}
	}
	return nil
}

func (c *Context) Spawn(parent Entity) (Entity, error) {
	if !c.Alive() || c.definition == nil {
		return Entity{}, ErrDisposed
	}
	if parent == (Entity{}) {
		parent = c.Root()
	}
	if !c.owns(parent) {
		return Entity{}, ErrOwnership
	}
	var entity ecs.Entity
	if c.runtime.busy {
		if err := c.runtime.claimPrivateCommands(1); err != nil {
			return Entity{}, err
		}
		b := transformBundle(project.ModTransform{Scale: [3]float32{1, 1, 1}}, c.ui, parent.entity, len(c.entities), c.visible, c.enabled, nil)
		b.Put(entityOwner{context: c})
		entity = c.runtime.world.Commands().Spawn(b)
	} else {
		entity = c.runtime.spawnOwnedTransform(c, parent.entity, len(c.entities))
	}
	c.trackSpawn(entity, parent.entity)
	return Entity{c, entity}, nil
}

func (c *Context) trackSpawn(entity, parent ecs.Entity) {
	if c.runtime.busy {
		c.runtime.pendingEntities[entity] = pendingEntity{owner: c, parent: parent}
	}
	c.entities = append(c.entities, entity)
	c.dirtyDrawOrder()
}

func (c *Context) Despawn(e Entity) error {
	if !c.owns(e) || e.entity == c.root || c.runtime.world.Has[scene.RenderOutput2D](e.entity) {
		return ErrOwnership
	}
	return c.runtime.command(structuralCommand{entity: e.entity, context: c})
}

func (c *Context) Reparent(child, parent Entity) error {
	if !c.Alive() {
		return ErrDisposed
	}
	if !c.owns(child) || !c.owns(parent) || child.entity == c.root || child == parent || c.runtime.world.Has[scene.RenderOutput2D](child.entity) {
		return ErrOwnership
	}
	for ancestor := parent.entity; ancestor != 0; ancestor = c.runtime.privateParent(ancestor) {
		if ancestor == child.entity {
			return errors.New("module: cyclic private hierarchy")
		}
	}
	return c.runtime.command(structuralCommand{context: c, entity: child.entity, parent: parent.entity})
}

func (c *Context) Dispose() error {
	if c == nil || !c.live || c.disposing || c.disposeQueued || c.runtime.closed {
		return nil
	}
	if c.definition == nil {
		return c.scene.Dispose()
	}
	if target := c.runtime.preparing; target != nil && target != c.scene {
		return ErrBusy
	}
	if !c.runtime.commandSpace() {
		return ErrCommandFull
	}
	c.disposeQueued = true
	return c.runtime.command(structuralCommand{context: c})
}

// OpenResource accepts a declared private resource name, not an arbitrary path.
// The module chooses its file layout; no resources/ directory is imposed.
func (c *Context) OpenResource(name string) (fs.File, error) {
	if !c.Alive() || c.definition == nil || c.resources == nil {
		return nil, ErrDisposed
	}
	index, ok := slices.BinarySearchFunc(c.definition.Resources, name, func(p project.CompiledModResource, name string) int { return cmp.Compare(p.Name, name) })
	if !ok {
		return nil, errors.New("module: resource " + strconv.Quote(name) + " is not declared")
	}
	return c.resources.store.OpenFile(c.definition.Resources[index].Path)
}

// OpenFile serves inline component paths and other module-private files.
// Resolution uses the same ownership boundary as the project compiler.
func (c *Context) OpenFile(name string) (fs.File, error) {
	if !c.Alive() || c.definition == nil || c.resources == nil {
		return nil, ErrDisposed
	}
	return c.resources.store.OpenFile(name)
}
