package module

import (
	"errors"
	"io/fs"
	"maps"
	"reflect"
	"slices"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/physics"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

type Options struct {
	Source            fs.FS
	Resources         project.ResourceFeature
	Host              *Host
	Wake              func()
	CommandCapacity   int // Also bounds pending switches and their result pairs.
	OutputCapacity    int
	TextCacheCapacity int
	StartupBatches    int
	StartupEvents     int
	TimeoutTicks      uint64
	EventCapacity     int // Application events per batch, excluding engine switch results.
	RequestCapacity   int
	// PayloadCapacity is the initial capacity per payload type and bank.
	// Zero selects min(8, EventCapacity). Storage grows on demand.
	PayloadCapacity int
}

// Runtime is single-threaded. The compiled project and registry stay immutable throughout its lifetime.
type Runtime struct {
	registry    Registry
	slotBuffers map[project.ValueType]*slotBuffer
	world       *ecs.World
	*dispatchState
	fonts            map[[32]byte]*fontResource
	outputs          *scene.RenderOutputPool
	inputStore       *store[Input]
	stateOps         *stateOperations
	contentResources map[project.ModID]*privateResources
	compiled         *project.CompiledProject
	typedStores      map[reflect.Type]valueStore
	transforms       *transformSpawners
	preparedContent  *preparedSceneContent
	content          contentSupport
	usedStores       [4][]valueStore
	usedSlots        [4][]*slotBuffer
	scenes           []*Scene
	manager          SceneManager
	structuralChanges
	prepareWorkspace dispatchState
	foreground       dispatchState
	options          Options
	sceneScopes
	nextDelivery uint64
	nextIdentity uint64
	collisions2D ecs.MessageReader[physics.CollisionMessage2D]
	collisions3D ecs.MessageReader[physics.CollisionMessage3D]
	nextRequest  RequestID
	closed       bool
}

type Scene struct {
	binding              *Ports
	inputs               receivers[Input]
	uploads              graphics.UploadQueue
	runtime              *Runtime
	compiled             *project.CompiledScene
	instances            map[string]int
	startup              SceneStartup
	modules              []Context
	entities             []ecs.Entity
	context              Context
	layer                scene.SceneLayer
	uiRoot, worldRoot    ecs.Entity
	rendered             bool
	foreground           bool
	state                SceneState
	disposeQueued        bool
	hasEnter, hasResume  bool
	hasLeave, hasManaged bool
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
	r := &Runtime{world: world, compiled: compiled, options: options, content: content,
		typedStores: make(map[reflect.Type]valueStore), commands: make([]structuralCommand, 0, options.CommandCapacity)}
	r.slotBuffers = make(map[project.ValueType]*slotBuffer)
	r.pendingEntities = make(map[ecs.Entity]pendingEntity, options.CommandCapacity)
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
	r.dispatchState = &r.foreground
	r.foreground.init(options.EventCapacity)
	world.Commands().Reserve(options.CommandCapacity)
	return r, nil
}

// Host entry points cannot advance the foreground inside another callback or
// while scene startup owns the runtime's dispatch and command buffers.
func (r *Runtime) checkStep() error {
	if r.closed {
		return ErrDisposed
	}
	if r.busy || r.loading || r.preparing != nil || r.manager.switching {
		return ErrBusy
	}
	return nil
}

// Update visits only instances with an Update hook, using fixed-tick time.
func (r *Runtime) Update(delta float32) error {
	if err := r.checkStep(); err != nil {
		return err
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
	if err := r.checkStep(); err != nil {
		return err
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

func (r *Runtime) NeedsTick() bool {
	if r.Queued() > 0 || r.Pending() > 0 || len(r.changes) > 0 || len(r.manager.switches) > 0 {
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
	for c.inputs != nil {
		c.inputs = c.inputs.disconnect()
	}
	c.live = false
	r.scopeDirty = true
	r.orderDirty = true
	r.disposedDirty = true
	if c.definition != nil {
		for _, mount := range c.definition.Mounts {
			if int(mount.Slot) < len(c.slots) {
				if visual, ok := r.world.Get[scene.RenderOutput2D](c.slots[mount.Slot].entity); ok {
					err = joinError(err, visual.Handle.Release())
				}
			}
		}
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
	c.elements = nil
	c.nodeBundle, c.nodePrepared = ecs.PreparedBundle{}, false
	if c.content != nil {
		c.content.state, c.content.input = nil, nil
		c.content = nil
	}
	return err
}

func (r *Runtime) disposeScene(s *Scene) error {
	var err error
	if s.foreground {
		err = r.manager.leave(s, false)
		s.foreground = false
		// Explicit disposal is already inside the structural command loop.
		// Publish Exit snapshots before tearing down receivers, without
		// recursively committing the commands they enqueue.
		if err == nil {
			err = r.flushStates()
		} else {
			r.clearChanges()
		}
	}
	err = joinError(err, r.flushPrivateCommands())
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
	s.entities, s.binding, s.inputs = nil, nil, nil
	s.uploads.Reset()
	s.state = SceneDisposed
	if p := r.manager.preload; p != nil && p.scene == s {
		p.Discard()
	}
	s.rendered = false
	r.scopeDirty = true
	if r.manager.active == s {
		r.discardActivation()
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
	if err := r.checkStep(); err != nil {
		return err
	}
	// Exit has the same live context as an explicit scene disposal. Do not
	// commit any queued transitions while draining the foreground.
	r.manager.switching = true
	r.manager.switches = nil
	if r.manager.preload != nil {
		r.manager.preload.Discard()
	}
	var err error
	if r.manager.active != nil {
		err = r.manager.active.Dispose()
	}
	r.closed = true
	r.manager.switching = false
	for len(r.scenes) > 0 {
		err = joinError(err, r.disposeScene(r.scenes[len(r.scenes)-1]))
	}
	r.pruneDisposed()
	r.clearDispatch()
	if scope, _ := r.world.QueryScopeKey(); scope == &r.runningScope || scope == &r.renderScope {
		r.world.SetQueryScope(nil)
	}
	r.runningScope.Reset(nil)
	r.renderScope.Reset(nil)
	r.sceneScopes = sceneScopes{}
	r.despawnEntities = nil
	return err
}
