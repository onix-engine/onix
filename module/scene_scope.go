package module

import (
	"slices"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/scene"
)

type sceneScopes struct {
	scopeNodes          []sceneScopeNode
	renderEntities      []ecs.Entity
	runningFrameUpdates []*Context
	runningUpdates      []*Context
	runningEntities     []ecs.Entity
	renderScope         ecs.QueryScope
	runningScope        ecs.QueryScope
	scopeRetention      [4]reuse.Retention
	scopeHierarchy      uint64
	sharedCount         int
	scopeOwners         uint64
	renderDistinct      bool
	scopeDirty          bool
}

type sceneScopeNode struct {
	scene  *Scene
	owner  *Context
	entity ecs.Entity
}

// A query scope borrows its list until Reset. Compare whole scene lists before
// replacing them so a reparent within one scene preserves ECS query caches.
type scopeMembers struct {
	entities []ecs.Entity
	written  int
	changed  bool
}

func (m *scopeMembers) add(group ...ecs.Entity) {
	end := m.written + len(group)
	if m.changed || end > len(m.entities) || !slices.Equal(m.entities[m.written:end], group) {
		m.entities = append(m.entities[:m.written], group...)
		m.changed = true
	}
	m.written = end
}

func (m *scopeMembers) commit(scope *ecs.QueryScope) []ecs.Entity {
	next := m.entities[:m.written]
	if m.changed || len(m.entities) != len(next) {
		scope.Reset(next)
	}
	return next
}

// SyncScopes separates ownership from participation. A retained transition
// reuses each scene's entity list without resolving its hierarchy again.
func (r *Runtime) SyncScopes() {
	if r.queryDepth != 0 {
		return
	}
	r.maintainScopes()
	w := r.world
	hierarchy := scene.HierarchyFor(w)
	owners, _ := w.ComponentValueRevision[entityOwner]()
	rebuild := r.scopeHierarchy != hierarchy.Version() || r.scopeOwners != owners
	if !r.scopeDirty && !rebuild {
		return
	}
	if r.scopeDirty {
		r.syncUpdates()
		r.scopeDirty = false
	}

	// Unowned engine entities form the shared prefix of both lists.
	running := scopeMembers{entities: r.runningEntities}
	if rebuild {
		r.resolveOwners(hierarchy, &running)
		r.sharedCount = running.written
		r.scopeHierarchy, r.scopeOwners = hierarchy.Version(), owners
	} else {
		running.written = r.sharedCount
	}
	active := r.manager.active
	if r.preparing != nil {
		active = r.preparing
	}
	if active != nil {
		running.add(active.entities...)
	}
	r.runningEntities = running.commit(&r.runningScope)

	render := scopeMembers{entities: r.renderEntities}
	distinct := r.preparing != nil
	if distinct {
		// No scene is rendered while running isolated preparation work.
		render.add(r.runningEntities[:r.sharedCount]...)
	} else {
		for _, s := range r.scenes {
			if !s.rendered || s == active {
				continue
			}
			if !distinct {
				distinct = true
				render.add(r.runningEntities...)
			}
			render.add(s.entities...)
		}
	}
	if distinct {
		r.renderEntities = render.commit(&r.renderScope)
	} else if r.renderDistinct {
		r.renderScope.Reset(nil)
		r.renderEntities = nil
	}
	r.renderDistinct = distinct
	w.SetQueryScope(&r.runningScope)
}

func (r *Runtime) syncUpdates() {
	previousUpdates, previousFrameUpdates := len(r.runningUpdates), len(r.runningFrameUpdates)
	r.runningUpdates = r.runningUpdates[:0]
	r.runningFrameUpdates = r.runningFrameUpdates[:0]
	if s := r.manager.active; s != nil {
		for i := -1; i < len(s.modules); i++ {
			c := &s.context
			if i >= 0 {
				c = &s.modules[i]
			}
			if !c.live || !c.enabled {
				continue
			}
			if c.update != nil {
				r.runningUpdates = append(r.runningUpdates, c)
			}
			if c.frameUpdate != nil {
				r.runningFrameUpdates = append(r.runningFrameUpdates, c)
			}
		}
	}
	if len(r.runningUpdates) < previousUpdates {
		clear(r.runningUpdates[len(r.runningUpdates):previousUpdates])
	}
	if len(r.runningFrameUpdates) < previousFrameUpdates {
		clear(r.runningFrameUpdates[len(r.runningFrameUpdates):previousFrameUpdates])
	}
}

func (r *Runtime) resolveOwners(hierarchy *scene.Hierarchy, shared *scopeMembers) {
	clear(r.scopeNodes)
	for _, s := range r.scenes {
		s.entities = s.entities[:0]
		s.context.ownedEntities = s.context.ownedEntities[:0]
		for i := range s.modules {
			c := &s.modules[i]
			c.ownedEntities = c.ownedEntities[:0]
		}
		for _, root := range [2]ecs.Entity{s.uiRoot, s.worldRoot} {
			if r.world.IsAlive(root) {
				*r.scopeNode(root) = sceneScopeNode{entity: root, scene: s}
			}
		}
	}
	for _, e := range hierarchy.Entities() {
		s, owner := r.resolveScope(hierarchy, e)
		if owner != nil {
			owner.ownedEntities = append(owner.ownedEntities, e)
		}
		if s == nil {
			shared.add(e)
		} else {
			s.entities = append(s.entities, e)
		}
	}
}

func (r *Runtime) scopeNode(e ecs.Entity) *sceneScopeNode {
	index, _ := e.Index()
	if int(index) >= len(r.scopeNodes) {
		r.scopeNodes = append(r.scopeNodes, make([]sceneScopeNode, int(index)+1-len(r.scopeNodes))...)
	}
	return &r.scopeNodes[index]
}

func (r *Runtime) resolveScope(hierarchy *scene.Hierarchy, e ecs.Entity) (*Scene, *Context) {
	n := r.scopeNode(e)
	if n.entity == e {
		return n.scene, n.owner
	}
	// Mark before descending so a cycle of unowned entities terminates.
	n.entity = e
	if owner, ok := r.world.Get[entityOwner](e); ok {
		n.owner = owner.context
		n.scene = owner.context.scene
	} else if parent := hierarchy.Parent(e); parent != 0 && r.world.IsAlive(parent) {
		s, c := r.resolveScope(hierarchy, parent)
		n = r.scopeNode(e) // Resolving a parent may have grown the cache.
		n.scene, n.owner = s, c
	}
	return n.scene, n.owner
}

// Direct owners and the compiled descendant cache make steady reads constant
// time. New procedural entities resolve their ancestry until the next boundary.
func (r *Runtime) entityContext(e ecs.Entity) *Context {
	if !r.world.IsAlive(e) {
		return nil
	}
	if owner, ok := r.world.Get[entityOwner](e); ok {
		return owner.context
	}
	hierarchy := scene.HierarchyFor(r.world)
	owners, _ := r.world.ComponentValueRevision[entityOwner]()
	if r.scopeHierarchy == hierarchy.Version() && r.scopeOwners == owners {
		index, _ := e.Index()
		if int(index) < len(r.scopeNodes) && r.scopeNodes[index].entity == e {
			return r.scopeNodes[index].owner
		}
	}
	for remaining := r.world.EntityCount(); remaining > 0; remaining-- {
		parent := hierarchy.Parent(e)
		if !r.world.IsAlive(parent) {
			return nil
		}
		e = parent
		if owner, ok := r.world.Get[entityOwner](e); ok {
			return owner.context
		}
	}
	return nil
}

// RenderScope contains visible scenes, including retained overlay backgrounds.
func (r *Runtime) RenderScope() *ecs.QueryScope {
	if !r.renderDistinct {
		return &r.runningScope
	}
	return &r.renderScope
}

func (r *Runtime) maintainScopes() {
	previous := cap(r.runningEntities)
	r.runningEntities = r.scopeRetention[0].Trim(r.runningEntities, 64)
	if cap(r.runningEntities) != previous {
		r.runningScope.Reset(r.runningEntities)
	}
	previous = cap(r.renderEntities)
	r.renderEntities = r.scopeRetention[1].Trim(r.renderEntities, 64)
	if r.renderDistinct && cap(r.renderEntities) != previous {
		r.renderScope.Reset(r.renderEntities)
	}
	r.despawnEntities = r.scopeRetention[2].Trim(r.despawnEntities[:0], 64)
	length := len(r.scopeNodes)
	for length > 0 && r.scopeNodes[length-1].entity == 0 {
		length--
	}
	r.scopeNodes = r.scopeRetention[3].Trim(r.scopeNodes[:length], 64)
}
