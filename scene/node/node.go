package node

import (
	"strconv"
	"strings"
	"sync/atomic"
)

type NodeType int8

const (
	DocumentNode NodeType = iota
	ElementNode
	TextNode
)

type Namespace uint8

const (
	HTML Namespace = iota
	MathML
	SVG
)

// Node is the ordered logical node shared by native UI content producers.
// Its address stays stable while attached, detached, or moved to another parent.
type Node struct {
	AttributeSet
	Parent    *Node
	Data      string
	Children  []*Node
	Order     uint32
	States    StateSet[uint16]
	Type      NodeType
	Namespace Namespace
}

func NewDocument() *Node {
	return &Node{Type: DocumentNode, Data: "#document"}
}

func NewElement(tag string, attrs ...Attribute) *Node {
	node := &Node{Type: ElementNode, Data: tag}
	node.SetAttributes(attrs...)
	return node
}

func NewText(text string) *Node {
	return &Node{Type: TextNode, Data: text}
}

func (n *Node) AppendChild(child *Node) {
	child.Parent = n
	n.Children = append(n.Children, child)
}

// ShareAttributes shares source's storage without copying it. Subsequent edits
// to either node detach its attributes. A nil source clears the attributes.
// Sharing does not extend the lifetime of parser-owned names or values.
// Independent destinations may share a read-only source concurrently.
func (n *Node) ShareAttributes(source *Node) {
	if n == source {
		return
	}
	if source == nil || source.AttrCount() == 0 {
		n.AttributeSet = AttributeSet{}
		return
	}
	atomic.StoreUint32(&source.data.shared, 1)
	n.data = source.data
}

// TextContent returns descendant text in tree order. A single nonempty text
// node is borrowed directly, with the same lifetime as its Data.
func (node *Node) TextContent() string {
	if node == nil {
		return ""
	}
	if node.Type == TextNode {
		return node.Data
	}
	var first string
	var builder strings.Builder
	appendDescendantText(&builder, &first, node)
	if builder.Len() == 0 {
		return first
	}
	return builder.String()
}

func appendDescendantText(builder *strings.Builder, first *string, node *Node) {
	if node == nil {
		return
	}
	if node.Type == TextNode {
		if node.Data == "" {
			return
		}
		// Borrow the first immutable text string, even through nested wrappers.
		// Allocate owned storage only when another nonempty text node appears.
		if *first == "" {
			*first = node.Data
			return
		}
		if builder.Len() == 0 {
			builder.Grow(len(*first) + len(node.Data))
			builder.WriteString(*first)
		}
		builder.WriteString(node.Data)
		return
	}
	for _, child := range node.Children {
		appendDescendantText(builder, first, child)
	}
}

func (n *Node) String() string {
	var builder strings.Builder
	n.writeTo(&builder, 0, nil)
	return strings.TrimRight(builder.String(), "\n")
}

func (n *Node) writeTo(builder *strings.Builder, depth int, scratch []byte) []byte {
	for range depth {
		builder.WriteString("  ")
	}

	switch n.Type {
	case DocumentNode:
		builder.WriteString(n.Data)
	case ElementNode:
		builder.WriteString("<")
		builder.WriteString(n.Data)
		for name, value := range n.SortedAttributes() {
			builder.WriteByte(' ')
			builder.WriteString(name)
			builder.WriteByte('=')
			scratch = strconv.AppendQuote(scratch[:0], value)
			builder.Write(scratch)
		}
		builder.WriteString(">")
	case TextNode:
		scratch = strconv.AppendQuote(scratch[:0], n.Data)
		builder.Write(scratch)
	}

	builder.WriteByte('\n')

	for _, child := range n.Children {
		scratch = child.writeTo(builder, depth+1, scratch)
	}
	return scratch
}
