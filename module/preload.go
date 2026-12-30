package module

import (
	"context"
	"time"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/resource"
)

type preparedContent struct {
	store  *privateResources
	bundle ecs.Bundle
}

type preparedSceneContent struct {
	stores map[project.ModID]*privateResources
	items  []preparedContent
	index  int
}

func (c *preparedSceneContent) discard() {
	for _, store := range c.stores {
		_ = store.store.Dispose()
	}
	c.stores, c.items = nil, nil
}

// ScenePreloader prepares CPU content on a worker, then commits startup and
// budgets GPU uploads on the owning render thread. Lifecycle callbacks always
// run on the caller's thread and remain indivisible work units.
type ScenePreloader struct {
	manager  *SceneManager
	cpu      *resource.Preparation[*preparedSceneContent]
	scene    *Scene
	compiled *project.CompiledScene
	startup  project.SlotValue
	closed   bool
	entry    bool
}

// BeginEntry uses the preloader's worker and upload budget, including resources
// created by Enter. Advance commits the foreground only once all uploads finish.
func (m *SceneManager) BeginEntry() (*ScenePreloader, error) {
	if m.active != nil {
		return nil, ErrBusy
	}
	compiled := m.runtime.compiled
	p, err := m.BeginPreload(ScenePreloadRequest{Scene: compiled.Scenes[compiled.Entry].ID})
	if err == nil {
		p.entry = true
	}
	return p, err
}

func (m *SceneManager) BeginPreload(request ScenePreloadRequest) (*ScenePreloader, error) {
	r := m.runtime
	if err := r.checkStep(); err != nil {
		return nil, err
	}
	if m.preload != nil || len(m.switches) != 0 {
		return nil, ErrBusy
	}
	for _, s := range r.scenes {
		if s.ID() == request.Scene {
			return nil, ErrUnavailable
		}
	}
	compiled, err := m.compiledScene(request.Scene)
	if err != nil {
		return nil, err
	}
	// Existing stores already belong to the foreground. Leave their cached
	// component construction on the loop thread rather than sharing mutable
	// module caches with a worker or extending their lifetime from that worker.
	existing := make(map[project.ModID]bool, len(r.contentResources))
	for id := range r.contentResources {
		existing[id] = true
	}
	p := &ScenePreloader{manager: m, compiled: compiled, startup: request.Startup.Clone()}
	p.cpu = resource.BeginPreparation(func(ctx context.Context) (*preparedSceneContent, error) {
		content := &preparedSceneContent{stores: make(map[project.ModID]*privateResources)}
		for _, instance := range compiled.Instances {
			if int(instance.Mod) >= len(r.compiled.Mods) {
				return content, ErrInvalid
			}
			mod := &r.compiled.Mods[instance.Mod]
			store := content.stores[mod.ID]
			if store == nil && !existing[mod.ID] {
				resources, err := project.OpenModResources(r.options.Source, mod, r.options.Resources)
				if err != nil {
					return content, err
				}
				store = &privateResources{store: resources}
				content.stores[mod.ID] = store
			}
			if mod.Space == project.CoordinateSpaceNone {
				continue
			}
			for index := -1; index < len(mod.Elements); index++ {
				if err := ctx.Err(); err != nil {
					return content, err
				}
				item := preparedContent{}
				if store != nil {
					spec := mod.Components
					if index >= 0 {
						spec = mod.Elements[index].Components
					}
					bundle, err := r.content.build(store.store, spec)
					if err != nil {
						return content, err
					}
					item = preparedContent{store: store, bundle: bundle}
				}
				content.items = append(content.items, item)
			}
		}
		return content, nil
	}, func(content *preparedSceneContent) {
		if content != nil {
			content.discard()
		}
	}, r.options.Wake)
	m.preload = p
	return p, nil
}

// Scene returns the mounted instance, or nil before CPU installation.
// Disposing it during upload also cancels the pending preload.
func (p *ScenePreloader) Scene() *Scene { return p.scene }

func (p *ScenePreloader) Ready() bool {
	return p.ReadyFor(p.device())
}

func (p *ScenePreloader) ReadyFor(device *render.Device) bool {
	return p.CPUReady() && p.scene.state != SceneLoading && (device.Driver() == nil || p.scene.uploads.ReadyFor(device))
}

func (p *ScenePreloader) CPUReady() bool {
	return p != nil && !p.closed && p.scene != nil && p.scene.Alive()
}

func (p *ScenePreloader) GPUReadyFor(device *render.Device) bool {
	return p.CPUReady() && p.scene.GPUReadyFor(device)
}

func (p *ScenePreloader) Advance(budget time.Duration) (bool, error) {
	return p.AdvanceFor(p.device(), graphics.UploadBudget{Time: budget})
}

func (p *ScenePreloader) AdvanceFor(device *render.Device, budget graphics.UploadBudget) (ready bool, err error) {
	if p == nil || p.closed {
		return false, ErrDisposed
	}
	m, r := p.manager, p.manager.runtime
	if err := r.checkStep(); err != nil {
		return false, err
	}
	if p.scene != nil && !p.scene.Alive() {
		return false, ErrDisposed
	}
	if p.ReadyFor(device) {
		return true, nil
	}
	defer func() {
		if !ready && err == nil && p.CPUReady() && r.options.Wake != nil {
			r.options.Wake()
		}
	}()
	started := time.Now()
	if p.scene == nil {
		content, ready, err := p.cpu.Take()
		if err != nil {
			p.Discard()
			return false, err
		}
		if !ready {
			return false, nil
		}
		for id, store := range content.stores {
			if r.contentResources[id] != nil {
				// Foreground work may have loaded the same definition meanwhile.
				_ = store.store.Dispose()
			} else {
				r.contentResources[id] = store
			}
		}
		r.preparedContent = content
		m.switching = true
		p.scene, err = m.prepareScene(nil, p.compiled, SceneStartup{Value: p.startup}, p.entry)
		m.switching = false
		r.preparedContent = nil
		clear(content.items)
		for id, store := range content.stores {
			if store.refs == 0 && r.contentResources[id] == store {
				delete(r.contentResources, id)
				_ = store.store.Dispose()
			}
		}
		if err != nil {
			p.cpu.Finish(err)
			p.Discard()
			return false, err
		}
		p.scene.state = SceneLoading
		// Startup, layout and text measurement were one committed CPU unit.
		// Begin GPU work on the next call if that unit consumed the budget.
		remaining := budget.Time - time.Since(started)
		if remaining <= 0 {
			return false, nil
		}
		budget.Time = remaining
	}
	ready, err = p.scene.AdvanceGPUFor(device, budget)
	if err != nil {
		p.cpu.Finish(err)
		p.Discard()
		return false, err
	}
	if ready || device.Driver() == nil {
		if p.scene.state == SceneLoading {
			p.scene.state = SceneReady
		}
		if m.preload == p {
			m.preload = nil
		}
		if p.entry {
			p.entry = false
			m.switching = true
			err = m.activate(p.scene, false)
			m.switching = false
		}
		if ready || err != nil {
			p.cpu.Finish(err)
		}
		return err == nil, err
	}
	return false, nil
}

func (p *ScenePreloader) Discard() {
	if p == nil || p.closed {
		return
	}
	p.closed = true
	p.cpu.Cancel()
	if p.scene != nil && (p.scene.state == SceneLoading || p.scene.state == SceneReady) {
		_ = p.scene.Dispose()
	}
	if p.manager.preload == p {
		p.manager.preload = nil
	}
}

func (s *Scene) GPUReadyFor(device *render.Device) bool {
	return s != nil && s.Alive() && device.Driver() != nil && s.uploads.ReadyFor(device)
}

func (s *Scene) AdvanceGPUFor(device *render.Device, budget graphics.UploadBudget) (bool, error) {
	if s == nil || !s.Alive() {
		return false, ErrDisposed
	}
	return s.uploads.Advance(device, budget)
}

func (p *ScenePreloader) device() *render.Device {
	if p == nil {
		return nil
	}
	return graphics.DeviceFor(p.manager.runtime.world)
}
