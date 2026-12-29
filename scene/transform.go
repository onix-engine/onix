package scene

import (
	"errors"
	"strconv"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/entitycache"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/mgl32"
)

type Name struct {
	Value string
}

type Parent struct {
	Entity ecs.Entity
}

type Visibility struct {
	Visible bool
}

// Transform is the local spatial transform shared by 2D and 3D world entities.
// Two-dimensional entities use the Z translation for depth ordering and normally
// rotate around Z with a unit Z scale.
type Transform struct {
	Translation mgl32.Vec3
	Rotation    mgl32.Quat
	Scale       mgl32.Vec3
}

type GlobalTransform struct {
	Matrix mgl32.Mat4
}

func (t GlobalTransform) renderMatrix2D() mgl32.Mat4 { return t.Matrix }
func (GlobalTransform) renderClip2D() clipRect2D     { return clipRect2D{} }

func NewTransform() Transform {
	return Transform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
}

func TransformFromTranslation(translation mgl32.Vec3) Transform {
	transform := NewTransform()
	transform.Translation = translation
	return transform
}

func TransformFromXYZ(x, y, z float32) Transform {
	return TransformFromTranslation(mgl32.Vec3{x, y, z})
}

func (t Transform) effectiveScale() mgl32.Vec3 {
	if t.Scale == (mgl32.Vec3{}) {
		return mgl32.Vec3{1, 1, 1}
	}
	return t.Scale
}

// Interpolate blends two local poses, taking the shorter rotation arc.
func (t Transform) Interpolate(next Transform, alpha float32) Transform {
	if alpha <= 0 || t == next {
		return t
	}
	if alpha >= 1 {
		return next
	}
	scale := t.effectiveScale()
	return Transform{
		Translation: t.Translation.Add(next.Translation.Sub(t.Translation).Mul(alpha)),
		Rotation:    mgl32.QuatSlerp(t.Rotation, next.Rotation, alpha),
		Scale:       scale.Add(next.effectiveScale().Sub(scale).Mul(alpha)),
	}
}

func (t Transform) LocalMatrix() mgl32.Mat4 {
	scale := t.effectiveScale()
	return mgl32.Translate3D(t.Translation.X(), t.Translation.Y(), t.Translation.Z()).
		Mul4(t.Rotation.Normalize().Mat4()).
		Mul4(mgl32.Scale3D(scale.X(), scale.Y(), scale.Z()))
}

func (t Transform) LookingAt(target, up mgl32.Vec3) Transform {
	if target == t.Translation || up.Len() == 0 {
		return t
	}
	t.Rotation = mgl32.Mat4ToQuat(mgl32.LookAtV(t.Translation, target, up).Inv()).Normalize()
	return t
}

type transformWorkspaceTag struct{}

const (
	transformUnvisited uint8 = iota
	transformVisiting
	transformResolved
)

type transformVisit struct {
	dirty bool
	state uint8
}

func (v *transformVisit) mark(queue *[]ecs.Entity, entity ecs.Entity) {
	if !v.dirty {
		v.dirty, v.state = true, transformUnvisited
		*queue = append(*queue, entity)
	}
}

// Marking a child extends the same queue. Each transform enters it once,
// including when both a parent and its descendant changed in this pass.
func (h *Hierarchy) propagateTransforms(queue *[]ecs.Entity, mark func(ecs.Entity)) {
	for index := 0; index < len(*queue); index++ {
		for child := h.FirstChild((*queue)[index]); child != 0; child = h.NextSibling(child) {
			mark(child)
		}
	}
}

type transformNode struct {
	parent    ecs.Entity
	transform Transform
	local     mgl32.Mat4
	transformVisit
}

type transformWorkspace struct {
	changes           ecs.SystemContext
	global            ecs.ComponentBinding[GlobalTransform]
	queue             []ecs.Entity
	nodes             entitycache.Store[transformNode]
	versions          [3]uint64
	structureVersion  uint64
	transformDetached uint64
	parentDetached    uint64
	entityVersion     uint64
	retention         reuse.Retention
	scopeVersion      uint64
	recomputed        int
	lastRun           ecs.Tick
	initialized       bool
}

func SyncGlobalTransformSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "sync_global_transform"
	}
	return ecs.SystemConfig{Name: name, System: syncGlobalTransforms}
}

func syncGlobalTransforms(context *ecs.SystemContext) error {
	world := context.World
	if world == nil {
		return nil
	}
	workspace := world.ScopeValue[transformWorkspaceTag, transformWorkspace]()
	_, scopeVersion := world.QueryScopeKey()
	workspace.nodes.Trim()
	workspace.queue = workspace.retention.Trim(workspace.queue[:0], 64)
	workspace.recomputed = 0
	versions := [3]uint64{componentValueVersion[Transform](world), componentValueVersion[Parent](world), componentValueVersion[GlobalTransform](world)}
	entityVersion := world.EntityVersion()
	rebuild := !workspace.initialized || workspace.scopeVersion != scopeVersion
	if !rebuild && workspace.versions == versions {
		workspace.entityVersion, workspace.lastRun = entityVersion, world.ChangeTick()
		return nil
	}
	if !workspace.initialized {
		workspace.global = world.BindComponent[GlobalTransform]()
	}
	hierarchy := HierarchyFor(world)
	parentDetached := workspace.parentDetached
	if rebuild || workspace.structureVersion != world.StructureVersion() {
		// Removing either transform component requires rebuilding the same cache.
		detached := world.ComponentDetachRevision[Transform]() + world.ComponentDetachRevision[GlobalTransform]()
		rebuild = rebuild || detached != workspace.transformDetached
		workspace.transformDetached = detached
		parentDetached = world.ComponentDetachRevision[Parent]()
	}
	if rebuild || (entityVersion != workspace.entityVersion && !workspace.retireEntities(world, hierarchy)) {
		workspace.nodes.Reset()
		for entity, access := range world.Query[Transform]().All {
			workspace.add(entity, access.Get(), hierarchy.Parent(entity))
		}
	} else {
		// Other systems can write after this cache was read in the same tick.
		changes := &workspace.changes
		*changes = world.ChangesSince(workspace.lastRun - 1)
		if workspace.versions[1] != versions[1] {
			refreshParent := func(entity ecs.Entity, node *transformNode) {
				if parent := hierarchy.Parent(entity); node != nil && node.parent != parent {
					node.parent = parent
					node.mark(&workspace.queue, entity)
				}
			}
			if parentDetached != workspace.parentDetached {
				for entity, node := range workspace.nodes.All {
					refreshParent(entity, node)
				}
			} else {
				for entity := range changes.ChangedEntitiesWith[Transform](ecs.Type[Parent]()).All {
					refreshParent(entity, workspace.nodes.Get(entity))
				}
			}
		}
		if workspace.versions[0] != versions[0] {
			for entity, access := range world.Query[Transform](changes.Changed[Transform]()).All {
				transform := access.Get()
				if node := workspace.nodes.Get(entity); node == nil {
					workspace.add(entity, transform, hierarchy.Parent(entity))
				} else if node.transform != transform {
					node.transform, node.local = transform, transform.LocalMatrix()
					node.mark(&workspace.queue, entity)
				}
			}
		}
		if workspace.versions[2] != versions[2] {
			for entity, access := range world.Query[GlobalTransform](changes.Changed[GlobalTransform]()).All {
				if node := workspace.nodes.Get(entity); node != nil && !node.dirty && workspace.expectedMatrix(world, node) != access.Ref().Matrix {
					node.mark(&workspace.queue, entity)
				}
			}
		}
		hierarchy.propagateTransforms(&workspace.queue, func(child ecs.Entity) {
			if node := workspace.nodes.Get(child); node != nil {
				node.mark(&workspace.queue, child)
			}
		})
	}
	for _, entity := range workspace.queue {
		if _, err := workspace.resolve(world, entity); err != nil {
			workspace.initialized = false
			return err
		}
	}
	versions[2] = componentValueVersion[GlobalTransform](world)
	workspace.versions, workspace.parentDetached = versions, parentDetached
	workspace.structureVersion = world.StructureVersion()
	workspace.initialized, workspace.scopeVersion, workspace.entityVersion = true, scopeVersion, entityVersion
	workspace.retention.Record(len(workspace.queue))
	workspace.lastRun = world.ChangeTick()
	return nil
}

func (workspace *transformWorkspace) add(entity ecs.Entity, transform Transform, parent ecs.Entity) {
	node := workspace.nodes.Ensure(entity)
	*node = transformNode{parent: parent, transform: transform, local: transform.LocalMatrix()}
	node.mark(&workspace.queue, entity)
}

func (workspace *transformWorkspace) retireEntities(world *ecs.World, hierarchy *Hierarchy) bool {
	// The work queue is empty until the dirty transforms are collected.
	changes, complete := world.EntityChangesSince(workspace.entityVersion, workspace.queue[:0])
	workspace.queue = changes[:0]
	workspace.retention.Record(len(changes))
	if !complete {
		return false
	}
	for _, entity := range changes {
		if !world.IsAlive(entity) && workspace.nodes.Get(entity) != nil {
			// Surviving children of a despawned parent have lost their inherited matrix.
			if hierarchy.missingParents[entity] != 0 {
				return false
			}
			workspace.nodes.Delete(entity)
		}
	}
	return true
}

func (workspace *transformWorkspace) resolve(world *ecs.World, entity ecs.Entity) (mgl32.Mat4, error) {
	node := workspace.nodes.Get(entity)
	if node == nil {
		return mgl32.Ident4(), nil
	}
	if !node.dirty {
		if value := workspace.global.Access(world.Row(entity)).Ref(); value != nil {
			return value.Matrix, nil
		}
	}
	if node.state == transformVisiting {
		return mgl32.Mat4{}, errors.New("ecs: cycle detected in Parent hierarchy at entity " + strconv.FormatUint(uint64(entity), 10))
	}
	node.state = transformVisiting
	matrix := node.local
	if node.parent != 0 {
		parent, err := workspace.resolve(world, node.parent)
		if err != nil {
			return mgl32.Mat4{}, err
		}
		matrix = parent.Mul4(matrix)
	}
	access := workspace.global.Access(world.Row(entity))
	if access.Ref() != nil {
		ecs.CommitComponent(access, GlobalTransform{Matrix: matrix})
	} else if err := world.Insert(entity, GlobalTransform{Matrix: matrix}); err != nil {
		return mgl32.Mat4{}, err
	}
	node.dirty, node.state = false, transformUnvisited
	workspace.recomputed++
	return matrix, nil
}

func (workspace *transformWorkspace) expectedMatrix(world *ecs.World, node *transformNode) mgl32.Mat4 {
	if workspace.nodes.Get(node.parent) != nil {
		if global := workspace.global.Access(world.Row(node.parent)).Ref(); global != nil {
			return global.Matrix.Mul4(node.local)
		}
	}
	return node.local
}
