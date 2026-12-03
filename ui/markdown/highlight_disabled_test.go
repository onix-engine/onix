//go:build onix_no_markdown_highlighting

package markdown

import (
	"strings"
	"testing"
)

func TestPlainMarkdownKeepsKnownLanguageCode(t *testing.T) {
	const code = "    x := \"<&>\"\n"
	for _, prefix := range []string{"", "<div>raw HTML</div>\n\n"} {
		value := prefix + "~~~go\n" + code + "~~~"
		surface := Convert(Markdown{Value: value})
		block := markdownDOMFirst(surface.Document, "code", "")
		if block == nil || block.AttrValue("class") != "language-go" || len(block.Children) != 1 || block.Children[0].Data != code {
			t.Fatalf("plain fenced code: %s", surface.Document)
		}
		if strings.Contains(surface.CSS, ".syntax{") {
			t.Fatal("plain Markdown generated highlighting rules")
		}
	}
}
