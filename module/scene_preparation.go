package module

import (
	"errors"
	"time"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

var ErrStartupLimit = errors.New("module: scene startup did not settle within its batch/event budget")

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
	if r.busy || r.loading || r.preparing != nil {
		return nil, ErrBusy
	}
	if target != nil && !(target.state == SceneSuspended && target.hasResume || target.state == SceneReady && target.hasEnter) {
		return target, nil
	}
	r.beginPreparation(target)
	defer r.endPreparation()
	retained := target != nil
	previousState := SceneReady
	if retained {
		// Prepare does not commit activation. A later GPU or foreground Exit
		// failure must leave a suspended overlay rendered and resumable.
		previousState = target.state
		rendered := target.rendered
		defer func() {
			if target.Alive() {
				m.pause(target, previousState, rendered)
			}
		}()
		m.setRootFlags(target, true, true)
		target.state = SceneLoading
	} else {
		target, err = r.mount(compiled)
		if err != nil {
			return target, err
		}
		defer func() {
			if err != nil && target.Alive() {
				err = joinError(err, target.Dispose())
			}
		}()
	}
	r.scopeDirty = true
	r.SyncScopes()
	if !retained {
		target.startup = startup
		if target.context.message != nil {
			if err = target.context.Send(SceneTarget, "scene.startup", startup); err != nil {
				return target, err
			}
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
			if !c.Alive() || !c.enabled {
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
		if err = r.finishLifecycle(err); err != nil {
			return target, err
		}
		if err = r.settlePreparation(target); err != nil {
			return target, err
		}
	}
	if err = r.prepareContent(target); err != nil {
		return target, err
	}
	if !retained {
		m.pause(target, SceneReady, false)
	}
	return target, nil
}

func (r *Runtime) prepareContent(target *Scene) error {
	// Complete CPU-side transforms, authored UI and static text while scoped to
	// this scene. Activation only changes lifetime and execution membership.
	if r.content.syncHTML != nil {
		if err := r.content.syncHTML(r.world); err != nil {
			return err
		}
	}
	r.SyncScopes()
	if r.content.layout != nil {
		if err := r.content.layout(r.world); err != nil {
			return err
		}
	}
	if err := scene.SyncGlobalTransformSystem("").Run(r.world); err != nil {
		return err
	}
	if err := scene.SyncUIGlobalTransformSystem("").Run(r.world); err != nil {
		return err
	}
	if r.content.deform != nil {
		if err := r.content.deform(r.world); err != nil {
			return err
		}
	}
	target.uploads.Reset()
	for _, entity := range target.entities {
		if err := scene.PrepareEntityText2D(r.world, entity); err != nil {
			return err
		}
		r.content.queueUploads(&target.uploads, r.world, entity)
	}
	return nil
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
		if err := r.dispatchBatch(); err != nil {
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
