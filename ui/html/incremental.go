package html

import (
	"strings"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/html/element"
	"github.com/onix-engine/onix/html/layout"
	uinode "github.com/onix-engine/onix/scene/node"
)

type htmlMutation uint8

const (
	htmlMutationStyle htmlMutation = 1 << iota
	htmlMutationContent
	htmlMutationStructure
	htmlMutationText
	htmlMutationDefinitions
	htmlMutationAttribute
	htmlMutationEvent
)

// Event-only updates keep their existing fast path. Mixed structural updates
// use this marker to distinguish new/removed targets from retained targets.
func (n Node) markEventMutation(state *htmlRenderState) {
	if state.Mutations == nil {
		state.Mutations = make(map[*uinode.Node]htmlMutation)
	}
	state.Mutations[n.node] |= htmlMutationEvent
}

// Counters describe work performed by the last sync, for regression tests and
// benchmarks without timing-dependent assertions.
type htmlSyncStats struct {
	UpdatedControls                                  int
	UpdatedClips, RoutedEntities, ExtentBoxes        int
	Styled, PaintUpdated, Spawned, Despawned, Reused int
	LayoutWork                                       layout.Work
	Layouts                                          int
	ReconciledBoxes, PartialReconciles               int
	BindingEntities                                  int
	OrderUpdated                                     int
	OwnerListBoxes                                   int
	PaintCullBoxes                                   int
}

func (n Node) markMutation(kind htmlMutation) {
	state := n.world.GetMut[htmlRenderState](n.owner)
	if state == nil {
		return
	}
	if state.Mutations == nil {
		state.Mutations = make(map[*uinode.Node]htmlMutation)
	}
	state.Mutations[n.node] |= kind
	state.Revision++
	if kind&(htmlMutationContent|htmlMutationDefinitions) != 0 {
		state.StyleCache.InvalidateDefinitions()
	}
	if kind&htmlMutationStructure != 0 {
		element.SynchronizeSelectChildren(n.node)
		state.IndexDirty = true
	}
}

// Structure mutations are rooted at the parent whose child list changes. This
// includes its :empty state and all positional selectors on surviving children.
// Inspect removed subtrees before detaching them so document-wide SVG resources
// are invalidated even when their defining nodes no longer belong to the DOM.
func (n Node) structureMutationKind(changed *uinode.Node) htmlMutation {
	for ancestor := n.node; ancestor != nil; ancestor = ancestor.Parent {
		if htmlDefinesFilter(ancestor) {
			return htmlMutationStructure | htmlMutationDefinitions
		}
	}
	if changed != nil && htmlSubtreeDefinesFilter(changed) {
		return htmlMutationStructure | htmlMutationDefinitions
	}
	return htmlMutationStructure
}

// Classify resources while detaching the direct children, sharing the traversal
// used by Clear and structural SetText instead of scanning the parent twice.
func (n Node) detachChildrenMutationKind() htmlMutation {
	kind := n.structureMutationKind(nil)
	state := n.world.GetMut[htmlRenderState](n.owner)
	n.node.KeepChildren(func(child *uinode.Node) bool {
		state.trackDetached(child)
		if kind&htmlMutationDefinitions == 0 && htmlSubtreeDefinesFilter(child) {
			kind |= htmlMutationDefinitions
		}
		return false
	})
	return kind
}

// Defer retirement until synchronization: a removed subtree may have been
// reattached elsewhere in the same frame. Appends and reorders need no sweep.
func (state *htmlRenderState) trackDetached(node *uinode.Node) {
	if state != nil && state.Styles != nil {
		state.DetachedRoots = append(state.DetachedRoots, node)
	}
}

func (state *htmlRenderState) pruneDetached() {
	for _, root := range state.DetachedRoots {
		if !root.Within(state.Root) {
			walkHTMLDocument(root, state.retireNode)
		}
	}
	state.DetachedRetention.Record(len(state.DetachedRoots))
	clear(state.DetachedRoots)
	state.DetachedRoots = state.DetachedRetention.Trim(state.DetachedRoots[:0], 64)
}

func (state *htmlRenderState) retireNode(node *uinode.Node) {
	delete(state.Styles, node)
	removeHTMLNodeAnimation(state, node)
	delete(state.AnimationBaselines, node)
	delete(state.OverflowRoutes, node)
}

func htmlDefinesFilter(node *uinode.Node) bool {
	return node.Type == uinode.ElementNode && strings.EqualFold(node.Data, "filter")
}

func htmlSubtreeDefinesFilter(node *uinode.Node) bool {
	if htmlDefinesFilter(node) {
		return true
	}
	for _, child := range node.Children {
		if htmlSubtreeDefinesFilter(child) {
			return true
		}
	}
	return false
}

func (n Node) markAttributeDirty(name string) {
	// These attributes only affect selector matching/cascade. Other attributes
	// may also change native controls, image sources or intrinsic measurements.
	switch name {
	case "class", "style", "title", "role":
		n.markMutation(htmlMutationStyle)
	case "id", "src", "alt", "hidden":
		kind := htmlMutationAttribute
		for ancestor := n.node; ancestor != nil; ancestor = ancestor.Parent {
			if htmlDefinesFilter(ancestor) {
				kind |= htmlMutationDefinitions
				break
			}
		}
		n.markMutation(kind)
	default:
		if name == "type" && n.node.Data == "button" {
			n.markMutation(htmlMutationAttribute)
		} else if strings.HasPrefix(name, "aria-") || strings.HasPrefix(name, "data-") {
			n.markMutation(htmlMutationStyle)
		} else {
			n.markMutation(htmlMutationContent)
		}
	}
	if name == "id" {
		if state := n.world.GetMut[htmlRenderState](n.owner); state != nil {
			state.IndexDirty = true
		}
	}
}

func syncHTMLDocumentIndex(state *htmlRenderState) {
	state.resetNodeIndex()
	var order uint32
	var visit func(*uinode.Node)
	visit = func(node *uinode.Node) {
		if node == nil {
			return
		}
		node.Order = order
		order++
		state.indexNode(node)
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(state.Root)
	state.IndexDirty = false
}

// DOM mutations and live form changes must invalidate the same selector matches.
type htmlStyleScope uint8

const (
	styleSubtree htmlStyleScope = iota
	styleSiblings
	styleDocument
)

func (state *htmlRenderState) styleScope() htmlStyleScope {
	if state.StyleCache.NeedsDocumentStyle(state.Stylesheet) {
		return styleDocument
	}
	if state.StyleCache.NeedsSiblingStyle(state.Stylesheet) {
		return styleSiblings
	}
	return styleSubtree
}

func (scope htmlStyleScope) root(document, node *uinode.Node, kind htmlMutation) *uinode.Node {
	if scope == styleDocument || node == document || node.Data == "html" || kind&(htmlMutationContent|htmlMutationDefinitions) != 0 {
		return document
	}
	if scope == styleSiblings && node.Parent != nil && kind&(htmlMutationStyle|htmlMutationStructure|htmlMutationText|htmlMutationAttribute) != 0 {
		return node.Parent
	}
	return node
}

// A live control update affects one control or a pair of radio buttons.
// Keep this separate from the original nodes that need their visuals updated.
func (state *htmlRenderState) controlStyleRoots(nodes, dst []*uinode.Node) []*uinode.Node {
	scope := state.styleScope()
	for _, node := range nodes {
		root := scope.root(state.Root, node, htmlMutationAttribute)
		if root == state.Root {
			return append(dst[:0], root)
		}
		if len(dst) > 0 {
			if root.Within(dst[0]) {
				return dst
			}
			if dst[0].Within(root) {
				return append(dst[:0], root)
			}
		}
		dst = append(dst, root)
	}
	return dst
}

func prepareHTMLMutationRoots(state *htmlRenderState) bool {
	clear(state.MutationRoots)
	state.MutationRoots = state.MutationRoots[:0]
	if state.MutationRootSet == nil {
		state.MutationRootSet = make(map[*uinode.Node]struct{})
	}
	defer clear(state.MutationRootSet)
	defer state.NodeFlags.clear()
	defer state.NodeAncestors.clear()
	withinDocument := func(node *uinode.Node, inside bool) bool { return inside || node == state.Root }
	scope := state.styleScope()
	document := scope == styleDocument
	layoutDirty := false
	for node, kind := range state.Mutations {
		if kind&(htmlMutationContent|htmlMutationStructure|htmlMutationText|htmlMutationAttribute) != 0 {
			state.LayoutNodes = append(state.LayoutNodes, node)
		}
		state.LayoutTopology = state.LayoutTopology || kind&htmlMutationStructure != 0
		if kind&(htmlMutationText|htmlMutationStructure|htmlMutationAttribute) != 0 {
			layoutDirty = true
		}
		if kind&(htmlMutationContent|htmlMutationDefinitions) != 0 {
			layoutDirty = true
		}
		if document {
			continue
		}
		mutationRoot := scope.root(state.Root, node, kind)
		if mutationRoot == state.Root {
			document = true
			continue
		}
		if !state.NodeFlags.resolve(node, htmlNodeParent, withinDocument) {
			continue
		}
		state.MutationRootSet[mutationRoot] = struct{}{}
	}
	if document {
		state.MutationRoots = append(state.MutationRoots, state.Root)
		return layoutDirty
	}
	selectedAncestor := func(node, ancestor *uinode.Node) *uinode.Node {
		if _, selected := state.MutationRootSet[node]; selected {
			return node
		}
		return ancestor
	}
	// All candidates are known before coverage is resolved, so map iteration
	// order cannot cause a subtree to be restyled twice.
	for node := range state.MutationRootSet {
		if state.NodeAncestors.resolve(node.Parent, htmlNodeParent, selectedAncestor) == nil {
			state.MutationRoots = append(state.MutationRoots, node)
		}
	}
	return layoutDirty
}

// Each producer releases its consumed change batch after a successful sync.
func clearHTMLMutations(state *htmlRenderState) {
	state.htmlDocumentState.consumeMutations()
	state.htmlLayoutState.consumeInvalidations()
	state.htmlStyleState.consumeChanges()
}

func sameHTMLRenderEnvironment(left, right htmlRenderKey) bool {
	left.Revision, right.Revision = 0, 0
	left.EventRevision, right.EventRevision = 0, 0
	return left == right
}

// Track surfaces rather than scanning every generated primitive for orphans.
type htmlSurfaceOwners struct {
	Children     map[ecs.Entity][]ecs.Entity
	restyleInput htmlInputRestyle
}

func htmlOwners(world *ecs.World) *htmlSurfaceOwners {
	owners, ok := world.GetResource[*htmlSurfaceOwners]()
	if !ok {
		owners = &htmlSurfaceOwners{Children: make(map[ecs.Entity][]ecs.Entity), restyleInput: recomputeHTMLStyles}
		world.InsertResource(owners)
		world.OnComponentRemove[htmlRenderState](cleanupHTMLTextures)
		world.OnComponentRemove[Surface](cleanupHTMLSurface)
	}
	return owners
}

func syncHTMLVisibility(world *ecs.World, owner ecs.Entity, state *htmlRenderState) {
	visible := htmlVisible(world, owner)
	if !state.VisibilityKnown || state.Visible != visible {
		setHTMLChildrenVisible(world, state, state.Children, visible)
		state.Visible, state.VisibilityKnown = visible, true
	}
}
