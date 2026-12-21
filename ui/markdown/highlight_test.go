//go:build !onix_no_markdown_highlighting

package markdown

import (
	"strings"
	"testing"

	"github.com/onix-engine/onix/scene"
	engineui "github.com/onix-engine/onix/ui"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func TestMarkdownCodeBlockRendersHighlightedText(t *testing.T) {
	world := newUIWorld(t)
	value := "```go\nentity := world.Spawn()\n```"
	owner := SpawnMarkdown(world, MarkdownOptions{Width: 320, Value: value, PassThrough: true})

	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	html, ok := world.Get[htmlui.Surface](owner)
	if !ok {
		t.Fatal("Markdown entity has no HTML component")
	}
	pre := markdownDOMFirst(html.Document, "pre", "")
	code := markdownDOMFirst(html.Document, "code", "")
	if pre == nil || code == nil || code.Parent != pre || markdownDOMCount(html.Document, "pre") != 1 || markdownDOMCount(html.Document, "code") != 1 {
		t.Fatal("highlighted code generated nested wrappers")
	}
	spawn := markdownDOMText(html.Document, "span", "Spawn")
	if class, _ := code.Attr("class"); class != "syntax language-go" || spawn == nil || spawn.AttrValue("style") != "color:#a6e22e" {
		t.Fatalf("highlighted DOM is missing colored functions: %s", html.Document)
	}
	if !strings.Contains(html.CSS, ".syntax{color:#f8f8f2;background-color:#272822}") {
		t.Fatalf("syntax CSS output is missing the theme colors: %s", html.CSS)
	}
	if !strings.Contains(html.CSS, "pre{margin:0.75em 0;padding:0.75em 0.9em;background-color:#272822") {
		t.Fatalf("Markdown code block background does not match the syntax theme: %s", html.CSS)
	}
	if !strings.Contains(html.CSS, "pre code{display:block") {
		t.Fatalf("code block stylesheet does not promote code to a layout block: %s", html.CSS)
	}

	var rendered strings.Builder
	for entity, access := range world.Query[scene.Text2D]().All {
		text := access.Get()

		parent, parentOK := world.Get[scene.Parent](entity)
		if parentOK && parent.Entity == owner {
			rendered.WriteString(text.Value.String())
		}
	}
	if !strings.Contains(rendered.String(), "entity") || !strings.Contains(rendered.String(), "Spawn") {
		t.Fatalf("highlighted code text was not rendered: %q", rendered.String())
	}
}

func TestHighlightedCodeFences(t *testing.T) {
	for _, tc := range []struct{ language, code, word string }{
		{"vue", "<script setup lang='ts'>interface Props {}</script>", "interface"},
		{"php", "echo $name;", "echo"},
		{"tsx", "const view = <Card active={true} />;", "Card"},
		{"gomod", "require example.org/lib v1.2.3", "require"},
		{"go.mod", "go 1.27.0", "1.27.0"},
		{"toml", "port = 8080", "8080"},
		{"dotenv", "export HOST=localhost", "export"},
		{"dockerfile", "FROM alpine", "FROM"},
		{"makefile", "build: main.go", "build"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			doc := Convert(Markdown{Value: "~~~" + tc.language + "\n" + tc.code + "\n~~~"}).Document
			code := markdownDOMFirst(doc, "code", "")
			span := markdownDOMText(code, "span", tc.word)
			if code == nil || code.AttrValue("class") != "syntax language-"+tc.language || span == nil || span.AttrValue("style") == "" {
				t.Fatalf("missing highlighted %q in %s", tc.word, doc)
			}
		})
	}
}
