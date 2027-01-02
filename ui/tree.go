package ui

import (
	"cmp"
	"errors"
	"strconv"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/internal/smallsort"
	"github.com/onix-engine/onix/scene"
	onixtext "github.com/onix-engine/onix/text"
)

type Tree[T comparable] struct {
	Selected     T
	HasSelection bool
	Width        float32
	RowHeight    float32
}

type treeIconWidthCache struct {
	font                          *onixtext.Font
	collapsed, expanded, leaf     IconStyle
	fontSize, dpi                 float64
	collapsedWidth, expandedWidth float32
	leafWidth                     float32
	valid                         bool
}

func (c treeIconWidthCache) matches(theme Theme, style *TreeStyle) bool {
	return c.valid && c.font == theme.Font && c.fontSize == theme.FontSize && c.dpi == theme.DPI &&
		c.collapsed == style.Collapsed && c.expanded == style.Expanded && c.leaf == style.Leaf
}

func (c *treeIconWidthCache) update(theme Theme, style *TreeStyle) {
	c.font, c.fontSize, c.dpi = theme.Font, theme.FontSize, theme.DPI
	c.collapsed, c.expanded, c.leaf = style.Collapsed, style.Expanded, style.Leaf
	c.collapsedWidth = measureIconWidth(theme, style.Collapsed)
	c.expandedWidth = measureIconWidth(theme, style.Expanded)
	c.leafWidth = measureIconWidth(theme, style.Leaf)
	c.valid = true
}

func (c treeIconWidthCache) width(leaf, expanded bool) float32 {
	if leaf {
		return c.leafWidth
	}
	if expanded {
		return c.expandedWidth
	}
	return c.collapsedWidth
}

func treeIconWidths(world *ecs.World, tree ecs.Entity, theme Theme, style *TreeStyle) treeIconWidthCache {
	cache, ok := world.Get[treeIconWidthCache](tree)
	if !ok || !cache.matches(theme, style) {
		cache.update(theme, style)
		if ok {
			*world.GetMut[treeIconWidthCache](tree) = cache
		}
	}
	return cache
}

type TreeNode[T comparable] struct {
	ID        T
	Parent    T
	Label     string
	Tree      ecs.Entity
	Order     int
	Depth     int
	HasParent bool
	Expanded  bool
	Leaf      bool
	Disabled  bool
	Selected  bool
}

type TreeNodeSpec[T comparable] struct {
	ID        T
	Parent    T
	Label     string
	HasParent bool
	Expanded  bool
	Leaf      bool
}

type TreeOptions[T comparable] struct {
	Style       *TreeStyle
	Nodes       []TreeNodeSpec[T]
	Theme       Theme
	X, Y        float32
	Width       float32
	RowHeight   float32
	Radius      CornerRadius
	PassThrough bool
}

type TreeEvent[T comparable] struct {
	ID    T
	Label string
	Tree  ecs.Entity
	Node  ecs.Entity
}

type treeNodeKey[T comparable] struct {
	id   T
	tree ecs.Entity
}

type treeNodeState[T comparable] struct {
	node       TreeNode[T]
	entity     ecs.Entity
	visibility uint8
}

type treeNodesScratch[T comparable] struct{}
type treeTopology[T comparable] struct {
	rows           []treeNodeState[T]
	version, scope uint64
	retention      reuse.Retention
	ttl            uint8
	valid          bool
}

func (cache *treeTopology[T]) MaintainCache() {
	if cache.ttl == 0 {
		return
	}
	cache.ttl--
	if cache.ttl == 0 {
		*cache = treeTopology[T]{}
		return
	}
	cache.rows = cache.retention.Trim(cache.rows, 64)
}

type treeVisibleCountsScratch[T comparable] struct{}

// treeRow holds the generated visuals and routes clicks to the typed node.
type treeRow struct {
	activate         func(*ecs.World, ecs.Entity)
	indicator, label ecs.Entity
}

// Trees have their own typed sync system and can run without Widgets.
func treeStyleFor(world *ecs.World, theme Theme) *TreeStyle {
	if skin := world.GetResourceRef[Skin](); skin != nil {
		return &skin.Tree
	}
	cache := cachedFormSkin(world, theme)
	if !cache.tree {
		cache.Skin.setTreeDefaults(cache.Theme)
		cache.tree = true
	}
	return &cache.Skin.Tree
}

// SpawnTree creates typed nodes whose clicks are dispatched by the Widgets
// UpdateSystem. SyncTreeSystem[T] handles their layout and visual state.
func SpawnTree[T comparable](world *ecs.World, opts TreeOptions[T]) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	style := *treeStyleFor(world, theme)
	if opts.Style != nil {
		style = *opts.Style
	}
	rowHeight := opts.RowHeight
	if rowHeight == 0 {
		rowHeight = 34
	}
	height := rowHeight * float32(len(opts.Nodes))
	tree := spawnBox(world, opts.X, opts.Y, opts.Width, height, theme.StackIndex, theme.Background)
	setCornerRadius(world, tree, opts.Radius)
	_ = world.Insert(tree, scene.InputBlocker2D{Width: opts.Width, Height: height, PassThrough: opts.PassThrough})
	_ = world.Insert(tree, Tree[T]{Width: opts.Width, RowHeight: rowHeight})
	iconWidths := treeIconWidthCache{}
	iconWidths.update(theme, &style)
	_ = world.Insert(tree, iconWidths)
	putStyleOverride(world, tree, opts.Style)
	depthByID := make(map[T]int, len(opts.Nodes))
	rowVisualHeight := treeRowVisualHeight(rowHeight)
	rowInset := treeRowInset(rowHeight)
	for i, spec := range opts.Nodes {
		depth := 0
		if spec.HasParent {
			depth = depthByID[spec.Parent] + 1
		}
		depthByID[spec.ID] = depth
		bundle := interactiveSurfaceBundle(ControlOptions{Y: float32(i)*rowHeight + rowInset, Width: opts.Width, Height: rowVisualHeight, StackIndex: theme.StackIndex + 1, PassThrough: opts.PassThrough}, graphics.ColorRGBA{})
		bundle.Put(opts.Radius)
		bundle.Put(scene.Parent{Entity: tree})
		node := world.Spawn(bundle)
		icon := treeNodeIcon(&style, spec.Leaf, spec.Expanded)
		indicatorBundle := iconBundle(node, treeIndicatorX(depth), textBaseline(rowVisualHeight), icon, theme)
		indicatorBundle.Put(Part[LabelPart]{})
		indicator := world.Spawn(indicatorBundle)
		label := spawnText[LabelPart](world, node, treeLabelX(depth, iconWidths.width(spec.Leaf, spec.Expanded)), textBaseline(rowVisualHeight), spec.Label, theme)
		_ = world.Insert(node, TreeNode[T]{
			Tree:      tree,
			Order:     i,
			ID:        spec.ID,
			Parent:    spec.Parent,
			HasParent: spec.HasParent,
			Label:     spec.Label,
			Expanded:  spec.Expanded,
			Leaf:      spec.Leaf,
			Depth:     depth,
		})
		_ = world.Insert(node, treeRow{activate: activateTreeNode[T], indicator: indicator, label: label})
	}
	return tree
}

func SyncTreeSystem[T comparable](name string) ecs.SystemConfig {
	if name == "" {
		name = "ui_tree_sync"
	}
	return ecs.SystemConfig{Name: name, System: syncTree[T]}
}

func activateTreeNode[T comparable](world *ecs.World, entity ecs.Entity) {
	node := world.GetMut[TreeNode[T]](entity)
	if node == nil || node.Disabled {
		return
	}
	if !node.Leaf {
		node.Expanded = !node.Expanded
	}
	if tree := world.GetMut[Tree[T]](node.Tree); tree != nil {
		tree.Selected = node.ID
		tree.HasSelection = true
	}
	world.WriteMessage(TreeEvent[T]{Tree: node.Tree, Node: entity, ID: node.ID, Label: node.Label})
}

func syncTree[T comparable](context *ecs.SystemContext) error {
	world := context.World
	if world == nil {
		return nil
	}
	theme, ok := world.GetResource[Theme]()
	if ok {
		theme = ThemeWithDefaults(theme)
	} else {
		theme = DefaultTheme()
	}
	defaults := treeStyleFor(world, theme)
	cache := world.ScopeValue[treeNodesScratch[T], treeTopology[T]]()
	cache.ttl = reuse.RetentionFrames
	version, _ := world.ComponentRevision[TreeNode[T]]()
	_, scope := world.QueryScopeKey()
	if !cache.valid || cache.version != version || cache.scope != scope {
		cache.valid = false
		nodes := world.FrameScratchMap[treeNodesScratch[T], treeNodeKey[T], int]()
		old := cache.rows
		rows := old[:0]
		for entity, access := range world.Query[TreeNode[T]]().All {
			rows = append(rows, treeNodeState[T]{entity: entity, node: access.Get()})
		}
		if len(rows) < len(old) {
			clear(old[len(rows):])
		}
		smallsort.SortFunc(rows, func(a, b treeNodeState[T]) int {
			if a.node.Tree == b.node.Tree {
				return cmp.Compare(a.node.Order, b.node.Order)
			}
			return cmp.Compare(a.node.Tree, b.node.Tree)
		})
		for i := range rows {
			node := &rows[i].node
			nodes[treeNodeKey[T]{tree: node.Tree, id: node.ID}] = i
		}
		cache.rows = rows
		for i := range rows {
			if _, err := treeNodeVisible(nodes, rows, i); err != nil {
				return err
			}
		}
		cache.version, cache.scope, cache.valid = version, scope, true
	}
	rows := cache.rows
	visibleCountByTree := world.FrameScratchMap[treeVisibleCountsScratch[T], ecs.Entity, int]()
	for i := 0; i < len(rows); {
		entity := rows[i].node.Tree
		tree, exists := world.Get[Tree[T]](entity)
		inset := treeRowInset(tree.RowHeight)
		visibleCount := 0
		style := styleFor(world, entity, defaults)
		rowHeight := treeRowVisualHeight(tree.RowHeight)
		var widths treeIconWidthCache
		for ; i < len(rows) && rows[i].node.Tree == entity; i++ {
			row := &rows[i]
			visible := row.visibility == treeVisible
			y := float32(0)
			if visible && exists {
				y = float32(visibleCount)*tree.RowHeight + inset
				visibleCount++
			}
			node := &row.node
			if !world.Has[scene.Size2D](row.entity) || !world.Has[scene.Visibility](row.entity) {
				continue
			}
			setVisible(world, row.entity, visible)
			selected := exists && tree.HasSelection && tree.Selected == node.ID
			if node.Selected != selected {
				world.GetMut[TreeNode[T]](row.entity).Selected = selected
			}
			if !exists {
				continue
			}
			setUIPosition(world, row.entity, 0, y)
			SetControlBounds(world, row.entity, tree.Width, rowHeight)
			SetControlDisabled(world, row.entity, node.Disabled)
			control, _ := controlViewFor(world, row.entity)
			state := controlState(&control, false)
			state.Disabled = state.Disabled || node.Disabled
			applySurface(world, row.entity, tree.Width, rowHeight, style.Row.Resolve(selected, state))
			if parts := world.GetRef[treeRow](row.entity); parts != nil {
				if !widths.valid {
					widths = treeIconWidths(world, entity, theme, style)
				}
				icon := treeNodeIcon(style, node.Leaf, node.Expanded)
				iconWidth := widths.width(node.Leaf, node.Expanded)
				syncTreeVisuals(world, parts.indicator, parts.label, node.Label, node.Depth, rowHeight, iconWidth, icon, node.treeIndicatorColor(theme), theme.Text, visible)
			}
		}
		if visibleCount != 0 {
			visibleCountByTree[entity] = visibleCount
		}
	}
	for entity, access := range world.Query[Tree[T]]().All {
		tree := access.Get()

		height := tree.RowHeight * float32(visibleCountByTree[entity])
		style := styleFor(world, entity, defaults)
		applySurface(world, entity, tree.Width, height, style.Background)
	}
	return nil
}

func syncTreeVisuals(world *ecs.World, indicator, label ecs.Entity, value string, depth int, rowHeight, iconWidth float32, icon IconStyle, indicatorColor, textColor graphics.ColorRGBA, visible bool) {
	y := textBaseline(rowHeight)
	if text := world.GetMut[scene.Text2D](label); text != nil {
		text.SetValue(value)
		text.Color = textColor
		setUIPosition(world, label, treeLabelX(depth, iconWidth), y)
		setVisible(world, label, visible)
	}
	if text := world.GetMut[scene.Text2D](indicator); text != nil {
		text.SetValue(iconFallback(icon))
		text.Color = indicatorColor
		var size scene.Size2D
		if icon.Texture != nil {
			size.Width, size.Height = fitIconSize(icon, max(icon.Width, 18), max(rowHeight-4, 0))
			y = (rowHeight - size.Height) * 0.5
		}
		world.SetIfChanged(indicator, scene.NewUIImage2D(icon.Texture))
		world.SetIfChanged(indicator, size)
		setUIPosition(world, indicator, treeIndicatorX(depth), y)
		setVisible(world, indicator, visible)
	}
}

const (
	treeUnvisited uint8 = iota
	treeVisiting
	treeHidden
	treeVisible
)

func treeNodeVisible[T comparable](indices map[treeNodeKey[T]]int, states []treeNodeState[T], index int) (bool, error) {
	state := &states[index]
	switch state.visibility {
	case treeVisible:
		return true, nil
	case treeHidden:
		return false, nil
	case treeVisiting:
		return false, errors.New("ui: cycle detected in tree " + strconv.FormatUint(uint64(state.node.Tree), 10) + " at node " + errutil.Value(state.node.ID))
	}
	node := &state.node
	if !node.HasParent {
		state.visibility = treeVisible
		return true, nil
	}
	state.visibility = treeVisiting
	parentIndex, exists := indices[treeNodeKey[T]{tree: node.Tree, id: node.Parent}]
	if !exists {
		state.visibility = treeHidden
		return false, nil
	}
	parentVisible, err := treeNodeVisible(indices, states, parentIndex)
	if err != nil {
		return false, err
	}
	visible := parentVisible && states[parentIndex].node.Expanded
	state.visibility = treeHidden
	if visible {
		state.visibility = treeVisible
	}
	return visible, nil
}

func treeNodeIcon(style *TreeStyle, leaf, expanded bool) IconStyle {
	if leaf {
		return style.Leaf
	}
	if expanded {
		return style.Expanded
	}
	return style.Collapsed
}

func treeIndicatorX(depth int) float32 {
	return 12 + float32(depth)*18
}

func treeLabelX(depth int, iconWidth float32) float32 {
	return treeIndicatorX(depth) + max(iconWidth, 10) + 8
}

func treeRowInset(rowHeight float32) float32 {
	if rowHeight < 24 {
		return 1
	}
	return 2
}

func treeRowVisualHeight(rowHeight float32) float32 {
	height := rowHeight - treeRowInset(rowHeight)*2
	if height < 18 {
		return rowHeight
	}
	return height
}

func (node *TreeNode[T]) treeIndicatorColor(theme Theme) graphics.ColorRGBA {
	if node.Disabled {
		return alphaColor(theme.Muted, 0.65)
	}
	if node.Leaf {
		return alphaColor(theme.Muted, 0.9)
	}
	return theme.Muted
}
