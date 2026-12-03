//go:build onix_no_markdown_highlighting

package markdown

import (
	"github.com/onix-engine/onix/scene/node"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

func markdownCodeColors() (string, string) { return "#272822", "" }

func (*markdownNodeBuilder) appendHighlightedCode(*node.Node, []byte, string) bool {
	return false
}

func writeHighlightedCodeBlock(util.BufWriter, *ast.FencedCodeBlock, []byte, []byte) bool {
	return false
}
