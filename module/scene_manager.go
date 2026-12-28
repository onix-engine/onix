package module

import (
	"context"
	"time"

	"github.com/onix-engine/onix/graphics"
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
	if err := m.runtime.checkStep(); err != nil {
		return nil, err
	}
	if m.active != nil || m.preload != nil {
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
	if err := m.enqueue(m.active, SceneSwitchRequest{Scene: target.ID(), Overlay: options.Overlay, Startup: options.Startup}); err != nil {
		return err
	}
	m.switches[len(m.switches)-1].target = target
	return nil
}

// Switch commits at the next event/update structural boundary. A ready target
// activates without repeating installation or startup resource loading.
func (m *SceneManager) Switch(request SceneSwitchRequest) error {
	return m.enqueue(m.active, request)
}

func (m *SceneManager) enqueue(source *Scene, request SceneSwitchRequest) error {
	if m.runtime.closed {
		return ErrDisposed
	}
	if m.switching || m.runtime.preparing != nil || m.preload != nil || source != nil && source.disposeQueued {
		return ErrBusy
	}
	if source != m.active || source != nil && (source.state != SceneActive || !source.Alive()) {
		return ErrUnavailable
	}
	// Reserve two deliveries per switch before accepting it. A retained
	// source and its target must both hear the result, even in a full batch.
	pendingPairs := (m.runtime.switchResults + 1) / 2
	if len(m.switches)+pendingPairs >= m.runtime.options.CommandCapacity {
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
	request := command.request
	var from project.SceneID
	if old != nil {
		from = old.ID()
	}
	fail := func(err error) error {
		if old == nil {
			return err
		}
		r.sendSwitchResult(old, SceneSwitchResult{From: from, To: request.Scene, Err: err})
		return nil
	}
	retain := request.Overlay || old != nil && old.compiled.ExitPolicy == project.SceneExitRetain
	target, created, err := m.prepareActivation(command.target, request.Scene, SceneStartup{From: from, Value: request.Startup})
	if err != nil {
		return fail(err)
	}
	result := SceneSwitchResult{From: from, To: target.ID()}
	if target == old {
		r.sendSwitchResult(old, result)
		return nil
	}
	// Exit is an explicit foreground lifetime edge; Suspend additionally marks
	// a retained instance. Hooks run before changing the committed foreground.
	if old != nil {
		r.busy = true
		err = r.finishLifecycle(m.leave(old, retain))
	}
	if err != nil {
		if created {
			err = joinError(err, target.Dispose())
		}
		return fail(err)
	}
	if old != nil {
		old.foreground = false
	}
	if !request.Overlay {
		for _, s := range r.scenes {
			if s != target && s != old && s.rendered {
				s.rendered = false
				m.setRootFlags(s, false, false)
			}
		}
	}
	if old != nil && retain {
		m.pause(old, SceneSuspended, request.Overlay)
		r.discardActivation()
		err = joinError(err, syncSceneResources(old, false))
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
	// Disposal, resource activity and draw order can fail after the
	// foreground has changed. Report the same outcome to both scenes.
	result.Err = err
	r.sendSwitchResult(target, result)
	if old != nil && retain {
		r.sendSwitchResult(old, result)
	}
	return err
}

func (m *SceneManager) activate(s *Scene, overlay bool) error {
	m.nextLayer++
	s.layer.Order = m.nextLayer
	s.layer.Overlay = overlay
	_ = m.runtime.world.Insert(s.uiRoot, s.layer)
	_ = m.runtime.world.Insert(s.worldRoot, s.layer)
	m.setRootFlags(s, true, true)
	s.state, s.rendered = SceneActive, true
	s.foreground = true
	m.active = s
	m.runtime.scopeDirty = true
	m.runtime.SyncScopes()
	return syncSceneResources(s, true)
}

func (m *SceneManager) leave(s *Scene, retain bool) error {
	if !s.hasLeave {
		return nil
	}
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
	return err
}

func (m *SceneManager) pause(s *Scene, state SceneState, rendered bool) {
	s.state, s.rendered = state, rendered
	m.setRootFlags(s, false, rendered)
}

// Both flags are inherited. A transition must preserve local visibility,
// including the absence of a Visibility component on procedural children.
func (m *SceneManager) setRootFlags(s *Scene, active, visible bool) {
	w := m.runtime.world
	_ = w.Insert(s.uiRoot, scene.Activity{Active: active})
	_ = w.Insert(s.worldRoot, scene.Activity{Active: active})
	_ = w.Insert(s.uiRoot, scene.Visibility{Visible: visible})
	_ = w.Insert(s.worldRoot, scene.Visibility{Visible: visible})
}

func (r *Runtime) sendSwitchResult(s *Scene, value SceneSwitchResult) {
	if s.context.message == nil {
		return
	}
	r.switchResults++
	r.appendPayload(r.typedStore[SceneSwitchResult](), value, envelope{kind: switchEvent, source: &s.context, target: &s.context, topic: "scene.switch.result"})
}
