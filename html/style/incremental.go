package style

import (
	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/internal/reuse"
	uinode "github.com/onix-engine/onix/scene/node"
)

func recomputeStyleSubtree(node *uinode.Node, stylesheet *css.Stylesheet, input *css.State, queries *QueryEnvironment, styles Map, definitions filterDefinitions, scratch *cascadeScratch, impact *ChangeImpact) error {
	var parent *ComputedStyle
	hasParent := false
	if node != nil && node.Parent != nil {
		if parentStyle, ok := styles.Get(node.Parent); ok {
			parent = parentStyle
			hasParent = true
		}
	}
	rootFontSize := rootFontSizeForNode(node, styles)
	return computeStyleSubtree(node, parent, hasParent, rootFontSize, stylesheet, input, queries, styles, definitions, scratch, impact)
}

func rootFontSizeForNode(node *uinode.Node, styles Map) float64 {
	for ancestor := node; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.Type == uinode.ElementNode && ancestor.Parent != nil && ancestor.Parent.Type == uinode.DocumentNode {
			if computed, ok := styles.Get(ancestor); ok && computed.FontSize.Kind == ValueLengthPx {
				return computed.FontSize.LengthPx
			}
			break
		}
	}
	return 16
}

func viewportFromQueries(queries *QueryEnvironment) Viewport {
	if queries == nil {
		return Viewport{}
	}
	return queries.Viewport
}

// RecomputeInputState emits changed styles during the input cascade.
// The caller owns and reuses the output slice, as with subtree mutations.
func (cache *MutationCache) RecomputeInputState(root *uinode.Node, stylesheet *css.Stylesheet, viewport Viewport, previous, current *css.State, styles Map, changes *[]NodeChange) (Map, ChangeImpact, error) {
	if styles == nil {
		computed, err := cache.Compute(root, stylesheet, viewport, current, nil)
		return computed, ChangeRebuild, err
	}
	queries := QueryEnvironment{Viewport: viewport, Styles: styles, ContainerMetrics: cache.ContainerMetrics}
	definitions, err := cache.filterDefinitions(root)
	if err != nil {
		return nil, ChangeNone, err
	}
	scratch := cache.acquireScratch(stylesheet, changes)
	defer releaseCascadeScratch(scratch)
	impact := ChangeNone
	err = recomputeInputStateBranch(root, stylesheet, previous, current, &queries, styles, definitions, scratch, &impact)
	return styles, impact, err
}

func (cache *MutationCache) acquireScratch(stylesheet *css.Stylesheet, changes *[]NodeChange) *cascadeScratch {
	scratch := acquireCascadeScratch()
	scratch.compiled = cache.matcher(stylesheet)
	cache.prepareStyleIndex()
	scratch.persistent = &cache.styles
	scratch.changes = changes
	return scratch
}

func recomputeInputStateBranch(node *uinode.Node, stylesheet *css.Stylesheet, previous, current *css.State, queries *QueryEnvironment, styles Map, definitions filterDefinitions, scratch *cascadeScratch, impact *ChangeImpact) error {
	if node == nil {
		return nil
	}
	for ref := range scratch.compiled.candidates(node) {
		if !ref.inputDependent {
			continue
		}
		// Conditions can depend on ancestor sizes. Conservatively recompute when
		// a selector changes, even if its conditional rule is currently inactive.
		if css.Match(ref.selector, node, previous, scratch.matcher) != css.Match(ref.selector, node, current, scratch.matcher) {
			return recomputeStyleSubtree(node, stylesheet, current, queries, styles, definitions, scratch, impact)
		}
	}
	for _, child := range node.Children {
		if err := recomputeInputStateBranch(child, stylesheet, previous, current, queries, styles, definitions, scratch, impact); err != nil {
			return err
		}
	}
	return nil
}

// NodeChange records the result of the cascade, rather than the mutation that
// triggered it. The caller owns and reuses the output slice.
type NodeChange struct {
	Node *uinode.Node
	// Tree changes box membership, order or positioning dependencies.
	Tree bool
	// Reorder means order is the only changed tree property; other non-tree
	// style changes may be present and still require normal layout/paint work.
	Reorder bool
	Impact  ChangeImpact
}

// RecomputeSubtrees updates retained styles and emits changes during
// the same traversal. Roots must be disjoint and belong to the document.
func (cache *MutationCache) RecomputeSubtrees(root *uinode.Node, stylesheet *css.Stylesheet, viewport Viewport, input *css.State, styles Map, roots []*uinode.Node, changes *[]NodeChange) (ChangeImpact, int, error) {
	queries := QueryEnvironment{Viewport: viewport, Styles: styles, ContainerMetrics: cache.ContainerMetrics}
	definitions, err := cache.filterDefinitions(root)
	if err != nil {
		return ChangeNone, 0, err
	}
	scratch := cache.acquireScratch(stylesheet, changes)
	defer releaseCascadeScratch(scratch)
	impact := ChangeNone
	for _, node := range roots {
		if err := recomputeStyleSubtree(node, stylesheet, input, &queries, styles, definitions, scratch, &impact); err != nil {
			return impact, scratch.visited, err
		}
	}
	return impact, scratch.visited, nil
}

// NeedsDocumentStyle reports dependencies which cannot be bounded to a
// changed attribute's descendant branch. Unknown pseudo classes are deliberately
// conservative so extending the selector engine cannot silently stale styles.
func (cache *MutationCache) NeedsDocumentStyle(stylesheet *css.Stylesheet) bool {
	compiled := cache.matcher(stylesheet)
	return compiled != nil && compiled.documentMutation
}

func (cache *MutationCache) NeedsSiblingStyle(stylesheet *css.Stylesheet) bool {
	compiled := cache.matcher(stylesheet)
	return compiled != nil && compiled.siblingMutation
}

// MutationCache retains document resources across full and partial updates. DOM
// content/attribute changes other than class/style must invalidate definitions.
type MutationCache struct {
	root              *uinode.Node
	definitions       filterDefinitions
	stylesheet        *css.Stylesheet
	compiled          *compiledStylesheet
	ContainerMetrics  map[*uinode.Node]ContainerMetrics
	previous          Map
	styles            styleIndex
	previousRetention reuse.MapRetention
}

const maxDocumentStyleInterned = 2048

func (cache *MutationCache) prepareStyleIndex() {
	cache.styles.limit = maxDocumentStyleInterned
	if cache.styles.used >= maxDocumentStyleInterned {
		cache.styles.reset()
	}
}

func (cache *MutationCache) InvalidateDefinitions() { cache.root = nil; cache.definitions = nil }

func (cache *MutationCache) filterDefinitions(root *uinode.Node) (filterDefinitions, error) {
	if cache.root != root {
		definitions, err := collectFilterDefinitions(root)
		if err != nil {
			return nil, err
		}
		cache.root, cache.definitions = root, definitions
	}
	return cache.definitions, nil
}

func (cache *MutationCache) matcher(stylesheet *css.Stylesheet) *compiledStylesheet {
	if cache.stylesheet != stylesheet {
		cache.stylesheet, cache.compiled = stylesheet, compiledMatcher(stylesheet)
		cache.styles.reset()
	}
	return cache.compiled
}
