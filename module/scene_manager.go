package module

import (
	"context"
	"errors"
	"time"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

type SceneState uint8

const (
	SceneLoading SceneState = iota
	SceneReady
	SceneActive
	SceneSuspended
	SceneDisposed
)

var ErrStartupLimit = errors.New("module: scene startup did not settle within its batch/event budget")

type switchCommand struct {
	source  *Scene
	target  *Scene
	request SceneSwitchRequest
}
type SceneManager struct {
	runtime   *Runtime
	active    *Scene
	preload   *ScenePreloader
	switches  []switchCommand
	nextLayer uint64
	switching bool
}

func (r *Runtime) Manager() *SceneManager { return &r.manager }
func (m *SceneManager) Active() *Scene    { return m.active }
func (s *Scene) State() SceneState {
	if s == nil {
		return SceneDisposed
	}
	return s.state
}

func (m *SceneManager) StartEntry() (*Scene, error) {
	if m.runtime.closed {
		return nil, ErrDisposed
	}
	if m.active != nil || m.runtime.busy || m.runtime.loading || m.switching || m.preload != nil {
		return nil, ErrBusy
	}
	m.switching = true
	defer func() { m.switching = false }()
	entry := &m.runtime.compiled.Scenes[m.runtime.compiled.Entry]
	s, _, err := m.prepareActivation(nil, entry.ID, SceneStartup{})
	if err != nil {
		return nil, err
	}
	return s, m.activate(s, false)
}

// Preload is the synchronous convenience form of BeginPreload and Advance.
// Interactive loaders use BeginPreload to budget main-thread work per frame.
func (m *SceneManager) Preload(request ScenePreloadRequest) (*Scene, error) {
	p, err := m.BeginPreload(request)
	if err != nil {
		return nil, err
	}
	if err := p.cpu.WaitCPU(context.Background()); err != nil {
		p.Discard()
		return nil, err
	}
	for {
		ready, err := p.Advance(time.Hour)
		if err != nil {
			return nil, err
		}
		if ready {
			return p.scene, nil
		}
	}
}

// Activate queues the exact prepared instance. Disposal before the commit
// produces a failed switch instead of silently loading another instance.
func (m *SceneManager) Activate(target *Scene, options SceneActivationOptions) error {
	if m.runtime.closed {
		return ErrDisposed
	}
	if target == nil || target.runtime != m.runtime {
		return ErrOwnership
	}
	if target.state != SceneReady && target.state != SceneSuspended {
		return ErrUnavailable
	}
	if device := graphics.DeviceFor(m.runtime.world); device.Driver() != nil && !target.GPUReadyFor(device) {
		return ErrUnavailable
	}
	if m.switching || m.runtime.preparation != nil || m.preload != nil {
		return ErrBusy
	}
	if err := m.enqueue(m.active, SceneSwitchRequest{Scene: target.ID(), Overlay: options.Overlay, Startup: options.Startup}); err != nil {
		return err
	}
	m.switches[len(m.switches)-1].target = target
	return nil
}

// Switch commits at the next event/update structural boundary. A ready target
// activates without repeating installation or startup resource loading.
func (m *SceneManager) Switch(request SceneSwitchRequest) error {
	if m.runtime.closed {
		return ErrDisposed
	}
	if m.switching || m.runtime.preparation != nil || m.preload != nil {
		return ErrBusy
	}
	return m.enqueue(m.active, request)
}
func (m *SceneManager) enqueue(source *Scene, request SceneSwitchRequest) error {
	if m.preload != nil {
		return ErrBusy
	}
	if source != m.active || source != nil && (source.state != SceneActive || !source.Alive()) {
		return ErrUnavailable
	}
	if len(m.switches) >= m.runtime.options.CommandCapacity {
		return ErrCommandFull
	}
	// Startup slices must outlive the batch: copy once at the cold switch edge.
	request.Startup = request.Startup.Clone()
	m.switches = append(m.switches, switchCommand{source: source, request: request})
	if m.runtime.options.Wake != nil {
		m.runtime.options.Wake()
	}
	return nil
}

func (m *SceneManager) flush() error {
	if len(m.switches) == 0 {
		return nil
	}
	m.switching = true
	var result error
	for _, command := range m.switches {
		if command.source != m.active || command.source != nil && (command.source.state != SceneActive || !command.source.Alive()) {
			continue
		}
		result = joinError(result, m.apply(command))
	}
	clear(m.switches)
	m.switches = m.switches[:0]
	m.switching = false
	return result
}

func (m *SceneManager) apply(command switchCommand) error {
	r := m.runtime
	old := command.source
	var from project.SceneID
	if old != nil {
		from = old.ID()
	}
	fail := func(err error) error {
		if old == nil {
			return err
		}
		return m.result(old, SceneSwitchResult{From: from, To: command.request.Scene, Err: err})
	}
	request := command.request
	retain := request.Overlay || old != nil && old.compiled.ExitPolicy == project.SceneExitRetain
	target, created, err := m.prepareActivation(command.target, request.Scene, SceneStartup{From: from, Value: request.Startup})
	if err != nil {
		return fail(err)
	}
	if target == old {
		return m.result(old, SceneSwitchResult{From: from, To: target.ID()})
	}
	// Exit is an explicit foreground lifetime edge; Suspend additionally marks
	// a retained instance. Hooks run before changing the committed foreground.
	if old != nil {
		r.busy = true
		err = m.leave(old, retain)
		r.busy = false
	}
	if err != nil {
		if created {
			err = joinError(err, target.Dispose())
		}
		return fail(err)
	}
	if !request.Overlay {
		for _, s := range r.scenes {
			if s != target && s != old && s.rendered {
				s.rendered = false
				m.visibility(s, false)
			}
		}
	}
	if old != nil && retain {
		old.state = SceneSuspended
		old.rendered = request.Overlay
		if request.Overlay {
			m.activity(old, false)
		} else {
			m.visibility(old, false)
		}
		err = joinError(err, syncSceneResources(old, false))
		for index := r.pendingFirst; index >= 0; {
			p := &r.pending[index]
			next := p.next
			if p.source.scene == old {
				r.releasePending(index)
			} else if p.target.scene == old && !p.replied {
				p.failure = ErrUnavailable
				p.failureTick = r.tick + 1
			}
			index = next
		}
	} else if old != nil {
		r.busy = true
		err = joinError(err, r.disposeScene(old))
		r.busy = false
		err = joinError(err, r.flushStructural())
	}
	err = joinError(err, m.activate(target, request.Overlay))
	if r.orderDirty {
		err = joinError(err, r.syncDrawOrder())
		r.orderDirty = false
	}
	err = joinError(err, m.result(target, SceneSwitchResult{From: from, To: target.ID()}))
	if old != nil && retain {
		err = joinError(err, m.result(old, SceneSwitchResult{From: from, To: target.ID()}))
	}
	return err
}

func (m *SceneManager) activate(s *Scene, overlay bool) error {
	m.nextLayer++
	s.layer.Order = m.nextLayer
	s.layer.Overlay = overlay
	_ = m.runtime.world.Insert(s.uiRoot, s.layer)
	_ = m.runtime.world.Insert(s.worldRoot, s.layer)
	m.visibility(s, true)
	s.state, s.rendered = SceneActive, true
	s.foreground = true
	m.active = s
	m.runtime.scopeDirty = true
	m.runtime.SyncScopes()
	return syncSceneResources(s, true)
}

func (m *SceneManager) leave(s *Scene, retain bool) error {
	var err error
	for i := len(s.modules) - 1; i >= -1; i-- {
		c := &s.context
		if i >= 0 {
			c = &s.modules[i]
		}
		if !c.live || c.disposing {
			continue
		}
		if c.exit != nil {
			err = joinError(err, c.exit())
		}
		if retain && c.suspend != nil {
			err = joinError(err, c.suspend())
		}
	}
	if err == nil {
		s.foreground = false
	}
	return err
}

func (m *SceneManager) activity(s *Scene, active bool) {
	_ = m.runtime.world.Insert(s.uiRoot, scene.Activity{Active: active})
	_ = m.runtime.world.Insert(s.worldRoot, scene.Activity{Active: active})
}

func (m *SceneManager) visibility(s *Scene, active bool) {
	m.activity(s, active)
	for i := range s.modules {
		c := &s.modules[i]
		if !active && c.pausedVisibility == nil {
			c.pausedVisibility = make(map[ecs.Entity]scene.Visibility, len(c.entities))
		}
		for _, e := range c.entities {
			if active {
				if v, ok := c.pausedVisibility[e]; ok {
					_ = m.runtime.world.Insert(e, v)
				}
			} else if _, saved := c.pausedVisibility[e]; !saved {
				c.pausedVisibility[e], _ = m.runtime.world.Get[scene.Visibility](e)
				_ = m.runtime.world.Insert(e, scene.Visibility{})
			}
		}
		if active {
			clear(c.pausedVisibility)
		}
	}
}

func (r *Runtime) engineSend[T any](s *Scene, topic string, value T) error {
	return r.enqueue(r.typedStore[T](), value, envelope{kind: engineEvent, source: &s.context, target: &s.context, topic: topic})
}
func (m *SceneManager) startup(s *Scene, value SceneStartup) error {
	if s.context.message == nil {
		return nil
	}
	return m.runtime.engineSend(s, "scene.startup", value)
}
func (m *SceneManager) result(s *Scene, value SceneSwitchResult) error {
	return m.runtime.engineSend(s, "scene.switch.result", value)
}

// Preparation parks the active queues and pending table. Separate payload banks
// keep startup traffic from overwriting active-scene values or advancing their
// timeouts. All startup requests must settle before activation.
type preparation struct {
	scene   *Scene
	queues  [2][]envelope
	pending []pendingRequest
	free    []int
}

func (m *SceneManager) compiledScene(id project.SceneID) (*project.CompiledScene, error) {
	p := m.runtime.compiled
	if entry := &p.Scenes[p.Entry]; entry.ID == id {
		return entry, nil
	}
	for i := range p.Scenes {
		if p.Scenes[i].ID == id {
			return &p.Scenes[i], nil
		}
	}
	return nil, errutil.Quoted("unregistered scene ", string(id))
}

// A queued explicit instance must never be silently replaced. Only a scene
// created by this transition belongs to its failure cleanup.
func (m *SceneManager) prepareActivation(target *Scene, id project.SceneID, startup SceneStartup) (*Scene, bool, error) {
	if target != nil {
		if !target.Alive() || target.state != SceneReady && target.state != SceneSuspended {
			return nil, false, ErrUnavailable
		}
	} else {
		for _, s := range m.runtime.scenes {
			if s.ID() == id && (s.state == SceneReady || s.state == SceneSuspended || s == m.active) {
				target = s
				break
			}
		}
	}
	created := target == nil
	var compiled *project.CompiledScene
	var err error
	if created {
		compiled, err = m.compiledScene(id)
		if err != nil {
			return nil, false, err
		}
	} else {
		if target == m.active {
			return target, false, prepareSceneGPU(target)
		}
		compiled = target.compiled
		if startup.Value.Type == "" && len(startup.Value.Fields) == 0 {
			startup.Value = target.startup.Value
		}
	}
	target, err = m.prepareScene(target, compiled, startup, true)
	if err != nil {
		return nil, false, err
	}
	if err = prepareSceneGPU(target); err != nil {
		if created {
			err = joinError(err, target.Dispose())
		}
		return nil, false, err
	}
	return target, created, nil
}

// Preloading stops after startup. Direct activation also runs Enter in this
// isolated batch so transforms, text and uploads only need one final pass.
func (m *SceneManager) prepareScene(target *Scene, compiled *project.CompiledScene, startup SceneStartup, activate bool) (_ *Scene, err error) {
	r := m.runtime
	if r.busy || r.loading || r.preparation != nil {
		return nil, ErrBusy
	}
	if target != nil && !(target.state == SceneSuspended && target.hasResume || target.state == SceneReady && target.hasEnter) {
		return target, nil
	}
	parkedQueues, parkedPending, parkedFree := r.queues, r.pending, r.freePending
	parkedFirst, parkedLast, parkedWrite, parkedTick := r.pendingFirst, r.pendingLast, r.write, r.tick
	p := &r.prepareWorkspace
	if p.queues[0] == nil {
		for i := range p.queues {
			p.queues[i] = make([]envelope, 0, r.options.EventCapacity)
		}
	}
	p.scene = target
	r.preparation = p
	r.queues, r.pending, r.freePending = p.queues, p.pending, p.free
	r.pendingFirst, r.pendingLast, r.write = -1, -1, 0
	retained := target != nil
	previousState, previousRendered := SceneDisposed, false
	if retained {
		previousState, previousRendered = target.state, target.rendered
	}
	defer func() {
		if err != nil && target != nil {
			if retained && target.Alive() {
				target.state, target.rendered = previousState, previousRendered
				if previousRendered {
					m.visibility(target, true)
					m.activity(target, false)
				} else {
					m.visibility(target, false)
				}
			} else {
				r.busy = true
				err = joinError(err, r.disposeScene(target))
				r.busy = false
				err = joinError(err, r.flushStructural())
			}
		}
		// Failed hooks may leave requests unsettled. Release their references
		// before parking the workspace, rather than at the next preparation.
		for r.pendingFirst >= 0 {
			r.releasePending(r.pendingFirst)
		}
		r.resetBuffer(2)
		r.resetBuffer(3)
		for buffer := range 2 {
			clear(r.queues[buffer])
			r.queues[buffer] = r.queues[buffer][:0]
		}
		p.queues, p.pending, p.free = r.queues, r.pending, r.freePending
		r.queues, r.pending, r.freePending = parkedQueues, parkedPending, parkedFree
		r.pendingFirst, r.pendingLast, r.write, r.tick = parkedFirst, parkedLast, parkedWrite, parkedTick
		r.preparation = nil
		p.scene = nil
		r.scopeDirty = true
		r.SyncScopes()
	}()
	if retained {
		m.visibility(target, true)
		target.state = SceneLoading
	} else {
		target, err = r.mount(compiled)
		if err != nil {
			return target, err
		}
	}
	p.scene = target
	r.scopeDirty = true
	r.SyncScopes()
	if !retained {
		target.startup = startup
		if err = m.startup(target, startup); err != nil {
			return target, err
		}
		if err = r.settlePreparation(target); err != nil {
			return target, err
		}
	}
	if activate && (retained || target.hasEnter) {
		r.busy = true
		for i := -1; i < len(target.modules); i++ {
			c := &target.context
			if i >= 0 {
				c = &target.modules[i]
			}
			if !c.usable() || !c.enabled {
				continue
			}
			hook := c.enter
			if previousState == SceneSuspended {
				hook = c.resume
			}
			if hook != nil {
				err = joinError(err, hook(startup))
			}
		}
		r.busy = false
		err = joinError(err, r.flushStructural())
		if err != nil {
			return target, err
		}
		if err = r.settlePreparation(target); err != nil {
			return target, err
		}
	}
	// Complete CPU-side transforms, authored UI and static text while scoped to
	// this scene. Activation only changes lifetime and execution membership.
	if r.content.syncHTML != nil {
		if err = r.content.syncHTML(r.world); err != nil {
			return target, err
		}
	}
	r.SyncScopes()
	if r.content.layout != nil {
		if err = r.content.layout(r.world); err != nil {
			return target, err
		}
	}
	if err = scene.SyncGlobalTransformSystem("").Run(r.world); err != nil {
		return target, err
	}
	if err = scene.SyncUIGlobalTransformSystem("").Run(r.world); err != nil {
		return target, err
	}
	if r.content.deform != nil {
		if err = r.content.deform(r.world); err != nil {
			return target, err
		}
	}
	target.uploads.Reset()
	for _, entity := range target.entities {
		if err := scene.PrepareEntityText2D(r.world, entity); err != nil {
			return target, err
		}
		r.content.queueUploads(&target.uploads, r.world, entity)
	}
	target.state, target.rendered = SceneReady, false
	m.visibility(target, false)
	return target, nil
}

func (r *Runtime) settlePreparation(target *Scene) error {
	if !target.Alive() {
		return ErrDisposed
	}
	events := 0
	for batches := 0; r.Queued() > 0 || r.Pending() > 0; batches++ {
		events += r.Queued()
		if batches >= r.options.StartupBatches || events > r.options.StartupEvents {
			return errutil.Wrap(string(target.ID())+": ", ErrStartupLimit)
		}
		if err := r.Dispatch(); err != nil {
			return err
		}
		if !target.Alive() {
			return ErrDisposed
		}
	}
	return nil
}

func prepareSceneGPU(s *Scene) error {
	device := graphics.DeviceFor(s.runtime.world)
	if device.Driver() == nil || s.uploads.ReadyFor(device) {
		return nil
	}
	for {
		ready, err := s.AdvanceGPUFor(device, graphics.UploadBudget{Time: time.Hour})
		if ready || err != nil {
			return err
		}
	}
}
