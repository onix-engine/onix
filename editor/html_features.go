package editor

import (
	"strings"

	"github.com/onix-engine/onix/html/element"
	"github.com/onix-engine/onix/html/parse"
	"github.com/onix-engine/onix/scene/node"
)

type htmlFeatures uint16

const (
	htmlTextEditing htmlFeatures = 1 << iota
	htmlGrid
	htmlTable
	htmlMotion
	htmlSelect
	htmlGradient
	htmlBoxShadow
	htmlFilter
	htmlImageSize
	htmlSourceParser
	htmlCSSFeatures = htmlGrid | htmlTable | htmlMotion | htmlGradient | htmlBoxShadow | htmlFilter
	allHTMLFeatures = htmlTextEditing | htmlSelect | htmlImageSize | htmlCSSFeatures
)

func (omitted *htmlFeatures) inspectDocument(source string) {
	root, err := parse.ParseTree(source)
	if err != nil {
		*omitted = 0
		return
	}
	omitted.inspectNode(root)
}

func (omitted *htmlFeatures) inspectNode(n *node.Node) {
	if n.Type == node.ElementNode {
		switch n.Data {
		case "img":
			*omitted &^= htmlImageSize
		case "select", "option", "optgroup":
			*omitted &^= htmlSelect
		case "filter":
			*omitted &^= htmlFilter
		case "table":
			*omitted &^= htmlTable
		case "script", "link", "iframe":
			// The contents can come from outside the packaged documents.
			*omitted = 0
			return
		}
		if _, editable := n.Attr("contenteditable"); editable || element.IsTextControl(n.Data, n.AttrValue("type")) {
			*omitted &^= htmlTextEditing
		}
		if inline, ok := n.Attr("style"); ok {
			omitted.inspectCSS(inline)
		}
	} else if n.Type == node.TextNode && n.Parent.Data == "style" {
		omitted.inspectCSS(n.Data)
	}
	for _, child := range n.Children {
		if *omitted == 0 {
			break
		}
		omitted.inspectNode(child)
	}
}

// Scan all declarations, including inactive selectors, media queries and custom
// properties. False positives only retain code. Escapes, substitution and
// imports can hide the value of a declaration, so keep every CSS capability.
func (omitted *htmlFeatures) inspectCSS(source string) {
	css := strings.ToLower(source)
	for _, token := range [...]string{"\\", "/*", "@import", "var(", "attr(", "env("} {
		if strings.Contains(css, token) {
			*omitted &^= htmlCSSFeatures
			return
		}
	}
	if strings.Contains(css, "gradient") {
		*omitted &^= htmlGradient
	}
	if strings.Contains(css, "box-shadow") {
		*omitted &^= htmlBoxShadow
	}
	if strings.Contains(css, "filter") {
		*omitted &^= htmlFilter
	}
	if strings.Contains(css, "grid") {
		*omitted &^= htmlGrid
	}
	if strings.Contains(css, "table") {
		*omitted &^= htmlTable
	}
	if strings.Contains(css, "animation") || strings.Contains(css, "transition") || strings.Contains(css, "keyframes") {
		*omitted &^= htmlMotion
	}
}
