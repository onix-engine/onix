package scene

import (
	"errors"
	"math"
	"strconv"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/entitycache"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/mgl32"
)

type UITransform struct {
	Translation Val2
	Scale       mgl32.Vec2
	Rotation    float32
	Skew        mgl32.Vec2
	// Pivot is the local point around which rotation, skew, and scale are applied.
	Pivot mgl32.Vec2
	// LinearMatrix overrides rotation, skew, and scale when nonzero. It preserves
	// exact composition, including singular scales; pivot and translation still apply.
	LinearMatrix mgl32.Mat4
}

type UIGlobalTransform struct {
	Matrix mgl32.Mat4
	clip   clipRect2D
}

func (t UIGlobalTransform) renderMatrix2D() mgl32.Mat4 { return t.Matrix }
func (t UIGlobalTransform) renderClip2D() clipRect2D   { return t.clip }

// ClipRect returns the inherited clipping bounds in world UI coordinates.
// The boolean distinguishes an empty clipping rectangle from no clipping.
func (t UIGlobalTransform) ClipRect() (ClipRect2D, bool) {
	if !t.clip.valid {
		return ClipRect2D{}, false
	}
	return ClipRect2D{X: t.clip.minX, Y: t.clip.minY, Width: t.clip.maxX - t.clip.minX, Height: t.clip.maxY - t.clip.minY}, true
}

func NewUITransform() UITransform {
	return UITransform{Translation: Px2(0, 0), Scale: mgl32.Vec2{1, 1}}
}

func UITransformFromXY(x, y float32) UITransform {
	transform := NewUITransform()
	transform.Translation = Px2(x, y)
	return transform
}

func (t UITransform) LocalMatrix(context UIResolveContext) mgl32.Mat4 {
	translation := t.Translation.Resolve(context)
	transformed := t.LinearMatrix
	if transformed == (mgl32.Mat4{}) {
		transformed = mgl32.HomogRotate3DZ(t.Rotation).
			Mul4(mgl32.Mat4{
				1, float32(math.Tan(float64(t.Skew.Y()))), 0, 0,
				float32(math.Tan(float64(t.Skew.X()))), 1, 0, 0,
				0, 0, 1, 0,
				0, 0, 0, 1,
			}).
			Mul4(mgl32.Scale3D(t.Scale.X(), t.Scale.Y(), 1))
	}
	if t.Pivot.X() != 0 || t.Pivot.Y() != 0 {
		transformed = mgl32.Translate3D(t.Pivot.X(), t.Pivot.Y(), 0).
			Mul4(transformed).
			Mul4(mgl32.Translate3D(-t.Pivot.X(), -t.Pivot.Y(), 0))
	}
	return mgl32.Translate3D(translation.X(), translation.Y(), 0).Mul4(transformed)
}

type resolvedUITransform struct {
	inheritedClip clipRect2D
	matrix        mgl32.Mat4
	clip          clipRect2D
	revision      uint64
}

type uiTransformNode struct {
	inheritedClip    clipRect2D
	revision         uint64
	parent           ecs.Entity
	seen             uint64
	parentRevision   uint64
	transform        UITransform
	local            mgl32.Mat4
	localRoundedClip RoundedClip2D
	localClip        ClipRect2D
	baseSize         mgl32.Vec2
	hasClip          bool
	transformVisit
	exemption      ClipExempt2D
	clipExempt     bool
	hasRoundedClip bool
}

type uiTransformBindings struct {
	world     *ecs.World
	transform ecs.ComponentBinding[UITransform]
	parent    ecs.ComponentBinding[Parent]
	clip      ecs.ComponentBinding[ClipRect2D]
	rounded   ecs.ComponentBinding[RoundedClip2D]
	exempt    ecs.ComponentBinding[ClipExempt2D]
	size      ecs.ComponentBinding[Size2D]
	sprite    ecs.ComponentBinding[Sprite2D]
	text      ecs.ComponentBinding[Text2D]
	global    ecs.ComponentBinding[UIGlobalTransform]
}

func (b *uiTransformBindings) bind(world *ecs.World) {
	if b.world == world {
		return
	}
	b.world = world
	b.transform = world.BindComponent[UITransform]()
	b.parent = world.BindComponent[Parent]()
	b.clip = world.BindComponent[ClipRect2D]()
	b.rounded = world.BindComponent[RoundedClip2D]()
	b.exempt = world.BindComponent[ClipExempt2D]()
	b.size = world.BindComponent[Size2D]()
	b.sprite = world.BindComponent[Sprite2D]()
	b.text = world.BindComponent[Text2D]()
	b.global = world.BindComponent[UIGlobalTransform]()
}

type uiTransformWorkspace struct {
	scope           *ecs.QueryScope
	bindings        uiTransformBindings
	changes         ecs.SystemContext
	queue           []ecs.Entity
	nodes           entitycache.Store[uiTransformNode]
	versions        [uiTransformInputCount]uint64
	membership      uint64
	outputVersion   uint64
	mutationVersion uint64
	retention       reuse.Retention
	scopeVersion    uint64
	generation      uint64
	recomputed      int
	viewport        mgl32.Vec2
	lastRun         ecs.Tick
	scaleFactor     float32
	initialized     bool
}

const uiTransformInputCount = 8

type uiTransformWorkspaceScratch struct{}

func SyncUIGlobalTransformSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "sync_ui_global_transform"
	}
	return ecs.SystemConfig{Name: name, System: syncUIGlobalTransforms}
}

func syncUIGlobalTransforms(context *ecs.SystemContext) error {
	world := context.World
	if world == nil {
		return nil
	}

	workspace := world.ScopeValue[uiTransformWorkspaceScratch, uiTransformWorkspace]()
	workspace.bindings.bind(world)
	scope, version := world.QueryScopeKey()
	if workspace.scope != scope || workspace.scopeVersion != version {
		workspace.nodes.Reset()
		workspace.initialized = false
		workspace.scope, workspace.scopeVersion = scope, version
	}
	workspace.nodes.Trim()
	workspace.queue = workspace.retention.Trim(workspace.queue[:0], 64)
	workspace.recomputed = 0
	viewport := mgl32.Vec2{}
	scaleFactor := float32(1)
	if size, ok := world.GetResource[ViewportSize](); ok {
		viewport = mgl32.Vec2{size.Width, size.Height}
		if size.ScaleFactor > 0 {
			scaleFactor = size.ScaleFactor
		}
	}
	force := !workspace.initialized || workspace.viewport != viewport || workspace.scaleFactor != scaleFactor
	if !force && workspace.mutationVersion == world.MutationVersion() {
		return nil
	}
	inputs := [...]ecs.ComponentType{
		ecs.Type[UITransform](), ecs.Type[Parent](), ecs.Type[ClipRect2D](), ecs.Type[RoundedClip2D](),
		ecs.Type[ClipExempt2D](), ecs.Type[Size2D](), ecs.Type[Sprite2D](), ecs.Type[Text2D](),
	}
	var versions [len(inputs)]uint64
	var membership uint64
	for i, input := range inputs {
		version, members := input.ValueRevision(world)
		versions[i] = version
		membership += members
	}
	outputVersion, outputMembers := world.ComponentValueRevision[UIGlobalTransform]()
	structural := !workspace.initialized || workspace.membership != membership+outputMembers
	if !force && !structural && workspace.versions == versions && workspace.outputVersion == outputVersion {
		workspace.mutationVersion = world.MutationVersion()
		return nil
	}
	workspace.generation++
	hierarchy := HierarchyFor(world)
	changes := &workspace.changes
	if !force {
		since := workspace.lastRun
		if since == world.ChangeTick() {
			since--
		}
		*changes = world.ChangesSince(since)
	}
	if structural {
		workspace.nodes.Prune(func(entity ecs.Entity, node *uiTransformNode) bool {
			if !world.Has[UITransform](entity) {
				return false
			}
			if !workspace.initialized {
				node.transformVisit = transformVisit{}
			} else if node.parentRevision != 0 && !world.Has[UITransform](node.parent) {
				// A previously resolved parent no longer supplies a matrix or clip.
				node.mark(&workspace.queue, entity)
			}
			return true
		})
		for entity := range world.QueryEntities(ecs.Type[UITransform]()).All {
			workspace.refresh(world, entity, viewport, scaleFactor, force)
		}
	} else if force {
		for entity := range workspace.nodes.All {
			workspace.refresh(world, entity, viewport, scaleFactor, true)
		}
	} else {
		for i, input := range inputs {
			if workspace.versions[i] != versions[i] {
				for entity := range changes.ChangedEntitiesWith[UITransform](input).All {
					workspace.refresh(world, entity, viewport, scaleFactor, false)
				}
			}
		}
	}
	if !force && workspace.outputVersion != outputVersion {
		for entity, access := range world.Query[UIGlobalTransform](changes.Changed[UIGlobalTransform](), ecs.With[UITransform]()).All {
			node := workspace.node(entity)
			if node == nil || node.dirty {
				continue
			}
			expected := composeUITransform(node, workspace.current(node.parent))
			value := access.Get()
			if expected.matrix != value.Matrix || expected.clip != value.clip {
				node.mark(&workspace.queue, entity)
			}
		}
	}
	if !force {
		hierarchy.propagateTransforms(&workspace.queue, func(child ecs.Entity) {
			if node := workspace.node(child); node != nil {
				node.mark(&workspace.queue, child)
			}
		})
	}
	for _, entity := range workspace.queue {
		if _, err := resolveUITransform(workspace, entity); err != nil {
			workspace.initialized = false
			return err
		}
	}
	workspace.initialized = true
	// Only the output can change during propagation.
	workspace.outputVersion, outputMembers = world.ComponentValueRevision[UIGlobalTransform]()
	workspace.versions, workspace.membership = versions, membership+outputMembers
	workspace.mutationVersion = world.MutationVersion()
	workspace.retention.Record(len(workspace.queue))
	workspace.lastRun = world.ChangeTick()
	workspace.viewport, workspace.scaleFactor = viewport, scaleFactor
	return nil
}

func (workspace *uiTransformWorkspace) node(entity ecs.Entity) *uiTransformNode {
	return workspace.nodes.Get(entity)
}

func (workspace *uiTransformWorkspace) refresh(world *ecs.World, entity ecs.Entity, viewport mgl32.Vec2, scaleFactor float32, force bool) {
	node := workspace.nodes.Ensure(entity)
	if node.seen == workspace.generation {
		return
	}
	row := world.Row(entity)
	b := &workspace.bindings
	transform, _ := b.transform.Get(row)
	parent, _ := b.parent.Get(row)
	clip, hasClip := b.clip.Get(row)
	rounded, hasRounded := b.rounded.Get(row)
	exemption, exempt := b.exempt.Get(row)
	baseSize := b.baseSize(row)
	_, hasGlobal := b.global.Get(row)
	topologyChanged := node.seen == 0 || node.parent != parent.Entity
	dirty := force || topologyChanged || !hasGlobal || node.transform != transform || node.baseSize != baseSize ||
		node.localClip != clip || node.hasClip != hasClip || node.localRoundedClip != rounded || node.hasRoundedClip != hasRounded || node.clipExempt != exempt || node.exemption != exemption
	node.seen = workspace.generation
	node.transform, node.parent, node.baseSize = transform, parent.Entity, baseSize
	node.localClip, node.hasClip, node.localRoundedClip, node.hasRoundedClip, node.clipExempt = clip, hasClip, rounded, hasRounded, exempt
	node.exemption = exemption
	if dirty {
		node.local = transform.LocalMatrix(UIResolveContext{ScaleFactor: scaleFactor, BaseSize: baseSize, Viewport: viewport})
		node.mark(&workspace.queue, entity)
	}
}

func resolveUITransform(workspace *uiTransformWorkspace, entity ecs.Entity) (resolvedUITransform, error) {
	node := workspace.node(entity)
	if node == nil {
		return resolvedUITransform{matrix: mgl32.Ident4()}, nil
	}
	if node.state == transformResolved {
		return workspace.current(entity), nil
	}
	if node.state == transformVisiting {
		return resolvedUITransform{}, errors.New("ecs: cycle detected in UI Parent hierarchy at entity " + strconv.FormatUint(uint64(entity), 10))
	}
	node.state = transformVisiting
	parentTransform := resolvedUITransform{matrix: mgl32.Ident4()}
	if node.parent != 0 {
		var err error
		parentTransform, err = resolveUITransform(workspace, node.parent)
		if err != nil {
			return resolvedUITransform{}, err
		}
	}
	if !node.dirty && node.parentRevision == parentTransform.revision {
		node.state = transformResolved
		return workspace.current(entity), nil
	}
	resolved := composeUITransform(node, parentTransform)
	world := workspace.bindings.world
	access := workspace.bindings.global.Access(world.Row(entity))
	value := UIGlobalTransform{Matrix: resolved.matrix, clip: resolved.clip}
	if access.Ref() != nil {
		ecs.CommitComponent(access, value)
	} else if err := world.Insert(entity, value); err != nil {
		return resolvedUITransform{}, err
	}
	node.inheritedClip, node.revision = resolved.inheritedClip, resolved.revision
	node.dirty = false
	node.parentRevision = parentTransform.revision
	workspace.recomputed++
	node.state = transformResolved
	resolved.clip = node.childClip(value)
	return resolved, nil
}

func (workspace *uiTransformWorkspace) current(entity ecs.Entity) resolvedUITransform {
	node := workspace.node(entity)
	if node == nil {
		return resolvedUITransform{matrix: mgl32.Ident4()}
	}
	global, _ := workspace.bindings.global.Get(workspace.bindings.world.Row(entity))
	return resolvedUITransform{matrix: global.Matrix, clip: node.childClip(global), inheritedClip: node.inheritedClip, revision: node.revision}
}

func (node *uiTransformNode) childClip(global UIGlobalTransform) clipRect2D {
	if node.exemption.SelfOnly {
		// Start from the original parent clip so a shared rounded ancestor
		// is not intersected with itself at the child's smaller bounds.
		return node.applyLocalClip(global.Matrix, node.inheritedClip)
	}
	return global.clip
}

func composeUITransform(node *uiTransformNode, parent resolvedUITransform) resolvedUITransform {
	resolved := resolvedUITransform{matrix: parent.matrix.Mul4(node.local), inheritedClip: parent.clip, revision: node.revision + 1}
	clip := parent.clip
	if node.clipExempt {
		clip = clipRect2D{}
		if node.exemption.ParentOnly {
			clip = parent.inheritedClip
		}
		if !node.exemption.SelfOnly {
			resolved.inheritedClip = clip
		}
	}
	resolved.clip = node.applyLocalClip(resolved.matrix, clip)
	return resolved
}

func (node *uiTransformNode) applyLocalClip(matrix mgl32.Mat4, clip clipRect2D) clipRect2D {
	if node.hasClip {
		clip = intersectClipRect2D(clip, clipRectFromLocal2D(matrix, node.localClip))
	}
	if node.hasRoundedClip {
		clip = addRoundedClip2D(clip, roundedClipFromLocal2D(matrix, node.localRoundedClip))
	}
	return clip
}

func (b *uiTransformBindings) baseSize(row ecs.EntityRow) mgl32.Vec2 {
	if size, ok := b.size.Get(row); ok {
		return mgl32.Vec2{size.Width, size.Height}
	}
	if sprite := b.sprite.Access(row).Ref(); sprite != nil {
		width, height := sprite.Size()
		return mgl32.Vec2{width, height}
	}
	if text := b.text.Access(row).Ref(); text != nil {
		if layout, ok := b.world.GetResource[textLayout2D](); ok {
			width, height, _ := layout.measure(text)
			return mgl32.Vec2{width, height}
		}
		return mgl32.Vec2{}
	}
	if clip, ok := b.clip.Get(row); ok {
		return mgl32.Vec2{clip.Width, clip.Height}
	}
	return mgl32.Vec2{}
}
