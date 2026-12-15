package markdown

import (
	"github.com/onix-engine/onix/scene"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
	engineui "github.com/onix-engine/onix/ui"
	"testing"
)

func TestMarkdownItalicAndBoldItalic(t *testing.T) {
	world := newUIWorld(t)
	style := DefaultMarkdownStyle(engineui.DefaultTheme())
	style.Font = notosanssc.NotoSansSCRegular
	style.BoldFont = notosanssc.NotoSansSCBold
	owner := SpawnMarkdown(world, MarkdownOptions{Width: 300, Value: "*italic* and ***both***", Style: &style})
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	italic, both := false, false
	for _, child := range markdownHTMLChildren(world, owner) {
		text, ok := world.Get[scene.Text2D](child)
		if !ok {
			continue
		}
		if text.Value.String() == "italic" {
			italic = text.Font == style.Font.Italic()
		}
		if text.Value.String() == "both" {
			both = text.Font == style.BoldFont.Italic()
		}
	}
	if !italic || !both {
		t.Fatalf("italic=%v bold italic=%v", italic, both)
	}
}
