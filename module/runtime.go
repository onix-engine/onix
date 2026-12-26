package module

import (
	"errors"
	"io/fs"
	"maps"
	"reflect"
	"slices"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/internal/startup"
	"github.com/onix-engine/onix/physics"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

type Options struct {
	Source            fs.FS
	Resources         project.ResourceFeature
	Host              *Host
	Wake              func()
	CommandCapacity   int
	OutputCapacity    int
	TextCacheCapacity int
	StartupBatches    int
	StartupEvents     int
	TimeoutTicks      uint64
	EventCapacity     int
	RequestCapacity   int
	// PayloadCapacity is the initial capacity per payload type and bank.
	// Zero selects min(8, EventCapacity); storage grows on demand while
	// EventCapacity continues to bound the total event queue.
	PayloadCapacity int
}

// Runtime is single-threaded. The compiled project and registry stay immutable throughout its lifetime.
type Runtime struct {
	registry            Registry
	inputStore          *store[Input]
	contentResources    map[project.ModID]*privateResources
	compiled            *project.CompiledProject
	typedStores         map[reflect.Type]valueStore
	transforms          *transformSpawners
	world               *ecs.World
	privateSpawns       map[ecs.Entity]privateSpawn
	outputs             *scene.RenderOutputPool
	preparation         *preparation
	fonts               map[[32]byte]*fontResource
	slotBuffers         map[project.ValueType]*slotBuffer
	preparedContent     *preparedSceneContent
	content             contentSupport
	prepareWorkspace    preparation
	usedSlots           [4][]*slotBuffer
	usedStores          [4][]valueStore
	queues              [2][]envelope
	dirtyEntities       []*Context
	despawnEntities     []ecs.Entity
	scopeNodes          []sceneScopeNode
	commands            []structuralCommand
	renderEntities      []ecs.Entity
	runningFrameUpdates []*Context
	runningUpdates      []*Context
	scenes              []*Scene
	freePending         []int
	runningEntities     []ecs.Entity
	pending             []pendingRequest
	manager             SceneManager
	options             Options
	renderScope         ecs.QueryScope
	runningScope        ecs.QueryScope
	scopeRetention      [4]reuse.Retention
	tick                uint64
	scopeHierarchy      uint64
	nextIdentity        uint64
	pendingFirst        int
	scopeEntities       uint64
	collisions2D        ecs.MessageReader[physics.CollisionMessage2D]
	collisions3D        ecs.MessageReader[physics.CollisionMessage3D]
	scopeOwners         uint64
	nextDelivery        uint64
	nextRequest         RequestID
	privateCommands     int
	pendingLast         int
	queryDepth          int
	renderDistinct      bool
	closed              bool
	busy                bool
	loading             bool
	orderDirty          bool
	disposedDirty       bool
	write               uint8
	scopeDirty          bool
	renderBackground    bool
}

type Scene struct {
	uploads             graphics.UploadQueue
	runtime             *Runtime
	compiled            *project.CompiledScene
	instances           map[string]int
	startup             SceneStartup
	modules             []Context
	entities            []ecs.Entity
	context             Context
	layer               scene.SceneLayer
	uiRoot, worldRoot   ecs.Entity
	rendered            bool
	foreground          bool
	state               SceneState
	disposeQueued       bool
	hasEnter, hasResume bool
}

// New creates a runtime with statically selected content capabilities.
func New[P ContentProfile](world *ecs.World, compiled *project.CompiledProject, registry Registry, options Options) (*Runtime, error) {
	var profile P
	return newRuntime(world, compiled, registry, options, profile.contentSupport())
}

func newRuntime(world *ecs.World, compiled *project.CompiledProject, registry Registry, options Options, content contentSupport) (*Runtime, error) {
	if world == nil || compiled == nil || int(compiled.Entry) >= len(compiled.Scenes) {
		return nil, ErrInvalid
	}
	if options.EventCapacity == 0 {
		options.EventCapacity = 256
	}
	if options.PayloadCapacity == 0 {
		options.PayloadCapacity = min(8, options.EventCapacity)
	}
	if options.RequestCapacity == 0 {
		options.RequestCapacity = 128
	}
	if options.CommandCapacity == 0 {
		options.CommandCapacity = 128
	}
	if options.TimeoutTicks == 0 {
		options.TimeoutTicks = 120
	}
	if options.OutputCapacity == 0 {
		options.OutputCapacity = 512
	}
	if options.TextCacheCapacity == 0 {
		options.TextCacheCapacity = 128
	}
	if options.StartupBatches == 0 {
		options.StartupBatches = 32
	}
	if options.StartupEvents == 0 {
		options.StartupEvents = 4096
	}
	if options.EventCapacity < 1 || options.PayloadCapacity < 1 || options.PayloadCapacity > options.EventCapacity || options.RequestCapacity < 1 || options.CommandCapacity < 1 || options.OutputCapacity < 1 || options.TextCacheCapacity < 1 || options.StartupBatches < 1 || options.StartupEvents < 1 {
		return nil, ErrInvalid
	}
	if content.registerText != nil {
		content.registerText(world)
	}
	r := &Runtime{world: world, compiled: compiled, options: options, content: content, pendingFirst: -1, pendingLast: -1,
		typedStores: make(map[reflect.Type]valueStore), commands: make([]structuralCommand, 0, options.CommandCapacity)}
	r.slotBuffers = make(map[project.ValueType]*slotBuffer)
	r.privateSpawns = make(map[ecs.Entity]privateSpawn, options.CommandCapacity)
	r.dirtyEntities = make([]*Context, 0, options.CommandCapacity)
	r.contentResources = make(map[project.ModID]*privateResources)
	r.manager.runtime = r
	// Registration can subsequently be edited without mutating this runtime.
	r.registry = Registry{
		mods:   make(map[project.ModID]installer, len(registry.mods)),
		scenes: make(map[project.SceneID]installer, len(registry.scenes)),
		values: maps.Clone(registry.values),
	}
	maps.Copy(r.registry.mods, registry.mods)
	maps.Copy(r.registry.scenes, registry.scenes)
	for i := range 2 {
		r.queues[i] = make([]envelope, 0, options.EventCapacity)
	}
	r.inputStore = &store[Input]{values: [4][]Input{make([]Input, 1), nil}}
	world.Commands().Reserve(options.CommandCapacity)
	return r, nil
}

// Each registered type appears at most once per bank. Reserve on registration
// so enqueue needs no allocation for bookkeeping, even on its first use.
func reserveUsedBuffers[T any](buffers *[4][]T, count int) {
	for i := range buffers {
		buffers[i] = slices.Grow(buffers[i], count-len(buffers[i]))
	}
}

// Foreground and scene preparation use separate payload banks.
func (r *Runtime) buffer() uint8 {
	if r.preparation != nil {
		return r.write + 2
	}
	return r.write
}

func (r *Runtime) resetBuffer(buffer uint8) {
	for _, storage := range r.usedStores[buffer] {
		storage.reset(buffer)
	}
	clear(r.usedStores[buffer])
	r.usedStores[buffer] = r.usedStores[buffer][:0]
	for _, slots := range r.usedSlots[buffer] {
		slots.reset(buffer)
	}
	clear(r.usedSlots[buffer])
	r.usedSlots[buffer] = r.usedSlots[buffer][:0]
}

func (r *Runtime) initContext(c *Context, s *Scene, mod *project.CompiledMod, enabled bool) {
	r.nextIdentity++
	if r.nextIdentity == 0 {
		panic("module: instance identity exhausted")
	}
	*c = Context{runtime: r, scene: s, definition: mod, identity: r.nextIdentity, live: true, enabled: enabled, orderDirty: mod != nil}
}

// mount runs inside the manager's isolated preparation batch. Only activation
// makes a fully prepared scene visible and eligible for updates.
func (r *Runtime) mount(p *project.CompiledScene) (*Scene, error) {
	id := p.ID
	s := &Scene{runtime: r, compiled: p, modules: make([]Context, len(p.Instances)), instances: make(map[string]int, len(p.Instances)), state: SceneLoading}
	r.preparation.scene = s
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
		return nil, wrapErrors(err, cleanup)
	}
	r.initContext(&s.context, s, nil, true)
	r.scenes = append(r.scenes, s)
	s.uiRoot = r.spawnTransform(p.Transform, true, 0, 0, true)
	s.worldRoot = r.spawnTransform(p.Transform, false, 0, 0, true)
	_ = r.world.Insert(s.uiRoot, s.layer)
	_ = r.world.Insert(s.worldRoot, s.layer)
	for i, instance := range p.Instances {
		if int(instance.Mod) >= len(r.compiled.Mods) || instance.Parent >= int32(i) || instance.Parent < -1 {
			return fail(ErrInvalid)
		}
		definition := &r.compiled.Mods[instance.Mod]
		c := &s.modules[i]
		r.initContext(c, s, definition, instance.Enabled)
		c.name = instance.ID
		c.index = i
		c.end = i + 1
		c.ui = definition.Space != project.CoordinateSpaceWorld
		c.visible = instance.Visible
		parent := s.worldRoot
		if c.ui {
			parent = s.uiRoot
		}
		if instance.Parent >= 0 {
			parent = s.modules[instance.Parent].placement
		}
		// Child placement inherits placement, never its parent's local content.
		c.placement = r.spawnTransform(instance.Placement, c.ui, parent, i+1, instance.Visible)
		var err error
		c.root, err = r.spawnContent(c, definition.Transform, definition.Components, c.placement, 0, c.ui, c.visible)
		if err != nil {
			return fail(errutil.Wrap(string(definition.ID)+": content: ", err))
		}
		c.entities = append(c.entities, c.root)
		_ = r.world.Insert(c.root, entityOwner{context: c})
		_ = r.world.Insert(c.root, scene.PainterGroup2D(c.identity))
		c.slots = make([]slotState, len(definition.Slots))
		if len(instance.Slots) != len(c.slots) {
			return fail(ErrInvalid)
		}
		for j, slot := range definition.Slots {
			entity := r.spawnTransform(slot.Placement, c.ui, c.root, j+1, instance.Visible)
			_ = r.world.Insert(entity, entityOwner{context: c})
			c.entities = append(c.entities, entity)
			c.slots[j] = slotState{value: instance.Slots[j].Clone(), revision: 1, entity: entity}
			if err := initVisualSlot(r.world, &c.slots[j]); err != nil {
				return fail(err)
			}
			_ = r.world.Insert(entity, scene.Activity{Active: c.enabled})
		}
		c.elements = make(map[string]ecs.Entity, len(definition.Elements)+len(definition.Slots))
		for j, slot := range definition.Slots {
			c.elements[slot.Name] = c.slots[j].entity
		}
		elementBase := len(c.entities)
		for j := range definition.Elements {
			element := &definition.Elements[j]
			ui := element.Space == project.CoordinateSpaceUI
			if ui != c.ui {
				installAlternateTransform(r.world, c.root, definition.Transform, ui)
				installAlternateTransform(r.world, c.placement, instance.Placement, ui)
				installAlternateTransform(r.world, s.uiRoot, p.Transform, false)
				installAlternateTransform(r.world, s.worldRoot, p.Transform, true)
			}
			parent := c.root
			if element.Parent >= 0 {
				if int(element.Parent) >= j {
					return fail(ErrInvalid)
				}
				parent = c.entities[elementBase+int(element.Parent)]
			}
			entity, err := r.spawnContent(c, element.Transform, element.Components, parent, j+len(c.slots)+1, ui, c.visible && element.Visible)
			if err != nil {
				return fail(errutil.Wrap(string(definition.ID)+" element "+element.ID+": ", err))
			}
			_ = r.world.Insert(entity, entityOwner{context: c})
			_ = r.world.Insert(entity, scene.Name{Value: element.ID})
			c.elements[element.ID] = entity
			c.entities = append(c.entities, entity)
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
			if err := r.installContent(c); err != nil {
				return fail(err)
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

func (r *Runtime) hasQueueSpace() bool {
	return !r.closed && len(r.queues[r.write]) < r.options.EventCapacity
}

// Dispatch freezes exactly one batch per logic tick. Replies/actions emitted by
// callbacks are in the other buffer and cannot recurse into this batch.
func (r *Runtime) Dispatch() error {
	if r.closed {
		return ErrDisposed
	}
	if r.busy {
		return ErrBusy
	}
	r.busy = true
	r.tick++
	read := r.write
	buffer := r.buffer()
	r.write ^= 1
	var result error
	for _, e := range r.queues[read] {
		if e.kind == slotChangeEvent {
			e.observer.queued = false
			if e.source.running() {
				result = joinError(result, e.observer.handler(e.source))
			}
			continue
		}
		if e.kind == slotEvent {
			if !e.target.running() {
				continue
			}
			err := ErrReadOnly
			if e.target.definition.Slots[e.slotIndex].Writable {
				slot := Slot{context: e.target, index: e.slotIndex}
				err = slot.Set(e.slotBuffer.values[e.buffer][e.value])
			}
			result = joinError(result, err)
			continue
		}
		if e.kind == replyEvent {
			p := r.lookupPending(e.pending, e.id)
			if p == nil || p.failure != nil || !p.source.running() {
				continue
			}
			var failure error
			if p.revision.stale() {
				failure = ErrStaleRevision
			}
			r.releasePending(e.pending)
			result = joinError(result, e.deliver(failure))
			continue
		}
		if !e.source.acceptsEvent(e.kind) {
			continue
		}
		if e.kind == requestEvent {
			p := r.lookupPending(e.pending, e.id)
			if p == nil || p.failure != nil || r.tick >= p.deadline || p.target != e.target {
				continue
			}
		}
		if e.target.acceptsEvent(e.kind) {
			result = joinError(result, e.deliver(nil))
		}
	}
	clear(r.queues[read])
	r.queues[read] = r.queues[read][:0]
	r.resetBuffer(buffer)
	// The intrusive list preserves request issuance order without scanning free slots.
	for index := r.pendingFirst; index >= 0; {
		p := &r.pending[index]
		next := p.next
		if !p.source.Alive() {
			r.releasePending(index)
		} else {
			if p.failure == nil && !p.replied && r.tick >= p.deadline {
				p.failure = ErrTimeout
				p.failureTick = r.tick
			}
			if p.failure != nil && p.failureTick <= r.tick {
				e := envelope{kind: replyEvent, source: p.target, target: p.source, topic: p.topic, id: p.id, store: p.response}
				failure := p.failure
				r.releasePending(index)
				result = joinError(result, e.deliver(failure))
			}
		}
		index = next
	}
	r.busy = false
	return joinError(result, r.flushStructural())
}

// Update visits only instances with an Update hook, using fixed-tick time.
func (r *Runtime) Update(delta float32) error {
	if r.closed {
		return ErrDisposed
	}
	if r.busy {
		return ErrBusy
	}
	r.busy = true
	var result error
	for _, c := range r.runningUpdates {
		if c.Active() {
			result = joinError(result, c.update(Tick{r.tick, delta}))
		}
	}
	r.busy = false
	return joinError(result, r.flushStructural())
}

// UpdateFrame runs UI/application hooks once per awake frame, independently of
// fixed-tick accumulation. Callers must dispatch pending events first.
func (r *Runtime) UpdateFrame(delta float32) error {
	if r.closed {
		return ErrDisposed
	}
	if r.busy {
		return ErrBusy
	}
	r.busy = true
	var result error
	for _, c := range r.runningFrameUpdates {
		if c.Active() {
			result = joinError(result, c.frameUpdate(Tick{r.tick, delta}))
		}
	}
	r.busy = false
	return joinError(result, r.flushStructural())
}

func (r *Runtime) lookupPending(index int, id RequestID) *pendingRequest {
	if index < 0 || index >= len(r.pending) || r.pending[index].id != id || id == 0 {
		return nil
	}
	return &r.pending[index]
}

func (r *Runtime) Cancel(id RequestID) error {
	return r.cancel(id, nil)
}

func (r *Runtime) cancel(id RequestID, source *Context) error {
	if id == 0 || len(r.pending) == 0 {
		return ErrCanceled
	}
	p := r.lookupPending(int(id%RequestID(len(r.pending))), id)
	if p == nil {
		return ErrCanceled
	}
	if source != nil && p.source != source {
		return ErrOwnership
	}
	if p.failure != nil {
		return ErrCanceled
	}
	p.failure = ErrCanceled
	p.failureTick = r.tick + 1
	if r.options.Wake != nil {
		r.options.Wake()
	}
	return nil
}

func (r *Runtime) releasePending(index int) {
	p := &r.pending[index]
	if p.previous >= 0 {
		r.pending[p.previous].next = p.next
	} else {
		r.pendingFirst = p.next
	}
	if p.next >= 0 {
		r.pending[p.next].previous = p.previous
	} else {
		r.pendingLast = p.previous
	}
	*p = pendingRequest{}
	r.freePending = append(r.freePending, index)
}

func (r *Runtime) Pending() int { return len(r.pending) - len(r.freePending) }
func (r *Runtime) Queued() int  { return len(r.queues[r.write]) }
func (r *Runtime) NeedsTick() bool {
	if r.Queued() > 0 || r.Pending() > 0 || len(r.manager.switches) > 0 {
		return true
	}
	for _, c := range r.runningUpdates {
		if c.scene.state == SceneActive {
			return true
		}
	}
	return false
}
func (s *Scene) ID() project.SceneID { return s.compiled.ID }
func (s *Scene) Generation() uint64  { return s.context.identity }
func (s *Scene) Alive() bool         { return s != nil && s.context.Alive() }

// Emitter sends messages to a scene from the application orchestrator.
// A module never receives this Scene object through Context.
func (s *Scene) Emitter[T any](name string) (Emitter[T], error) {
	if s == nil {
		return Emitter[T]{}, ErrInvalid
	}
	return s.context.BindEmitter[T](name)
}

func joinError(a, b error) error {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return wrapErrors(a, b)
}

// Keep the nil checks inline without expanding errors.Join at every hook.
//
//go:noinline
func wrapErrors(a, b error) error { return errors.Join(a, b) }

type structuralCommand struct {
	context *Context
	scene   *Scene
	entity  ecs.Entity
	parent  ecs.Entity
}

type privateSpawn struct {
	owner  *Context
	parent ecs.Entity
}

func (r *Runtime) privateParent(entity ecs.Entity) ecs.Entity {
	for i := len(r.commands) - 1; i >= 0; i-- {
		if command := r.commands[i]; command.entity == entity && command.parent != 0 {
			return command.parent
		}
	}
	if spawn, ok := r.privateSpawns[entity]; ok {
		return spawn.parent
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
	return nil
}

func (s *Scene) Dispose() error {
	if s == nil || !s.context.live || s.context.disposing || s.disposeQueued || s.runtime.closed {
		return nil
	}
	if !s.runtime.commandSpace() {
		return ErrCommandFull
	}
	s.disposeQueued = true
	return s.runtime.command(structuralCommand{scene: s})
}

func (r *Runtime) flushStructural() error {
	var result error
	if err := r.world.FlushCommands(); err != nil {
		result = err
	}
	r.privateCommands = 0
	clear(r.privateSpawns)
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
	if r.preparation == nil && !r.loading && !r.manager.switching {
		result = joinError(result, r.manager.flush())
	}
	r.SyncScopes()
	return result
}

func (r *Runtime) commandSpace() bool {
	return len(r.commands)+r.privateCommands < r.options.CommandCapacity
}
func (r *Runtime) claimPrivateCommand() error {
	if !r.commandSpace() {
		return ErrCommandFull
	}
	r.privateCommands++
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
	if err := r.world.Insert(command.entity, scene.Parent{Entity: command.parent}); err != nil {
		return err
	}
	return nil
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

func (r *Runtime) disposeContext(c *Context) error {
	if c == nil || !c.live || c.disposing {
		return nil
	}
	c.disposing = true
	var err error
	if c.destroy != nil {
		err = c.destroy()
	}
	managed := c.managed
	c.managed = nil
	for _, player := range managed {
		err = joinError(err, player.Close())
	}
	c.live = false
	r.scopeDirty = true
	r.orderDirty = true
	r.disposedDirty = true
	for i := range c.slots {
		err = joinError(err, c.slots[i].output.Release())
	}
	for i := len(c.ownedEntities) - 1; i >= 0; i-- {
		entity := c.ownedEntities[i]
		if r.world.IsAlive(entity) {
			r.releaseContent(entity)
			r.world.Despawn(entity)
		}
	}
	if c.resources != nil {
		c.resources.refs--
		if c.resources.refs == 0 {
			delete(r.contentResources, c.definition.ID)
			err = joinError(err, c.resources.store.Dispose())
		}
		c.resources = nil
	}
	if c.placement != 0 {
		r.world.Despawn(c.placement)
	}
	c.entities = nil
	c.ownedEntities = nil
	c.slots = nil
	c.update = nil
	c.frameUpdate = nil
	c.message = nil
	c.destroy = nil
	c.enter, c.resume, c.exit, c.suspend = nil, nil, nil, nil
	c.elements, c.pausedVisibility = nil, nil
	c.nodeBundle, c.nodePrepared = ecs.PreparedBundle{}, false
	if c.content != nil {
		c.content.state, c.content.input = nil, nil
		c.content = nil
	}
	return err
}

func (r *Runtime) pruneDisposed() {
	if !r.disposedDirty {
		return
	}
	for index := r.pendingFirst; index >= 0; {
		p := &r.pending[index]
		next := p.next
		if !p.source.live {
			r.releasePending(index)
		} else if !p.target.live && !p.replied {
			p.failure = ErrCanceled
			p.failureTick = r.tick + 1
		}
		index = next
	}
	r.disposedDirty = false
}

func (r *Runtime) disposeScene(s *Scene) error {
	var err error
	if s.foreground {
		err = r.manager.leave(s, false)
		s.foreground = false
	}
	err = joinError(err, r.world.FlushCommands())
	r.SyncScopes()
	for i := len(s.modules) - 1; i >= 0; i-- {
		err = joinError(err, r.disposeContext(&s.modules[i]))
	}
	err = joinError(err, r.disposeContext(&s.context))
	// Include procedural descendants created by UI/model libraries, even when
	// they were not individually adopted into a module's private entity list.
	for i := len(s.entities) - 1; i >= 0; i-- {
		e := s.entities[i]
		if r.world.IsAlive(e) {
			r.releaseContent(e)
			r.world.Despawn(e)
		}
	}
	s.entities = nil
	s.uploads.Reset()
	s.state = SceneDisposed
	s.rendered = false
	r.scopeDirty = true
	if r.manager.active == s {
		r.manager.active = nil
	}
	r.world.Despawn(s.uiRoot)
	r.world.Despawn(s.worldRoot)
	r.scenes = slices.DeleteFunc(r.scenes, func(other *Scene) bool { return other == s })
	return err
}

func (r *Runtime) Close() error {
	if r.closed {
		return nil
	}
	if r.busy {
		return ErrBusy
	}
	r.closed = true
	if r.manager.preload != nil {
		r.manager.preload.Discard()
	}
	var err error
	for len(r.scenes) > 0 {
		err = joinError(err, r.disposeScene(r.scenes[len(r.scenes)-1]))
	}
	r.pruneDisposed()
	for i := range 2 {
		clear(r.queues[i])
		r.queues[i] = r.queues[i][:0]
	}
	for buffer := range 4 {
		r.resetBuffer(uint8(buffer))
	}
	if scope, _ := r.world.QueryScopeKey(); scope == &r.runningScope || scope == &r.renderScope {
		r.world.SetQueryScope(nil)
	}
	r.runningScope.Reset(nil)
	r.renderScope.Reset(nil)
	r.runningEntities = nil
	r.renderEntities = nil
	r.scopeNodes = nil
	r.despawnEntities = nil
	return err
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

// Engine input is synchronous through the scene; only its explicit forwarding
// reaches a module. Sends from either callback remain queued for Dispatch.
func (r *Runtime) deliverInput(source *Context, value Input) error {
	boundary := !r.busy
	r.inputStore.values[0][0] = value
	r.busy = true
	err := envelope{kind: engineEvent, source: source, target: &source.scene.context, store: r.inputStore, topic: InputTopic}.deliver(nil)
	r.inputStore.values[0][0] = Input{}
	if boundary {
		r.busy = false
		return joinError(err, r.flushStructural())
	}
	return err
}
