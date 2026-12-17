package html

import (
	"errors"
	"slices"
	"strconv"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/parse"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/internal/typedbin"
	"github.com/onix-engine/onix/scene/node"
)

// CompiledDocumentSuffix is the companion resource of a packaged HTML page.
const CompiledDocumentSuffix = ".onix-dom"

type packedDocument struct {
	Nodes  []packedNode
	Styles css.Stylesheet
}

type packedNode struct {
	Data       string
	Attributes []node.Attribute
	Children   int
	Type       node.NodeType
	Namespace  node.Namespace
}

// CompileDocument uses the same HTML tree builder and CSS cascade inputs as a
// source surface. Selectors stay live so DOM mutations still trigger restyling.
func CompileDocument(source string) ([]byte, error) {
	data, _, err := CompileDocumentWithCSS(source)
	return data, err
}

// CompileDocumentWithCSS also reports whether the compiled document can
// render without the general CSS declaration parser.
func CompileDocumentWithCSS(source string) (data []byte, staticCSS bool, err error) {
	root, err := parse.ParseTree(source)
	if err != nil {
		return nil, false, err
	}
	root, sheets := initializeHTMLDocument(root, false, nil)
	sheet, err := htmlStylesheet("", sheets, 16)
	if err != nil {
		return nil, false, err
	}
	staticCSS = style.PrecompileConstants(sheet)
	doc := packedDocument{Styles: *sheet}
	queue := []*node.Node{root}
	for i := 0; i < len(queue); i++ {
		n := queue[i]
		record := packedNode{Data: n.Data, Type: n.Type, Namespace: n.Namespace, Children: len(n.Children)}
		for name, value := range n.SortedAttributes() {
			if name == "style" {
				staticCSS = false
			}
			record.Attributes = append(record.Attributes, node.Attribute{Name: name, Value: value})
		}
		doc.Nodes = append(doc.Nodes, record)
		queue = append(queue, n.Children...)
	}
	data, err = typedbin.Marshal(doc)
	return data, staticCSS, err
}

// OpenCompiledDocument gives each surface its own mutable DOM. Child slices
// share one allocation and cannot grow into the next node's children.
func OpenCompiledDocument(data []byte) (Surface, error) {
	doc, err := typedbin.UnmarshalResource[packedDocument](data)
	if err != nil {
		return Surface{}, err
	}
	if len(doc.Nodes) == 0 || doc.Nodes[0].Type != node.DocumentNode ||
		len(doc.Styles.Rules) < 2 || len(doc.Styles.Rules[0].Declarations) != 1 || doc.Styles.Rules[0].Declarations[0].Property != "font-size" {
		return Surface{}, errors.New("html: invalid compiled document")
	}
	nodes := make([]node.Node, len(doc.Nodes))
	children := make([]*node.Node, len(nodes)-1)
	next := 1
	for i, record := range doc.Nodes {
		if i >= next || record.Children < 0 || record.Children > len(nodes)-next || record.Type > node.TextNode || record.Type < node.DocumentNode || record.Namespace > node.SVG {
			return Surface{}, errutil.Int("html: invalid compiled node ", i)
		}
		n := &nodes[i]
		n.Data, n.Type, n.Namespace = record.Data, record.Type, record.Namespace
		n.SetAttributes(record.Attributes...)
		end := next + record.Children
		n.Children = children[next-1 : end-1 : end-1]
		for j := range n.Children {
			child := &nodes[next+j]
			child.Parent = n
			n.Children[j] = child
		}
		next = end
	}
	return Surface{Document: &nodes[0], compiledSheet: (*compiledDocumentStyle)(&doc.Styles)}, nil
}

type compiledDocumentStyle css.Stylesheet

func (prepared *compiledDocumentStyle) resolve(cssText string, fontSize float64) (*css.Stylesheet, error) {
	sheet := (*css.Stylesheet)(prepared)
	if fontSize == 16 && cssText == "" {
		return sheet, nil
	}
	adjusted := *sheet
	if cssText != "" {
		if htmlfeatures.Compiled {
			return nil, errors.New("html: loading source CSS requires the runtime CSS parser")
		}
		extra, err := css.Parse(cssText)
		if err != nil {
			return nil, err
		}
		// Surface.CSS follows the two UA defaults and precedes embedded CSS.
		adjusted.Rules = slices.Concat(sheet.Rules[:2], extra.Rules, sheet.Rules[2:])
		adjusted.Keyframes = slices.Concat(extra.Keyframes, sheet.Keyframes)
	} else {
		adjusted.Rules = slices.Clone(sheet.Rules)
	}
	if fontSize != 16 {
		// Only the renderer's root font default depends on the surface size.
		root := &adjusted.Rules[0]
		root.Declarations = slices.Clone(root.Declarations)
		root.Declarations[0].Constant = &css.Constant{Kind: uint8(style.ValueLengthPx), Magnitude: fontSize}
		root.Declarations[0].Value = strconv.FormatFloat(fontSize, 'f', -1, 64) + "px"
	}
	return &adjusted, nil
}
