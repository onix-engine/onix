package layout

import (
	"errors"
	"slices"
	"strings"

	"github.com/onix-engine/onix/font"
	"github.com/onix-engine/onix/html/style"
	uinode "github.com/onix-engine/onix/scene/node"
)

// BuildWithFonts lays out a document using separate regular and bold faces.
// The bold face is selected for text whose computed font weight is 600 or
// heavier, matching the font used when its visual is spawned.
func BuildWithFonts(root *uinode.Node, styles style.Map, face, boldFace *font.Face, viewportWidth, viewportHeight float64) (*Box, error) {
	if root == nil {
		return nil, errors.New("layout root is nil")
	}

	box := buildTree(root, styles)
	if box == nil {
		return nil, errors.New("no block layout tree could be built")
	}

	viewport := Rect{Width: viewportWidth, Height: viewportHeight}
	ctx := layoutContextPool.Get().(*layoutContext)
	defer releaseLayoutContext(ctx)
	ctx.boldFace = boldFace
	layoutBlock(box, viewport, viewport, face, styles, ctx)
	if ctx.err != nil {
		return nil, ctx.err
	}
	box.setViewport(viewport)
	return box, nil
}

func buildTree(node *uinode.Node, styles style.Map) *Box {
	computed := styles[node]
	if !nodeCreatesBox(node, computed, styles) {
		return nil
	}
	var nextID uint64
	return buildTreeWithIDs(node, computed, styles, &nextID)
}

func buildTreeWithIDs(node *uinode.Node, computed *style.ComputedStyle, styles style.Map, nextID *uint64) *Box {
	*nextID++
	box := &Box{StableID: *nextID, Node: node, Style: computed}
	if len(node.Children) > 0 {
		box.Children = make([]*Box, 0, len(node.Children))
	}
	walkLayoutChildren(node, styles, func(child *uinode.Node, childStyle *style.ComputedStyle) {
		childBox := buildTreeWithIDs(child, childStyle, styles, nextID)
		childBox.Parent = box
		box.Children = append(box.Children, childBox)
		box.trackChildFloats(childBox)
	})
	box.sortFlexChildren()
	return box
}

func (box *Box) sortFlexChildren() {
	if isFlexContainer(box) {
		slices.SortStableFunc(box.Children, compareFlexOrder)
	}
}

// Both builders visit boxes in DOM order. Inline formatting belongs to the
// enclosing box, but atomic descendants still need their own boxes.
func walkLayoutChildren(node *uinode.Node, styles style.Map, visit func(*uinode.Node, *style.ComputedStyle)) int {
	visited := 0
	for _, child := range node.Children {
		computed := styles[child]
		if computed == nil {
			continue
		}
		if computed.Display == style.Keyword("contents") {
			visited += walkLayoutChildren(child, styles, visit)
			continue
		}
		if nodeCreatesBox(child, computed, styles) {
			visit(child, computed)
		} else if computed.Display == style.Keyword("inline") && len(child.Children) != 0 && !shouldInlineRenderControl(child, computed) {
			visited += walkLayoutChildren(child, styles, visit)
			continue
		}
		visited++
	}
	return visited
}

func isLayoutContainerDisplay(display string) bool {
	switch display {
	case "block", "flow-root", "flex", "inline-flex", "grid", "inline-grid", "inline-block", "list-item", "table", "table-caption", "table-row-group", "table-header-group", "table-footer-group", "table-row", "table-cell":
		return true
	default:
		return false
	}
}

// isBlockLevelDisplay marks the display values whose boxes stack vertically in
// normal flow; everything else participates in inline layout.
func isBlockLevelDisplay(display string) bool {
	return display == "block" || display == "flow-root" || display == "flex" || display == "inline-flex" || display == "grid" || display == "list-item" || display == "table"
}

func isFlexDisplay(display string) bool {
	return display == "flex" || display == "inline-flex"
}

func isGridDisplay(display string) bool {
	return display == "grid" || display == "inline-grid"
}

func flexOrder(box *Box) float64 {
	if box == nil || box.Style.Order.Kind != style.ValueNumber {
		return 0
	}
	return box.Style.Order.Number
}

func nodeCreatesBox(node *uinode.Node, computed *style.ComputedStyle, styles style.Map) bool {
	if node == nil || computed == nil {
		return false
	}
	if computed.Display.Kind == style.ValueKeyword && computed.Display.Keyword == "none" {
		return false
	}

	switch node.Type {
	case uinode.ElementNode:
		if isLayoutContainerDisplay(computed.Display.Keyword) {
			return true
		}
	case uinode.TextNode:
		if strings.TrimSpace(node.Data) == "" {
			return false
		}
	default:
		return true
	}

	// Flex and Grid blockify their items through display: contents ancestors.
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		parentStyle, ok := styles.Get(parent)
		if !ok {
			return false
		}
		display := parentStyle.Display
		if display.Kind != style.ValueKeyword || display.Keyword != "contents" {
			return isFlexDisplay(display.Keyword) || isGridDisplay(display.Keyword)
		}
	}
	return false
}

func compareFlexOrder(left, right *Box) int {
	leftOrder, rightOrder := flexOrder(left), flexOrder(right)
	if leftOrder < rightOrder {
		return -1
	}
	if leftOrder > rightOrder {
		return 1
	}
	return 0
}
