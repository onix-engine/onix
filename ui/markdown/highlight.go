//go:build !onix_no_markdown_highlighting

package markdown

import (
	"sync"

	"github.com/onix-engine/onix/scene/node"
	"github.com/onix-engine/onix/syntax"
	"github.com/yuin/goldmark/ast"
	htmlrenderer "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

var markdownSyntaxTheme = sync.OnceValue(func() *syntax.Theme {
	theme, err := syntax.BuiltinTheme("monokai")
	if err != nil {
		panic(err)
	}
	return theme
})

func markdownCodeColors() (string, string) {
	theme := markdownSyntaxTheme()
	background := theme.Color("editor.background").Hex()
	return background, ".syntax{color:" + theme.Color("editor.foreground").Hex() + ";background-color:" + background + "}"
}

func markdownCodeTokens(language []byte, code string) (syntax.TokenSet, bool) {
	var document syntax.Document
	if err := document.Update(string(language), code); err != nil || document.Language() == "" {
		return syntax.TokenSet{}, false
	}
	return document.PaintedTokens(markdownSyntaxTheme(), nil), true
}

func (b *markdownNodeBuilder) appendHighlightedCode(codeNode *node.Node, language []byte, code string) bool {
	if len(language) == 0 {
		return false
	}
	tokens, ok := markdownCodeTokens(language, code)
	if !ok {
		return false
	}
	codeNode.SetAttr("class", "syntax language-"+string(language))
	var offset uint32
	for _, r := range tokens.Ranges {
		b.markdownText(codeNode, code[offset:r.Start])
		span := b.markdownElement(codeNode, "span", node.Attribute{Name: "class", Value: "syntax-token"}, node.Attribute{Name: "style", Value: tokens.Kinds[r.Kind].CSS})
		b.markdownText(span, code[r.Start:r.End])
		offset = r.End
	}
	b.markdownText(codeNode, code[offset:])
	return true
}

func writeHighlightedCodeBlock(writer util.BufWriter, block *ast.FencedCodeBlock, source, language []byte) bool {
	if len(language) == 0 {
		return false
	}
	code := markdownCodeBlockSource(block, source)
	tokens, ok := markdownCodeTokens(language, code)
	if !ok {
		return false
	}
	writeMarkdownCodeBlockStart(writer, language, true)
	var offset uint32
	for _, r := range tokens.Ranges {
		htmlrenderer.DefaultWriter.RawWrite(writer, []byte(code[offset:r.Start]))
		_, _ = writer.WriteString(`<span class="syntax-token" style="`)
		_, _ = writer.WriteString(tokens.Kinds[r.Kind].CSS)
		_, _ = writer.WriteString(`">`)
		htmlrenderer.DefaultWriter.RawWrite(writer, []byte(code[r.Start:r.End]))
		_, _ = writer.WriteString("</span>")
		offset = r.End
	}
	htmlrenderer.DefaultWriter.RawWrite(writer, []byte(code[offset:]))
	_, _ = writer.WriteString("</code></pre>\n")
	return true
}
