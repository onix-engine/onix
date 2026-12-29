package editor

import (
	"path/filepath"
	"strings"
	"sync"

	editorresources "github.com/onix-engine/onix/editor/resources"
	"github.com/onix-engine/onix/ui/html"
)

type welcomeComponentProps struct {
	Paths     []string
	Root      rect
	Panel     rect
	CloseRect rect
	NewRect   rect
	OpenRect  rect
}

type welcomeComponentState struct{ rows editorVNodeView }

var (
	welcomeDefinitionsOnce sync.Once
	welcomeDefinition      *html.Definition[welcomeComponentProps, welcomeComponentState]
	welcomeDefinitionErr   error
)

func editorWelcomeDefinitions() (*html.Definition[welcomeComponentProps, welcomeComponentState], error) {
	welcomeDefinitionsOnce.Do(func() {
		welcomeDefinition, welcomeDefinitionErr = html.DefineScoped(
			html.NewTemplate(editorresources.DialogHTML("welcome")), "", html.Behavior[welcomeComponentProps, welcomeComponentState]{Render: renderWelcome})
	})
	return welcomeDefinition, welcomeDefinitionErr
}

func renderWelcome(context html.RenderContext[welcomeComponentProps, welcomeComponentState], view *html.View) {
	props := context.Props
	b := &context.State.rows
	b.reset()
	b.dialogRoot(view, props.Root)
	view.Attr("panel", "style", strings.TrimPrefix(b.rectStyle(props.Panel), "position:absolute;"))
	view.Attr("logo", "src", "onix-dialog/welcome-logo")
	view.Attr("close", "style", b.welcomeRectStyle(relativeRect(props.CloseRect, props.Panel)))
	view.Attr("new", "style", b.welcomeRectStyle(relativeRect(props.NewRect, props.Panel)))
	view.Attr("open", "style", b.welcomeRectStyle(relativeRect(props.OpenRect, props.Panel)))
	componentHidden(view, "empty", len(props.Paths) != 0)
	for index, path := range props.Paths {
		id := b.indexed("welcome-recent-", index)
		row := rect{X: 24, Y: 136 + float32(index)*48, W: props.Panel.W - 48, H: 42}
		remove := rect{X: row.W - 34, Y: 8, W: editorCompactControlHeight, H: editorCompactControlHeight}
		b.open("div", id, "id", id, "class", "welcome-recent-row", "style", b.welcomeRectStyle(row))
		b.open("button", "button", "id", b.join(id, "-button"), "class", "welcome-row-button", "type", "button")
		b.text("img", "icon", "", "id", b.join(id, "-icon"), "class", "welcome-row-icon", "src", "onix-titlebar/folder.svg", "alt", "")
		b.text("span", "name", filepath.Base(path), "id", b.join(id, "-name"), "class", "welcome-row-name")
		b.text("span", "path", path, "id", b.join(id, "-path"), "class", "welcome-row-path")
		b.close()
		b.open("button", "remove", "id", b.join(id, "-remove"), "class", "welcome-row-remove icon-only", "type", "button", "aria-label", "Remove", "style", b.welcomeRectStyle(remove))
		b.text("img", "remove-icon", "", "src", "onix-titlebar/trash-2.svg", "alt", "")
		b.close()
		b.close()
	}
	view.Keyed("recent", b.nodes())
}

func relativeRect(value, origin rect) rect {
	return rect{X: value.X - origin.X, Y: value.Y - origin.Y, W: value.W, H: value.H}
}

func (b *editorViewStrings) welcomeRectStyle(bounds rect) string {
	buf := appendRectStyle(b.scratch, bounds)
	return b.retain(append(buf, ";right:auto;bottom:auto"...))
}
