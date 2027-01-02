package markdown

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/html/parse"
	uinode "github.com/onix-engine/onix/scene/node"
	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	goldmarktext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// markdownToDocument builds ordinary Markdown nodes directly. Raw HTML and unknown
// Goldmark extensions use the HTML tree builder so malformed markup receives
// the same insertion-mode repairs as authored HTML.
func markdownToDocument(value string) *uinode.Node {
	source := []byte(value)
	document := markdownRuntimeFor().document
	parsed := document.Parser().Parse(goldmarktext.NewReader(source))
	var builder markdownNodeBuilder
	root := builder.nodes.New(uinode.DocumentNode, "#document")
	if !builder.appendMarkdownNode(root, parsed, source) {
		var output strings.Builder
		output.Grow(len(source))
		if err := document.Renderer().Render(&output, source, parsed); err == nil {
			if fallback, err := parse.ParseTree(output.String()); err == nil {
				return fallback
			}
		}
	}
	return root
}

type markdownNodeBuilder struct {
	last   *uinode.Node
	marker *uinode.Node
	text   strings.Builder
	nodes  uinode.Arena
}

func (b *markdownNodeBuilder) markdownElement(parent *uinode.Node, tag string, attrs ...uinode.Attribute) *uinode.Node {
	node := b.nodes.New(uinode.ElementNode, tag)
	node.SetAttributes(attrs...)
	parent.AppendChild(node)
	return node
}

func (b *markdownNodeBuilder) markdownText[T string | []byte](parent *uinode.Node, value T) {
	if len(value) == 0 {
		return
	}
	if count := len(parent.Children); count != 0 && parent.Children[count-1].Type == uinode.TextNode {
		node := parent.Children[count-1]
		if node != b.last {
			b.last = node
			b.text.Reset()
			b.text.WriteString(node.Data)
		}
		b.text.WriteString(string(value))
		node.Data = b.text.String()
		return
	}
	parent.AppendChild(b.nodes.New(uinode.TextNode, string(value)))
}

func markdownAttributes(node ast.Node) []uinode.Attribute {
	if len(node.Attributes()) == 0 {
		return nil
	}
	attrs := make([]uinode.Attribute, 0, len(node.Attributes()))
	for _, attribute := range node.Attributes() {
		name := string(attribute.Name)
		switch value := attribute.Value.(type) {
		case []byte:
			attrs = append(attrs, uinode.Attribute{Name: name, Value: string(value)})
		case string:
			attrs = append(attrs, uinode.Attribute{Name: name, Value: value})
		}
	}
	return attrs
}

func (b *markdownNodeBuilder) appendMarkdownChildren(parent *uinode.Node, node ast.Node, source []byte) bool {
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		if text, ok := child.(*ast.Text); ok {
			child = b.appendTextRun(parent, text, source)
			continue
		}
		if !b.appendMarkdownNode(parent, child, source) {
			return false
		}
	}
	return true
}

func (b *markdownNodeBuilder) appendTextRun(parent *uinode.Node, text *ast.Text, source []byte) *ast.Text {
	// Borrow a single span for adjacent text, including soft breaks
	// only when the source has exactly the newline we would emit.
	segment := text.Segment
	for !text.HardLineBreak() && !segment.ForceNewline {
		next, ok := text.NextSibling().(*ast.Text)
		if !ok || next.Segment.Padding != 0 || next.Segment.ForceNewline {
			break
		}
		start := segment.Stop
		if text.SoftLineBreak() {
			if start >= len(source) || source[start] != '\n' {
				break
			}
			start++
		}
		if next.Segment.Start != start {
			break
		}
		segment.Stop = next.Segment.Stop
		text = next
	}
	b.markdownText(parent, segment.Value(source))
	if text.HardLineBreak() {
		b.markdownElement(parent, "br")
	}
	if text.HardLineBreak() || text.SoftLineBreak() {
		b.markdownText(parent, "\n")
	}
	return text
}

func (b *markdownNodeBuilder) appendMarkdownNode(parent *uinode.Node, node ast.Node, source []byte) bool {
	switch value := node.(type) {
	case *ast.Document, *ast.TextBlock:
		return b.appendMarkdownChildren(parent, node, source)
	case *ast.Paragraph:
		return b.appendMarkdownChildren(b.markdownElement(parent, "p", markdownAttributes(node)...), node, source)
	case *ast.Heading:
		return b.appendMarkdownChildren(b.markdownElement(parent, "h"+strconv.Itoa(value.Level), markdownAttributes(node)...), node, source)
	case *ast.Blockquote:
		return b.appendMarkdownChildren(b.markdownElement(parent, "blockquote", markdownAttributes(node)...), node, source)
	case *ast.List:
		tag := "ul"
		if value.IsOrdered() {
			tag = "ol"
		}
		list := b.markdownElement(parent, tag, markdownAttributes(node)...)
		b.nodes.ReserveChildren(list, node.ChildCount())
		if value.IsOrdered() && value.Start != 1 {
			list.SetAttr("start", strconv.Itoa(value.Start))
		}
		return b.appendMarkdownChildren(list, node, source)
	case *ast.ListItem:
		item := b.markdownElement(parent, "li", markdownAttributes(node)...)
		b.nodes.ReserveChildren(item, node.ChildCount()+1)
		marker := b.nodes.New(uinode.ElementNode, "span")
		if b.marker == nil {
			marker.SetAttributes(uinode.Attribute{Name: "class", Value: "markdown-list-marker"})
			b.marker = marker
		} else {
			marker.ShareAttributes(b.marker)
		}
		b.nodes.ReserveChildren(marker, 1)
		item.AppendChild(marker)
		if list, ok := node.Parent().(*ast.List); ok && list.IsOrdered() {
			ordinal := max(list.Start, 1) + len(parent.Children) - 1
			var buf [24]byte
			b.markdownText(marker, append(strconv.AppendInt(buf[:0], int64(ordinal), 10), '.', ' '))
		} else {
			b.markdownText(marker, "• ")
		}
		return b.appendMarkdownChildren(item, node, source)
	case *ast.ThematicBreak:
		b.markdownElement(parent, "hr", markdownAttributes(node)...)
		return true
	case *ast.CodeBlock:
		code := b.markdownElement(b.markdownElement(parent, "pre"), "code")
		b.markdownText(code, markdownCodeBlockSource(value.Lines(), source))
		return true
	case *ast.FencedCodeBlock:
		b.appendMarkdownCodeBlock(parent, value, source)
		return true
	case *ast.String:
		b.markdownText(parent, value.Value)
		return true
	case *ast.Emphasis:
		tag := "em"
		if value.Level == 2 {
			tag = "strong"
		}
		return b.appendMarkdownChildren(b.markdownElement(parent, tag, markdownAttributes(node)...), node, source)
	case *ast.CodeSpan:
		code := b.markdownElement(parent, "code", markdownAttributes(node)...)
		for child := value.FirstChild(); child != nil; child = child.NextSibling() {
			text, ok := child.(*ast.Text)
			if !ok {
				return false
			}
			line := text.Segment.Value(source)
			if bytes.HasSuffix(line, []byte("\n")) {
				b.markdownText(code, line[:len(line)-1])
				b.markdownText(code, " ")
			} else {
				b.markdownText(code, line)
			}
		}
		return true
	case *ast.Link:
		link := b.markdownElement(parent, "a", markdownAttributes(node)...)
		link.SetAttr("href", string(util.URLEscape(value.Destination, true)))
		if value.Title != nil {
			link.SetAttr("title", string(value.Title))
		}
		return b.appendMarkdownChildren(link, node, source)
	case *ast.AutoLink:
		url := util.URLEscape(value.URL(source), false)
		if value.AutoLinkType == ast.AutoLinkEmail && !bytes.HasPrefix(bytes.ToLower(url), []byte("mailto:")) {
			url = append([]byte("mailto:"), url...)
		}
		link := b.markdownElement(parent, "a", uinode.Attribute{Name: "href", Value: string(url)})
		b.markdownText(link, value.Label(source))
		return true
	case *ast.Image:
		image := b.markdownElement(parent, "img", markdownAttributes(node)...)
		image.SetAttr("src", string(util.URLEscape(value.Destination, true)))
		image.SetAttr("alt", markdownPlainText(value, source))
		if value.Title != nil {
			image.SetAttr("title", string(value.Title))
		}
		return true
	case *extast.Strikethrough:
		return b.appendMarkdownChildren(b.markdownElement(parent, "del", markdownAttributes(node)...), node, source)
	case *extast.TaskCheckBox:
		checkbox := b.markdownElement(parent, "input", uinode.Attribute{Name: "type", Value: "checkbox"}, uinode.Attribute{Name: "disabled", Value: ""})
		if value.IsChecked {
			checkbox.SetAttr("checked", "")
		}
		b.markdownText(parent, " ")
		return true
	case *extast.Table:
		return b.appendMarkdownChildren(b.markdownElement(parent, "table", markdownAttributes(node)...), node, source)
	case *extast.TableHeader:
		return b.appendMarkdownChildren(b.markdownElement(b.markdownElement(parent, "thead"), "tr"), node, source)
	case *extast.TableRow:
		body := parent
		if parent.Data == "table" {
			if count := len(parent.Children); count != 0 && parent.Children[count-1].Data == "tbody" {
				body = parent.Children[count-1]
			} else {
				body = b.markdownElement(parent, "tbody")
			}
		}
		return b.appendMarkdownChildren(b.markdownElement(body, "tr", markdownAttributes(node)...), node, source)
	case *extast.TableCell:
		tag := "td"
		if node.Parent().Kind() == extast.KindTableHeader {
			tag = "th"
		}
		cell := b.markdownElement(parent, tag, markdownAttributes(node)...)
		if value.Alignment != extast.AlignNone {
			cell.SetAttr("style", strings.TrimSuffix(cell.AttrValue("style"), ";")+"text-align:"+value.Alignment.String())
		}
		return b.appendMarkdownChildren(cell, node, source)
	case *markdownInlineMath:
		b.appendMarkdownMathNode(b.markdownElement(parent, "span", uinode.Attribute{Name: "class", Value: "math inline"}), parseMarkdownMath(value.Content))
		return true
	case *markdownDisplayMath:
		b.appendMarkdownMathNode(b.markdownElement(parent, "div", uinode.Attribute{Name: "class", Value: "math display"}), parseMarkdownMath(value.Lines().Value(source)))
		return true
	default:
		return false
	}
}

func markdownPlainText(node ast.Node, source []byte) string {
	var builder strings.Builder
	var visit func(ast.Node)
	visit = func(current ast.Node) {
		switch value := current.(type) {
		case *ast.Text:
			builder.Write(value.Segment.Value(source))
		case *ast.String:
			builder.Write(value.Value)
		}
		for child := current.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child)
		}
	}
	visit(node)
	return builder.String()
}

func (b *markdownNodeBuilder) appendMarkdownCodeBlock(parent *uinode.Node, block *ast.FencedCodeBlock, source []byte) {
	language := block.Language(source)
	code := markdownCodeBlockSource(block.Lines(), source)
	codeNode := b.markdownElement(b.markdownElement(parent, "pre"), "code")
	if b.appendHighlightedCode(codeNode, language, code) {
		return
	}
	if len(language) != 0 {
		codeNode.SetAttr("class", "language-"+string(language))
	}
	b.markdownText(codeNode, code)
}
