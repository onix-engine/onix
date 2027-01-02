package node

import (
	"math/bits"
	"strings"
)

// Arena allocates stable nodes in blocks. A producer can discard the arena
// after building its tree, or reuse it once all published nodes are retired.
// Reset invalidates all previous node pointers.
type Arena struct {
	blocks [][]Node
	spare  []*Node
	used   int
}

func (a *Arena) New(kind NodeType, data string) *Node {
	index := a.used
	block := bits.Len(uint(index/4+1)) - 1
	if block == len(a.blocks) {
		a.blocks = append(a.blocks, make([]Node, 4<<block))
	}
	n := &a.blocks[block][index-4*((1<<block)-1)]
	n.Type, n.Data = kind, data
	a.used++
	return n
}

// Clone copies a subtree into this arena, sharing immutable attributes.
func (a *Arena) Clone(source *Node) *Node {
	return a.clone(source, nil)
}

// A nil string table shares template attributes. Compact copies rebuild
// attributes from the packed strings and omit empty child slots.
func (a *Arena) clone(source *Node, packed map[string]string) *Node {
	if source == nil {
		return nil
	}
	n := a.New(source.Type, source.Data)
	n.Namespace, n.States, n.Order = source.Namespace, source.States, source.Order
	if packed == nil {
		n.ShareAttributes(source)
	} else {
		n.Data = packed[source.Data]
		n.copyCompactAttributes(source, packed)
	}
	a.ReserveChildren(n, len(source.Children))
	for _, child := range source.Children {
		if child != nil {
			n.AppendChild(a.clone(child, packed))
		} else if packed == nil {
			n.Children = append(n.Children, nil)
		}
	}
	return n
}

// ReserveChildren reserves space for count children from the arena.
// The capacity boundary keeps a future append out of adjacent sibling lists.
func (a *Arena) ReserveChildren(n *Node, count int) {
	if count <= cap(n.Children) {
		return
	}
	if count > len(a.spare) {
		a.spare = make([]*Node, max(count, min(256, max(8, a.used))))
	}
	children := a.spare[:len(n.Children):count]
	copy(children, n.Children)
	n.Children, a.spare = children, a.spare[count:]
}

func (a *Arena) Reset() {
	remaining := a.used
	for _, block := range a.blocks {
		if remaining == 0 {
			break
		}
		count := min(remaining, len(block))
		for i := range count {
			n := &block[i]
			n.AttributeSet.reset()
			clear(n.Children)
			*n = Node{AttributeSet: n.AttributeSet, Children: n.Children[:0]}
		}
		remaining -= count
	}
	a.used = 0
}

// CloneCompact copies the live subtree into a new string backing store.
// Identical strings share storage, and the result can outlive the input tree.
func (a *Arena) CloneCompact(source *Node) *Node {
	if source == nil {
		return nil
	}
	packed := make(map[string]string)
	size := collectCompactStrings(source, packed)
	var text strings.Builder
	text.Grow(size)
	for value := range packed {
		start := text.Len()
		text.WriteString(value)
		packed[value] = text.String()[start:]
	}
	return a.clone(source, packed)
}

func collectCompactStrings(node *Node, packed map[string]string) int {
	size := addCompactString(node.Data, packed)
	for name, value := range node.Attributes() {
		size += addCompactString(name, packed) + addCompactString(value, packed)
	}
	for _, child := range node.Children {
		if child != nil {
			size += collectCompactStrings(child, packed)
		}
	}
	return size
}

func addCompactString(value string, packed map[string]string) int {
	if value != "" {
		if _, exists := packed[value]; !exists {
			packed[value] = ""
			return len(value)
		}
	}
	return 0
}

func (n *Node) copyCompactAttributes(source *Node, packed map[string]string) {
	count := source.AttrCount()
	if count == 0 {
		return
	}
	if count <= smallAttributeLimit {
		var inline [smallAttributeLimit]Attribute
		attrs := inline[:0]
		for name, value := range source.Attributes() {
			attrs = append(attrs, Attribute{packed[name], packed[value]})
		}
		n.SetAttributes(attrs...)
		return
	}
	storage := n.AttributeSet.writable(0)
	if storage.large == nil {
		storage.promote(count)
	}
	for name, value := range source.Attributes() {
		storage.large[packed[name]] = packed[value]
	}
}
