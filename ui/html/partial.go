package html

import (
	"cmp"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/html/element"
	"github.com/onix-engine/onix/html/layout"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/internal/smallsort"
	uinode "github.com/onix-engine/onix/scene/node"
	onixtext "github.com/onix-engine/onix/text"
)

// A box owns only the primitives it emits, excluding its child boxes. This
// index lets local updates retire missing fragments without sweeping all groups.
type htmlBoxRendering struct {
	clipWindow           *htmlBoxPaintClip
	Input                *htmlBoxInput
	ownInput             *htmlBoxInput
	Effects              *htmlBoxEffects
	PaintBand            *htmlPaintBand
	Box                  *layout.Box
	Overflow             *htmlOverflowClipBinding
	Parent               *layout.Box
	ContextParent        *htmlBoxRendering
	Groups               []htmlRenderIdentity
	Entities             []ecs.Entity
	ZIndex               float64
	ExtentRect           layout.Rect
	Generation           uint64
	OwnerEnd             int
	OwnerStart           int
	GeometryHash         uint64
	Depth                int
	StyleGeneration      uint64
	PaintEnd             int
	Stack                int
	Order                uint32
	PaintSlot            uint32
	OverflowX, OverflowY htmlOverflowMode
	Visible              bool
	SharedRendering      bool
	ClipMoved            bool
	OwnerReordered       bool
	CompositeRoot        bool
	CullChanged          bool
	ExtentDirty          bool
	Retiring             bool
	PaintDirty           bool
	OwnsContext          bool
	InlineFocus          bool
	Queued               bool
	ClipChanged          bool
	StackChanged         bool
	Composite            bool
	Expanded             bool
	ZIndexSpecified      bool
}

// Descendants share their inherited input context. Only boxes that change the
// context own storage; keep that storage for allocation-free later updates.
type htmlBoxInput struct {
	ControlRect         layout.Rect
	Control, FocusOwner ecs.Entity
}

type htmlBoxEffects struct {
	Paint, Composite layout.Rect
}

func (rendered *htmlBoxRendering) inputContext() htmlBoxInput {
	if rendered != nil && rendered.Input != nil {
		return *rendered.Input
	}
	return htmlBoxInput{}
}

func (rendered *htmlBoxRendering) setInputContext(inherited *htmlBoxInput, value htmlBoxInput) {
	switch {
	case value.Control == 0 && value.FocusOwner == 0:
		rendered.Input = nil
	case inherited != nil && *inherited == value:
		rendered.Input = inherited
	default:
		if rendered.ownInput == nil {
			rendered.ownInput = &htmlBoxInput{}
		}
		*rendered.ownInput = value
		rendered.Input = rendered.ownInput
	}
}

func (rendered *htmlBoxRendering) paintBounds() layout.Rect {
	if rendered.Effects != nil {
		return rendered.Effects.Paint
	}
	return rendered.Box.BorderBox()
}

func (rendered *htmlBoxRendering) setPaintBounds(bounds layout.Rect) {
	if rendered.Effects == nil && bounds == rendered.Box.BorderBox() {
		return
	}
	if rendered.Effects == nil {
		rendered.Effects = &htmlBoxEffects{}
	}
	rendered.Effects.Paint = bounds
}

func (rendered *htmlBoxRendering) setCompositeBounds(bounds layout.Rect) {
	if rendered.Effects == nil {
		rendered.Effects = &htmlBoxEffects{Paint: rendered.Box.BorderBox()}
	}
	rendered.Effects.Composite = bounds
}

// Full emission starts a new membership generation without clearing a second
// node index. Local emission keeps unvisited boxes from earlier generations.
func (state *htmlPaintState) boxForNode(node *uinode.Node) *layout.Box {
	rendered := state.BoxRenderings[node]
	if rendered == nil || state.Reconciling && !state.LocalReconcile && rendered.Generation != state.RenderGeneration {
		return nil
	}
	return rendered.Box
}

func beginHTMLBoxRendering(state *htmlRenderState, box *layout.Box, inheritedControl, inheritedFocus ecs.Entity) *htmlBoxRendering {
	if state.BoxRenderings == nil {
		state.BoxRenderings = make(map[*uinode.Node]*htmlBoxRendering)
	}
	rendered := state.BoxRenderings[box.Node]
	if rendered == nil {
		rendered = &htmlBoxRendering{}
		state.BoxRenderings[box.Node] = rendered
	}
	if !state.LocalReconcile {
		clear(rendered.Groups)
		rendered.Groups = rendered.Groups[:0]
		rendered.Box, rendered.Parent = box, box.Parent
		rendered.ZIndex, rendered.ZIndexSpecified = box.Style.ZIndex.Number, box.Style.ZIndex.Kind == style.ValueNumber
		rendered.OverflowX, rendered.OverflowY = htmlOverflowModeFor(box.Style.OverflowX), htmlOverflowModeFor(box.Style.OverflowY)
		rendered.Depth = 0
		rendered.ExtentRect, rendered.ExtentDirty = box.BorderBox(), false
		if box.Parent != nil {
			rendered.Depth = state.BoxRenderings[box.Parent.Node].Depth + 1
		}
		rendered.SharedRendering = false
	}
	rendered.Generation = state.RenderGeneration
	rendered.Order = box.Node.Order
	if len(box.Children) < htmlPaintBandMinRows {
		rendered.PaintBand = nil
	}
	rendered.GeometryHash = box.OwnGeometryHash()
	rendered.Visible = htmlStyleVisible(box.Style)
	rendered.OwnsContext = false
	rendered.InlineFocus = false
	rendered.ContextParent = nil
	if inheritedControl != 0 || inheritedFocus != 0 {
		rendered.ContextParent = state.BoxRenderings[box.Parent.Node]
	}
	state.EmittingBox = rendered
	state.SyncStats.ReconciledBoxes++
	return rendered
}

func queueHTMLBox(state *htmlRenderState, box *layout.Box) bool {
	return queueHTMLRendering(state, box, state.BoxRenderings[box.Node])
}

func queueHTMLRendering(state *htmlRenderState, box *layout.Box, rendered *htmlBoxRendering) bool {
	if rendered == nil || rendered.SharedRendering || rendered.Composite || rendered.Box != box {
		return false
	}
	rendered.PaintDirty = true
	if rendered.Queued {
		return true
	}
	previous := rendered.Overflow
	exists := previous != nil
	rect := box.PaddingBox()
	rendered.Queued = true
	rendered.StackChanged = rendered.ZIndex != box.Style.ZIndex.Number || rendered.ZIndexSpecified != (box.Style.ZIndex.Kind == style.ValueNumber)
	// Mode and parent changes invalidate routes even when descendant geometry stays equal.
	rendered.ClipChanged = rendered.Parent != box.Parent || exists != htmlBoxNeedsOverflowClip(state, box) || rendered.OverflowX != htmlOverflowModeFor(box.Style.OverflowX) || rendered.OverflowY != htmlOverflowModeFor(box.Style.OverflowY)
	rendered.ClipMoved = exists && (previous.rect.X != rect.X || previous.rect.Y != rect.Y)
	state.RenderQueue = append(state.RenderQueue, rendered)
	if rendered.OverflowX.clips() != htmlOverflowClipsAxis(box.Style.OverflowX) || rendered.OverflowY.clips() != htmlOverflowClipsAxis(box.Style.OverflowY) {
		for parent := box.Parent; parent != nil; parent = parent.Parent {
			ancestor := state.BoxRenderings[parent.Node]
			if !queueHTMLRendering(state, parent, ancestor) {
				return false
			}
			ancestor.ExtentDirty = true
		}
	}
	return true
}

// Reflow can visit unchanged siblings in flex layouts. Keep them in the
// extent pass without resetting their controls or expanding their contexts.
func queueHTMLLayoutBox(state *htmlRenderState, box *layout.Box) bool {
	rendered := state.BoxRenderings[box.Node]
	queued := rendered != nil && rendered.Queued
	if !queueHTMLRendering(state, box, rendered) {
		return false
	}
	// Inline fragments can change the scroll range inside a fixed border box.
	if rendered.GeometryHash != box.OwnGeometryHash() {
		rendered.ExtentDirty = true
	} else if !queued && !rendered.ClipChanged && !rendered.ClipMoved && !rendered.StackChanged && rendered.Parent == box.Parent {
		rendered.PaintDirty = false
	}
	return true
}

// Partial reconciliation updates painted boxes and stable clip/event contexts.
// Structural changes preflight retained ownership; unsupported topology and
// shared primitive ownership retain the full path.
func reconcileHTMLPartial(world *ecs.World, owner ecs.Entity, state *htmlRenderState, needsLayout bool, fontValue, boldFont *onixtext.Font, dpi float64, stackIndex int, passThrough, visible bool) bool {
	if !state.PartialValid {
		return state.fallback(FallbackRetained)
	}
	if !state.VisibilityKnown || state.Visible != visible {
		return state.fallback(FallbackVisibility)
	}
	structure := false
	for node, kind := range state.Mutations {
		structure = structure || kind&htmlMutationStructure != 0
		// New and detached nodes are handled by structural preflight. Only
		// changes to retained native-control/event contracts need the full path.
		if kind&(htmlMutationContent|htmlMutationAttribute|htmlMutationEvent) != 0 && node.Within(state.Root) && (state.BoxRenderings[node] != nil || state.RenderNodes[node] != nil) {
			return state.fallback(FallbackContract)
		}
	}
	// Actual topology changes require structural ownership preflight.
	// CSS order uses the existing box tree and the ordinary local queue.
	structure = structure || state.LayoutTopology
	defer func() {
		for index, removed := range state.RemovedBoxes {
			removed.Retiring = false
			state.RemovedBoxes[index] = nil
		}
		state.RemovedBoxes = state.RemovedBoxes[:0]
		for _, rendered := range state.RenderQueue {
			rendered.PaintDirty = false
			rendered.Queued, rendered.StackChanged = false, false
			rendered.ClipMoved, rendered.ClipChanged, rendered.Expanded = false, false, false
			rendered.ExtentDirty = false
		}
		clear(state.RenderQueue)
		state.RenderQueue = state.RenderQueue[:0]
	}()
	if structure && !prepareHTMLStructure(state, state.LayoutCache.Root) {
		return state.fallback(FallbackStructure)
	}
	// A first offset or external scroll can expose previously culled paint
	// without changing layout. Refresh only newly movable subtrees.
	if state.PendingBindings {
		for box := range state.PaintBindingRoots {
			rendered := state.BoxRenderings[box.Node]
			if rendered != nil && !rendered.paintClip().outer.unbounded &&
				(!queueHTMLBox(state, box) || !queueHTMLContextDescendants(state, rendered)) {
				return state.fallback(FallbackContext)
			}
		}
	}
	if needsLayout {
		for _, box := range state.LayoutCache.Changed {
			if !queueHTMLLayoutBox(state, box) {
				return state.fallback(FallbackBox)
			}
		}
	}
	// Authored control data can change without changing its used geometry
	// (for example, selected options or a textarea's default text).
	for node, kind := range state.Mutations {
		if kind&(htmlMutationContent|htmlMutationAttribute|htmlMutationText|htmlMutationStructure) == 0 || !node.Within(state.Root) {
			continue
		}
		if box := htmlNearestBox(state, node); box != nil && !queueHTMLBox(state, box) {
			state.NodeAncestors.clear()
			return state.fallback(FallbackBox)
		}
	}
	for _, change := range state.StyleChanges {
		if box := htmlNearestBox(state, change.Node); box != nil && !queueHTMLBox(state, box) {
			state.NodeAncestors.clear()
			return state.fallback(FallbackBox)
		}
	}
	state.NodeAncestors.clear()
	clipChanged := false
	// Rebuild the owner of inherited control/focus routes before its users.
	// A focus target unions contributions from the whole owning context.
	for i := 0; i < len(state.RenderQueue); i++ {
		rendered := state.RenderQueue[i]
		if !rendered.PaintDirty {
			continue
		}
		if rendered.Visible != htmlStyleVisible(rendered.Box.Style) && rendered.Parent != nil && htmlOverflowClipsStyle(rendered.Parent.Style) {
			if !queueHTMLBox(state, rendered.Parent) {
				return state.fallback(FallbackContext)
			}
		}
		clipChanged = clipChanged || rendered.ClipChanged
		if rendered.Parent != rendered.Box.Parent {
			// Refresh both former and new context owners before their users.
			if !queueHTMLRetainedContext(state, state.BoxRenderings[rendered.Parent.Node]) || !queueHTMLBox(state, rendered.Box.Parent) {
				return state.fallback(FallbackContext)
			}
		}
		if !structure && rendered.StackChanged && !htmlStackChangedAncestor(state, rendered.Box) && !htmlStackSubtreeIndependent(state, rendered.Box) {
			return state.fallback(FallbackStack)
		}
		if parent := rendered.ContextParent; parent != nil && !queueHTMLRetainedContext(state, parent) {
			return state.fallback(FallbackContext)
		}
		_, focusable := htmlFocusableFromNode(owner, rendered.Box.Node)
		if rendered.OwnsContext || element.IsWidgetControl(rendered.Box.Node) || focusable || rendered.ClipMoved || rendered.ClipChanged || htmlPaintWindowChanged(state, rendered) {
			if !queueHTMLContextDescendants(state, rendered) {
				return state.fallback(FallbackContext)
			}
		}
	}
	// Context owners precede descendants; extents use the reverse order.
	smallsort.SortFunc(state.RenderQueue, func(a, b *htmlBoxRendering) int { return cmp.Compare(a.Depth, b.Depth) })
	// Keep extents current even before the first clip is inserted. A later
	// structural update can reuse an otherwise unchanged subtree's extent.
	if htmlfeatures.Overflow && (needsLayout || clipChanged) {
		for i := len(state.RenderQueue) - 1; i >= 0; i-- {
			rendered := state.RenderQueue[i]
			if structure || rendered.ExtentDirty || rendered.ExtentRect != rendered.Box.BorderBox() {
				previousExtent := state.OverflowExtents[rendered.Box]
				updateHTMLOverflowExtent(state, rendered)
				if previousExtent != state.OverflowExtents[rendered.Box] && htmlOverflowClipsStyle(rendered.Box.Style) {
					rendered.PaintDirty = true
				}
			}
		}
	}
	state.RenderGeneration++
	state.Reconciling, state.LocalReconcile = true, true
	children := state.Children
	ownerMembershipChanged := false
	paintStackChanged := false
	for _, rendered := range state.RenderQueue {
		if !rendered.PaintDirty {
			continue
		}
		delete(state.EventTargets, rendered.Box.Node)
		previousCount := len(rendered.Entities)
		previousStack := rendered.Stack
		state.Children = rendered.Entities[:0]
		var control, focusOwner ecs.Entity
		var controlRect layout.Rect
		if parent := rendered.Box.Parent; parent != nil {
			inherited := state.BoxRenderings[parent.Node]
			context := inherited.inputContext()
			control, focusOwner, controlRect = context.Control, context.FocusOwner, context.ControlRect
		}
		htmlSpawnBoxes(world, owner, state, rendered.Box, fontValue, boldFont, dpi, stackIndex, passThrough, visible, control, focusOwner, controlRect)
		paintStackChanged = paintStackChanged || rendered.Stack != previousStack
		rendered.Entities = state.Children
		ownerMembershipChanged = ownerMembershipChanged || len(rendered.Entities) != previousCount
		if ownerMembershipChanged || rendered.SharedRendering {
			state.OwnerSpansValid = false
		}
	}
	prepareHTMLNodeBindings(world, state)
	if htmlfeatures.Overflow && clipChanged {
		clearHTMLChangedClipRoutes(state)
	}
	// Focus bounds must finish unioning before converting to clip coordinates.
	for _, rendered := range state.RenderQueue {
		if !rendered.PaintDirty {
			continue
		}
		if htmlfeatures.Overflow && (structure || clipChanged || len(state.OverflowBindings) != 0) {
			refreshHTMLBoxOverflow(world, owner, state, rendered, stackIndex, visible)
		}
		finishHTMLBoxReconcile(world, state, rendered)
		applyHTMLNodeBindings(world, state, rendered.Entities)
		if binding := rendered.Overflow; binding != nil {
			applyHTMLNodeBindings(world, state, []ecs.Entity{binding.entity})
		}
	}
	if structure {
		for _, removed := range state.RemovedBoxes {
			removeHTMLPaintListBox(state, removed)
			finishHTMLBoxReconcile(world, state, removed)
			delete(state.BoxRenderings, removed.Box.Node)
			delete(state.EventTargets, removed.Box.Node)
			delete(state.OverflowExtents, removed.Box)
			delete(state.OverflowBindings, removed.Box.Node)
			delete(state.PaintCullOffsets, removed.Box.Node)
			if binding := removed.Overflow; binding != nil {
				delete(state.OverflowEntities, binding.entity)
			}
		}
	}
	state.Children = children
	state.Reconciling, state.LocalReconcile = false, false
	state.EmittingBox = nil
	if structure {
		state.Children = state.Children[:0]
		state.OwnerSpansValid = true
		updateHTMLStackSubtree(world, state, state.LayoutCache.Root, stackIndex, htmlStackContext{}, true)
	} else {
		updateHTMLChangedStackOrders(world, state, stackIndex)
		if clipChanged || paintStackChanged {
			for i := len(state.RenderQueue) - 1; i >= 0; i-- {
				for rendered := state.RenderQueue[i]; rendered != nil; rendered = state.BoxRenderings[rendered.Box.Parent.Node] {
					if !updateHTMLScrollbarPaintOrder(world, state, rendered) || rendered.Box.Parent == nil {
						break
					}
				}
			}
		}
	}
	if !structure {
		if state.SyncStats.Spawned != 0 || state.SyncStats.Despawned != 0 || ownerMembershipChanged {
			rebuildHTMLOwnerList(state)
		} else if len(state.LayoutCache.Reordered) != 0 {
			if state.OwnerSpansValid {
				reorderHTMLOwnerSpans(state)
			} else {
				rebuildHTMLOwnerList(state)
			}
		}
	}
	state.SyncStats.PartialReconciles++
	state.Textures.sweep()
	return true
}

func queueHTMLContextDescendants(state *htmlRenderState, rendered *htmlBoxRendering) bool {
	if rendered.Expanded {
		return true
	}
	rendered.Expanded = true
	for _, child := range rendered.Box.Children {
		if !queueHTMLBox(state, child) || !queueHTMLContextDescendants(state, state.BoxRenderings[child.Node]) {
			return false
		}
	}
	return true
}

func finishHTMLBoxReconcile(world *ecs.World, state *htmlRenderState, rendered *htmlBoxRendering) {
	if rendered.Retiring {
		delete(state.Textures.rasters, rendered.Box.Node)
	}
	rendered.Parent = rendered.Box.Parent
	zIndex := rendered.Box.Style.ZIndex
	rendered.ZIndex, rendered.ZIndexSpecified = zIndex.Number, zIndex.Kind == style.ValueNumber
	rendered.OverflowX, rendered.OverflowY = htmlOverflowModeFor(rendered.Box.Style.OverflowX), htmlOverflowModeFor(rendered.Box.Style.OverflowY)
	live := rendered.Groups[:0]
	for _, key := range rendered.Groups {
		group := state.EntityGroups[key]
		if group == nil || group.Box != rendered {
			continue
		}
		if trimHTMLGroup(world, state, key, group) != 0 {
			live = append(live, key)
		}
		if node := state.RenderNodes[key.Node]; node != nil && node.Generation != state.RenderGeneration {
			state.retireRenderNode(key.Node, node)
		}
	}
	clear(rendered.Groups[len(live):])
	rendered.Groups = live
}

func appendHTMLBoxEntities(state *htmlRenderState, box *layout.Box) {
	if box == nil {
		return
	}
	rendered := state.BoxRenderings[box.Node]
	appendHTMLOwnerEntities(state, rendered)
	for _, child := range box.Children {
		appendHTMLBoxEntities(state, child)
	}
	rendered.OwnerEnd = len(state.Children)
}

// Extents are recomputed only for changed boxes. Layout invalidation includes
// their ancestors, and the queue is processed deepest first.
func updateHTMLOverflowExtent(state *htmlRenderState, rendered *htmlBoxRendering) {
	box := rendered.Box
	extent := htmlOverflowExtent{width: box.ScrollWidth, height: box.ScrollHeight}
	if !state.LayoutCache.ReserveScrollbarSpace {
		r := box.ScrollportBox()
		extent.width, extent.height = box.InlineScrollExtent(r)
		for _, child := range box.Children {
			childExtent := htmlOverflowChildExtent(child, state.OverflowExtents[child])
			childRect := child.BorderBox()
			extent.width = max(extent.width, childRect.X-r.X+childExtent.width)
			extent.height = max(extent.height, childRect.Y-r.Y+childExtent.height)
		}
	}
	border := box.BorderBox()
	if box.Parent != nil && (state.OverflowExtents[box] != extent || rendered.ExtentRect != border) {
		state.BoxRenderings[box.Parent.Node].ExtentDirty = true
	}
	rendered.ExtentRect = border
	state.OverflowExtents[box] = extent
	state.SyncStats.ExtentBoxes++
}

func refreshHTMLBoxOverflow(world *ecs.World, owner ecs.Entity, state *htmlRenderState, rendered *htmlBoxRendering, stackIndex int, visible bool) {
	box := rendered.Box
	var parent *htmlOverflowClipBinding
	for ancestor := box.Parent; ancestor != nil; ancestor = ancestor.Parent {
		if binding, exists := state.OverflowBindings[ancestor.Node]; exists {
			parent = binding
			break
		}
	}
	// Ancestor-owned focus routes are kept unless that clipping context changed.
	setHTMLOverflowRoute(state, box.Node, parent)
	current := parent
	if htmlBoxNeedsOverflowClip(state, box) {
		state.EmittingBox = rendered
		current = emitHTMLOverflowClip(world, owner, state, box, parent, stackIndex, visible)
		state.EmittingBox = nil
	} else if binding := rendered.Overflow; binding != nil {
		delete(state.OverflowBindings, box.Node)
		delete(state.OverflowEntities, binding.entity)
		rendered.Overflow = nil
		state.spareOverflow = binding
		*binding = htmlOverflowClipBinding{parts: binding.parts[:0]}
		// The old overflow group is retired by finishHTMLBoxReconcile.
	}
	if element.IsWidgetControl(box.Node) {
		setHTMLOverflowRoute(state, box.Node, current)
	}
	for _, background := range box.InlineBackgrounds {
		setHTMLOverflowRoute(state, background.Node, current)
	}
	for _, fragment := range box.TextFragments {
		setHTMLOverflowRoute(state, fragment.Node, current)
	}
	for _, fragment := range box.ImageFragments {
		setHTMLOverflowRoute(state, fragment.Node, current)
	}
	for _, fragment := range box.ControlFragments {
		setHTMLOverflowRoute(state, fragment.Node, current)
	}
	routeHTMLOverflowEntities(world, owner, state, rendered.Entities)
	if binding := rendered.Overflow; binding != nil {
		// The clip is stored separately from the paint entities and needs its enclosing route.
		routeHTMLOverflowEntities(world, owner, state, []ecs.Entity{binding.entity})
	}
}

func removeHTMLFocusTarget(state *htmlRenderState, node *uinode.Node) {
	index, exists := state.FocusByNode[node]
	if !exists {
		return
	}
	last := len(state.FocusTargets) - 1
	if index != last {
		state.FocusTargets[index] = state.FocusTargets[last]
		state.FocusByNode[state.FocusTargets[index].Node] = index
	}
	state.FocusTargets[last] = htmlFocusTargetBinding{}
	state.FocusTargets = state.FocusTargets[:last]
	delete(state.FocusByNode, node)
}

func htmlBoxNeedsOverflowClip(state *htmlRenderState, box *layout.Box) bool {
	if !htmlOverflowClipsStyle(box.Style) || htmlNodeHasScrollBinding(state, box.Node) {
		return false
	}
	rect := box.PaddingBox()
	return rect.Width > 0 && rect.Height > 0
}

func setHTMLOverflowRoute(state *htmlRenderState, node *uinode.Node, binding *htmlOverflowClipBinding) {
	if binding == nil {
		delete(state.OverflowRoutes, node)
	} else {
		state.OverflowRoutes[node] = binding
	}
}

// Coalesce changed clip roots so nested transitions clear each DOM subtree
// only once, including inline nodes that no longer emit visible fragments.
func clearHTMLChangedClipRoutes(state *htmlRenderState) {
	defer state.BoxFlags.clear()
	changedAncestor := func(box *layout.Box, covered bool) bool {
		return covered || state.BoxRenderings[box.Node].ClipChanged
	}
	for _, rendered := range state.RenderQueue {
		if !rendered.ClipChanged {
			continue
		}
		if !state.BoxFlags.resolve(rendered.Box.Parent, htmlBoxParent, changedAncestor) {
			clearHTMLOverflowRoutes(state, rendered.Box.Node)
		}
	}
}

func clearHTMLOverflowRoutes(state *htmlRenderState, node *uinode.Node) {
	delete(state.OverflowRoutes, node)
	for _, child := range node.Children {
		clearHTMLOverflowRoutes(state, child)
	}
}

// Former context owners may retire in the same pass as a surviving subtree
// moves. They must be cleaned up, not emitted or expanded via their stale boxes.
func queueHTMLRetainedContext(state *htmlRenderState, rendered *htmlBoxRendering) bool {
	if rendered == nil {
		return false
	}
	if rendered.Retiring {
		return true
	}
	if !queueHTMLBox(state, rendered.Box) {
		return false
	}
	if rendered.Expanded {
		return true
	}
	// An unchanged layout entry may already have been visited. Close its
	// context dependencies now rather than relying on another queue visit.
	if parent := rendered.ContextParent; parent != nil && !queueHTMLRetainedContext(state, parent) {
		return false
	}
	return queueHTMLContextDescendants(state, rendered)
}
