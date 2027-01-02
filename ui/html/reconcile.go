package html

import (
	"math/bits"
	"slices"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/html/element"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/scene"
	uinode "github.com/onix-engine/onix/scene/node"
	"github.com/onix-engine/onix/ui/internal/textfield"
)

// Identity is independent of document order. Slots identify fragments of one
// node and one purpose; inserting a sibling cannot renumber another node.
type htmlRenderRole uint8

const (
	htmlRoleSurface htmlRenderRole = iota
	htmlRoleShadow
	htmlRoleBackgroundLayer
	htmlRoleBorderList
	htmlRoleInlineBackgroundList
	htmlRoleDecoration
	htmlRoleInlineBackground
	htmlRoleText
	htmlRoleImage
	htmlRoleControl
	htmlRoleFocusable
	htmlRoleEvent
	htmlRoleCompositeTarget
	htmlRoleCheckbox
	htmlRoleIndicator
	htmlRoleControlVisual
	htmlRoleEditableVisual
	htmlRoleOverflow
	htmlRoleCanvas
	htmlRoleScrollbarTrack
	htmlRoleScrollbarThumb
)

type htmlRenderIdentity struct {
	Node        *uinode.Node
	Variant     string
	Context     ecs.Entity
	ShadowIndex uint32
	Role        htmlRenderRole
}

type htmlEntityBinding struct {
	Entity   ecs.Entity
	Optional uint16
}

type htmlEntityGroup struct {
	Box               *htmlBoxRendering
	Bindings          []htmlEntityBinding
	first             [1]htmlEntityBinding
	TrackedGeneration uint64
	Generation        uint64
	Used              int
}

type htmlNodeRendering struct {
	Box        *htmlBoxRendering
	Entities   []ecs.Entity
	first      [1]ecs.Entity
	Generation uint64
}

// Optional scroll and rounded clipping components are added after spawning.
// All overflow modes share one base archetype.
type htmlClipSpawner struct {
	spawn ecs.Spawner9[scene.UITransform, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex, scene.Parent, scene.Size2D, scene.ClipRect2D, htmlChild]
	ready bool
}

func (w *htmlEntityWriter) spawnClip(parent ecs.Entity, x, y float32, order int, visible bool, size scene.Size2D, clip scene.ClipRect2D) {
	s := w.world.FrameValue[htmlClipSpawner, htmlClipSpawner]()
	if !s.ready {
		s.spawn = w.world.NewSpawner9[scene.UITransform, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex, scene.Parent, scene.Size2D, scene.ClipRect2D, htmlChild]()
		s.ready = true
	}
	w.entity = s.spawn.Spawn(scene.UITransformFromXY(x, y), scene.UIGlobalTransform{}, scene.Visibility{Visible: visible}, scene.AnchorTopLeft, scene.UIStackIndex(order), scene.Parent{Entity: parent}, size, clip, w.child())
	w.optional |= clipRectSlot.mask()
}

type htmlPaintSpawners struct {
	surfaces      ecs.Spawner11[scene.UITransform, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex, scene.Parent, scene.Sprite2D, scene.Size2D, htmlChild, scene.InputTarget2D, scene.InputState2D]
	texts         ecs.Spawner11[scene.UITransform, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex, scene.Parent, scene.Text2D, scene.Size2D, htmlChild, scene.InputTarget2D, scene.InputState2D]
	labels        ecs.Spawner11[scene.UITransform, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex, scene.Parent, scene.Text2D, scene.Size2D, htmlChild, scene.InputBlocker2D, ControlText]
	controls      ecs.Patch3[Control, scene.ClipRect2D, Focusable]
	initialized   bool
	labelsReady   bool
	controlsReady bool
}

func (s *htmlPaintSpawners) spawnSurface(w *htmlEntityWriter, x, y float32, stack int, visible bool, sprite scene.Sprite2D, target scene.InputTarget2D) ecs.Entity {
	w.optional |= spriteSlot.mask() | inputTargetSlot.mask()
	return s.surfaces.Spawn(scene.UITransformFromXY(x, y), scene.UIGlobalTransform{},
		scene.Visibility{Visible: visible}, scene.AnchorTopLeft, scene.UIStackIndex(stack), scene.Parent{Entity: w.owner},
		sprite, scene.Size2D{Width: sprite.Width, Height: sprite.Height}, w.child(), target, scene.InputState2D{})
}

func htmlPaintSpawnersFor(world *ecs.World) *htmlPaintSpawners {
	spawners := world.FrameValue[htmlPaintSpawners, htmlPaintSpawners]()
	if !spawners.initialized {
		spawners.surfaces = world.NewSpawner11[scene.UITransform, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex, scene.Parent, scene.Sprite2D, scene.Size2D, htmlChild, scene.InputTarget2D, scene.InputState2D]()
		spawners.texts = world.NewSpawner11[scene.UITransform, scene.UIGlobalTransform, scene.Visibility, scene.Anchor, scene.UIStackIndex, scene.Parent, scene.Text2D, scene.Size2D, htmlChild, scene.InputTarget2D, scene.InputState2D]()
		spawners.initialized = true
	}
	return spawners
}

type htmlEntityWriter struct {
	world       *ecs.World
	state       *htmlRenderState
	node        *uinode.Node
	group       *htmlEntityGroup
	bundle      ecs.Bundle
	slot        int
	capacity    int
	owner       ecs.Entity
	entity      ecs.Entity
	optional    uint16
	oldOptional uint16
	role        htmlRenderRole
	composite   bool
}

// A plain text node can emit hundreds of visual entities from one box.
// Only size new, unclipped runs. A scrollport may paint just a few lines.
func (writer *htmlEntityWriter) reserveText(spawners *htmlPaintSpawners) {
	active := writer.state.EmittingBox
	if active == nil || len(writer.group.Bindings) != 0 {
		return
	}
	fragments := active.Box.TextFragments
	if len(fragments) < 16 || fragments[0].Node != writer.node || fragments[len(fragments)-1].Node != writer.node {
		return
	}
	window := active.paintClip().contents
	if !window.unbounded && (window.clipX || window.clipY) {
		return
	}
	// Collapsed spaces still participate in layout but do not emit text.
	n := 0
	for i := range fragments {
		f := &fragments[i]
		if f.Node == writer.node && (f.Text != " " && f.Text != "" || htmlPreservesWhitespace(f.Style)) {
			n++
		}
	}
	spawners.texts.Reserve(n)
	writer.group.Bindings = slices.Grow(writer.group.Bindings, n)
	writer.state.Children = slices.Grow(writer.state.Children, n)
}

func beginHTMLEntity(world *ecs.World, owner ecs.Entity, node *uinode.Node, role htmlRenderRole, variant string, context ecs.Entity, capacity int) htmlEntityWriter {
	return beginHTMLPrimitive(world, owner, htmlRenderIdentity{Node: node, Role: role, Variant: variant, Context: context}, capacity)
}

func beginHTMLPrimitive(world *ecs.World, owner ecs.Entity, key htmlRenderIdentity, capacity int) htmlEntityWriter {
	node, role := key.Node, key.Role
	state := world.GetMut[htmlRenderState](owner)
	writer := htmlEntityWriter{world: world, state: state, node: node, owner: owner, role: role, capacity: capacity}
	if state.EntityGroups == nil {
		state.EntityGroups = make(map[htmlRenderIdentity]*htmlEntityGroup)
	}
	group := state.EntityGroups[key]
	if group == nil {
		if len(state.PaintCullGroups) == 0 && len(state.EntityGroups) >= 8 {
			block := new([16]htmlEntityGroup)
			state.PaintCullGroups = slices.Grow(state.PaintCullGroups, len(block))
			for i := range block {
				block[i].Bindings = block[i].first[:0]
				state.PaintCullGroups = append(state.PaintCullGroups, &block[i])
			}
		}
		if n := len(state.PaintCullGroups); n != 0 {
			group = state.PaintCullGroups[n-1]
			state.PaintCullGroups[n-1] = nil
			state.PaintCullGroups = state.PaintCullGroups[:n-1]
		} else {
			group = &htmlEntityGroup{}
			group.Bindings = group.first[:0]
		}
		state.EntityGroups[key] = group
	}
	if active := state.EmittingBox; active != nil {
		if role == htmlRoleControl || role == htmlRoleFocusable {
			active.OwnsContext = true
			active.InlineFocus = active.InlineFocus || node != active.Box.Node
		}
		if group.TrackedGeneration == state.RenderGeneration && group.Box != nil && group.Box != active {
			group.Box.SharedRendering, active.SharedRendering = true, true
		}
		if (!state.LocalReconcile && group.TrackedGeneration != state.RenderGeneration) || group.Box != active {
			active.Groups = append(active.Groups, key)
		}
		group.Box, group.TrackedGeneration = active, state.RenderGeneration
	}
	if group.Generation != state.RenderGeneration {
		group.Generation = state.RenderGeneration
		group.Used = 0
	}
	slot := group.Used
	if !state.Reconciling {
		slot = 0
	} else {
		group.Used++
	}
	writer.group, writer.slot = group, slot
	if slot < len(group.Bindings) {
		binding := group.Bindings[slot]
		if world.IsAlive(binding.Entity) {
			writer.entity, writer.oldOptional = binding.Entity, binding.Optional
		}
	}
	if writer.entity != 0 {
		// These links are added after the primitive is emitted and may change when
		// its DOM ancestor becomes or ceases to be a control/editing host.
		world.Discard(writer.entity, ecs.Type[FocusOwner]())
		if htmlfeatures.TextEditing {
			world.Discard(writer.entity, ecs.Type[EditableText]())
		}
		// Routing below claims the existing component if this primitive still
		// scrolls. Discarding it here moves every retained row twice.
		if !state.Reconciling {
			// Event-only emission has no scroll routing pass.
			world.Discard(writer.entity, ecs.Type[ScrollContent]())
		} else if scroll := world.GetMut[ScrollContent](writer.entity); scroll != nil && scroll.Area != 0 {
			scroll.Area = 0
			state.pendingScroll = append(state.pendingScroll, writer.entity)
		}
	}
	return writer
}

func (state *htmlRenderState) finishScrollBindings(world *ecs.World) {
	for _, entity := range state.pendingScroll {
		if content := world.GetRef[ScrollContent](entity); content != nil && content.Area == 0 {
			world.Discard(entity, ecs.Type[ScrollContent]())
		}
	}
	state.pendingScroll = state.pendingScroll[:0]
}

// Each optional component owns one bit in a retained entity binding.
type htmlComponentSlot[T any] uint8

const (
	spriteSlot         htmlComponentSlot[scene.Sprite2D]                          = iota
	spriteLayersSlot   htmlComponentSlot[scene.SpriteLayers2D]                    = iota
	clipRectSlot       htmlComponentSlot[scene.ClipRect2D]                        = iota
	inputTargetSlot    htmlComponentSlot[scene.InputTarget2D]                     = iota
	inputBlockerSlot   htmlComponentSlot[scene.InputBlocker2D]                    = iota
	focusableSlot      htmlComponentSlot[Focusable]                               = iota
	editableSlot       htmlComponentSlot[Editable]                                = iota
	editableNodeSlot   htmlComponentSlot[htmlEditableNodeRef]                     = iota
	controlTextSlot    htmlComponentSlot[ControlText]                             = iota
	scrollSlot         htmlComponentSlot[scene.UIScroll]                          = iota
	scrollbarSlot      htmlComponentSlot[ScrollbarPart]                           = iota
	clipExemptSlot     htmlComponentSlot[scene.ClipExempt2D]                      = iota
	materialShaderSlot htmlComponentSlot[scene.Shader[graphics.Material2DShader]] = iota
)

func (slot htmlComponentSlot[T]) mask() uint16 { return 1 << slot }

func (writer *htmlEntityWriter) putOptional[T any](slot htmlComponentSlot[T], value T) {
	writer.optional |= slot.mask()
	writer.putHTML(value)
}

// putTextField updates authored configuration while retaining native interaction
// state. Fields retired by a display change move back from the document here.
func (writer *htmlEntityWriter) putTextField(value, placeholder string, maxLength int, password, editable bool) {
	field, present := writer.world.Get[textfield.Field](writer.entity)
	if !present {
		field, present = writer.state.DetachedFields[writer.node]
		delete(writer.state.DetachedFields, writer.node)
	}
	dirty, _ := writer.node.States.Get(element.StateDirtyValue)
	if !present || (editable || !dirty) && field.Buffer == nil && field.Value != value {
		field.SetValue(value)
		field.CommittedValue = value
	}
	if !present {
		field.Caret = field.Text().Runes()
		field.Anchor = field.Caret
	}
	field.Placeholder, field.Password, field.MaxRunes = placeholder, password, maxLength
	writer.putHTML(field)
}

// The generic writer uses ordinary bundles only for new entities. Updating a
// retained primitive does not box every component in a freshly allocated bundle.
func (writer *htmlEntityWriter) putHTML[T any](value T) {
	if writer.entity == 0 {
		writer.spawnBundle().Put(value)
		return
	}
	_ = writer.world.Insert(writer.entity, value)
}

// Allocate only for the dynamic spawn path. Retained entities and typed
// paint spawners never need this bundle.
//
//go:noinline
func (writer *htmlEntityWriter) spawnBundle() *ecs.Bundle {
	if writer.capacity != 0 {
		writer.bundle = ecs.NewBundle(writer.capacity)
		writer.capacity = 0
	}
	return &writer.bundle
}

// The layout engine authors every primitive's local placement. Input and global
// transform systems own their live state after the primitive is first emitted.
func (writer *htmlEntityWriter) putPlacement(parent ecs.Entity, x, y float32, stack int, visible bool) {
	transform := scene.UITransformFromXY(x, y)
	visibility := scene.Visibility{Visible: visible}
	order := scene.UIStackIndex(stack)
	link := scene.Parent{Entity: parent}
	if writer.entity == 0 {
		bundle := writer.spawnBundle()
		bundle.Put(transform)
		bundle.Put(scene.UIGlobalTransform{})
		bundle.Put(visibility)
		bundle.Put(scene.AnchorTopLeft)
		bundle.Put(order)
		bundle.Put(link)
		return
	}
	world, entity := writer.world, writer.entity
	_ = world.Insert(entity, transform)
	if !world.Has[scene.UIGlobalTransform](entity) {
		_ = world.Insert(entity, scene.UIGlobalTransform{})
	}
	_ = world.Insert(entity, visibility)
	_ = world.Insert(entity, scene.AnchorTopLeft)
	_ = world.Insert(entity, order)
	_ = world.Insert(entity, link)
}

func (writer *htmlEntityWriter) ensureComponent[T any]() {
	if writer.entity == 0 || !writer.world.Has[T](writer.entity) {
		var value T
		writer.putHTML(value)
	}
}

func (writer *htmlEntityWriter) putScroll(next scene.UIScroll) {
	if writer.entity != 0 {
		if old, ok := writer.world.Get[scene.UIScroll](writer.entity); ok {
			old.ViewportSize, old.ContentSize = next.ViewportSize, next.ContentSize
			old.Horizontal, old.Vertical = next.Horizontal, next.Vertical
			old.ScrollbarOverlay, old.ScrollbarSize = next.ScrollbarOverlay, next.ScrollbarSize
			old.ScrollbarMinThumbSize = next.ScrollbarMinThumbSize
			old.ConsumeWheel, old.DisableInput = next.ConsumeWheel, next.DisableInput
			old.Position[0] = min(max(old.Position[0], -max(next.ContentSize[0]-next.ViewportSize[0], 0)), 0)
			old.Position[1] = min(max(old.Position[1], -max(next.ContentSize[1]-next.ViewportSize[1], 0)), 0)
			next = old
		}
	}
	writer.putOptional(scrollSlot, next)
}

// Placement is written from layout on each emission. Reapply external offsets
// and CSS transforms to this fresh local position, including on retained rows.
func (writer *htmlEntityWriter) child() htmlChild {
	return htmlChild{Owner: writer.owner, Node: writer.node, role: writer.role, composite: writer.composite}
}

func (writer *htmlEntityWriter) putText(next *scene.Text2D) {
	old := writer.world.GetMut[scene.Text2D](writer.entity)
	if old == nil {
		writer.putHTML(*next)
		return
	}
	// Update only layout-owned fields. The widget keeps its wrapping settings
	// and the renderer keeps its glyph and layout caches in place.
	old.Value, old.Font, old.FontSize, old.DPI = next.Value, next.Font, next.FontSize, next.DPI
	old.MaxWidth, old.LineHeight, old.Color = next.MaxWidth, next.LineHeight, next.Color
	old.Alpha, old.LCD = next.Alpha, next.LCD
	old.TabWidth = next.TabWidth
	old.Prelayout = next.Prelayout
}

// Resolve the ECS type only when its component is removed.
var htmlOptionalTypes = [...]func() ecs.ComponentType{
	spriteSlot:         ecs.Type[scene.Sprite2D],
	spriteLayersSlot:   ecs.Type[scene.SpriteLayers2D],
	clipRectSlot:       ecs.Type[scene.ClipRect2D],
	inputTargetSlot:    ecs.Type[scene.InputTarget2D],
	inputBlockerSlot:   ecs.Type[scene.InputBlocker2D],
	focusableSlot:      ecs.Type[Focusable],
	editableSlot:       ecs.Type[Editable],
	editableNodeSlot:   ecs.Type[htmlEditableNodeRef],
	controlTextSlot:    ecs.Type[ControlText],
	scrollSlot:         ecs.Type[scene.UIScroll],
	scrollbarSlot:      ecs.Type[ScrollbarPart],
	clipExemptSlot:     ecs.Type[scene.ClipExempt2D],
	materialShaderSlot: ecs.Type[scene.Shader[graphics.Material2DShader]],
}

func (writer *htmlEntityWriter) removeMissingHTML() {
	removed := writer.oldOptional &^ writer.optional
	if removed == 0 {
		return
	}
	if removed&(removed-1) == 0 {
		writer.world.Discard(writer.entity, htmlOptionalTypes[bits.TrailingZeros16(removed)]())
		return
	}
	// Reuse one migration per observed combination across surfaces in this world.
	removals := writer.world.FrameValue[htmlEntityWriter, map[uint16]ecs.PreparedRemoval]()
	removal, ok := (*removals)[removed]
	if !ok {
		var types [len(htmlOptionalTypes)]ecs.ComponentType
		n := 0
		for mask := removed; mask != 0; mask &= mask - 1 {
			types[n] = htmlOptionalTypes[bits.TrailingZeros16(mask)]()
			n++
		}
		removal = writer.world.PrepareRemoval(types[:n]...)
		if *removals == nil {
			*removals = make(map[uint16]ecs.PreparedRemoval)
		}
		(*removals)[removed] = removal
	}
	removal.Apply(writer.entity)
}

func (writer *htmlEntityWriter) finish() ecs.Entity {
	writer.putHTML(writer.child())
	if writer.entity == 0 {
		return writer.finishSpawn(writer.world.Spawn(writer.bundle))
	}
	writer.removeMissingHTML()
	writer.state.SyncStats.Reused++
	return writer.bind(false)
}

func (writer *htmlEntityWriter) finishSpawn(entity ecs.Entity) ecs.Entity {
	writer.entity = entity
	writer.state.SyncStats.Spawned++
	return writer.bind(true)
}

func (writer *htmlEntityWriter) bind(fresh bool) ecs.Entity {
	binding := htmlEntityBinding{writer.entity, writer.optional}
	if writer.slot == len(writer.group.Bindings) {
		writer.group.Bindings = append(writer.group.Bindings, binding)
	} else {
		writer.group.Bindings[writer.slot] = binding
	}
	state := writer.state
	if sprite := writer.world.GetRef[scene.Sprite2D](writer.entity); sprite != nil {
		state.Textures.bind(writer.entity, sprite.Texture)
	} else {
		state.Textures.bind(writer.entity, nil)
	}
	if state.RenderNodes == nil {
		state.RenderNodes = make(map[*uinode.Node]*htmlNodeRendering)
	}
	rendered := state.RenderNodes[writer.node]
	if rendered == nil {
		if len(state.PaintCullNodes) == 0 && len(state.RenderNodes) >= 8 {
			block := new([16]htmlNodeRendering)
			state.PaintCullNodes = slices.Grow(state.PaintCullNodes, len(block))
			for i := range block {
				block[i].Entities = block[i].first[:0]
				state.PaintCullNodes = append(state.PaintCullNodes, &block[i])
			}
		}
		if n := len(state.PaintCullNodes); n != 0 {
			rendered = state.PaintCullNodes[n-1]
			state.PaintCullNodes[n-1] = nil
			state.PaintCullNodes = state.PaintCullNodes[:n-1]
		} else {
			rendered = &htmlNodeRendering{}
			rendered.Entities = rendered.first[:0]
		}
		state.RenderNodes[writer.node] = rendered
	}
	if active := state.EmittingBox; active != nil {
		if rendered.Generation == state.RenderGeneration && rendered.Box != nil && rendered.Box != active {
			rendered.Box.SharedRendering, active.SharedRendering = true, true
		}
		rendered.Box = active
	}
	if rendered.Generation != state.RenderGeneration {
		rendered.Generation = state.RenderGeneration
		rendered.Entities = rendered.Entities[:0]
	}
	if state.Reconciling || fresh {
		rendered.Entities = append(rendered.Entities, writer.entity)
	}
	if computed := state.Styles[writer.node]; computed != nil {
		syncHTMLPointerEvents(writer.world, writer.entity, writer.node, computed, state.Key.PassThrough)
		syncHTMLCSSVisibility(writer.world, writer.entity, writer.role == htmlRoleOverflow || writer.composite, computed)
		syncHTMLNodeTransform(writer.world, state, writer.entity, writer.node, computed)
	}
	return writer.entity
}

func htmlEntityNode(world *ecs.World, entity ecs.Entity) *uinode.Node {
	child, _ := world.Get[htmlChild](entity)
	return child.Node
}

func (state *htmlPaintState) retireRenderNode(node *uinode.Node, rendered *htmlNodeRendering) {
	delete(state.RenderNodes, node)
	entities := rendered.Entities
	*rendered = htmlNodeRendering{}
	if len(state.PaintCullNodes) < 128 && cap(entities) <= 8 {
		rendered.Entities = entities[:0]
		state.PaintCullNodes = append(state.PaintCullNodes, rendered)
	}
}

func finishHTMLReconcile(world *ecs.World, state *htmlRenderState) {
	for key, group := range state.EntityGroups {
		trimHTMLGroup(world, state, key, group)
	}
	for node, rendered := range state.RenderNodes {
		if rendered.Generation != state.RenderGeneration {
			state.retireRenderNode(node, rendered)
		}
	}
	for node, rendered := range state.BoxRenderings {
		if rendered.Generation != state.RenderGeneration {
			removeHTMLPaintListBox(state, rendered)
			delete(state.BoxRenderings, node)
			delete(state.Textures.rasters, node)
		}
	}
	for node := range state.Textures.rasters {
		if state.BoxRenderings[node] == nil {
			delete(state.Textures.rasters, node)
		}
	}
	state.Reconciling = false
	state.Textures.sweep()
}

// Retire slots not emitted this generation, for either a local box or full pass.
func trimHTMLGroup(world *ecs.World, state *htmlRenderState, key htmlRenderIdentity, group *htmlEntityGroup) int {
	used := group.Used
	if group.Generation != state.RenderGeneration {
		used = 0
	}
	for _, binding := range group.Bindings[used:] {
		state.Textures.bind(binding.Entity, nil)
		if htmlfeatures.TextEditing {
			parkHTMLField(world, state, key, binding.Entity)
		}
		if world.Despawn(binding.Entity) {
			state.SyncStats.Despawned++
		}
	}
	clear(group.Bindings[used:])
	group.Bindings = group.Bindings[:used]
	if used == 0 {
		if state.LocalReconcile {
			if key.Role == htmlRoleFocusable {
				removeHTMLFocusTarget(state, key.Node)
			}
		}
		delete(state.EntityGroups, key)
		bindings := group.Bindings
		*group = htmlEntityGroup{}
		if len(state.PaintCullGroups) < 128 && cap(bindings) <= 8 {
			group.Bindings = bindings
			state.PaintCullGroups = append(state.PaintCullGroups, group)
		}
	}
	return used
}

// Park the field only while its logical node is still part of this document.
func parkHTMLField(world *ecs.World, state *htmlRenderState, key htmlRenderIdentity, entity ecs.Entity) {
	if key.Role != htmlRoleControl && key.Role != htmlRoleFocusable {
		return
	}
	field, ok := world.Get[textfield.Field](entity)
	if !ok || !key.Node.Within(state.Root) {
		return
	}
	if key.Role == htmlRoleControl {
		kind, _ := key.Node.Attr("type")
		if kind != key.Variant || !isHTMLEditableControlNode(key.Node) {
			return
		}
	} else if !element.IsEditingHost(key.Node) {
		return
	}
	field.Focused, field.Selecting, field.Composition = false, false, ""
	if state.DetachedFields == nil {
		state.DetachedFields = make(map[*uinode.Node]textfield.Field)
	}
	state.DetachedFields[key.Node] = field
}
