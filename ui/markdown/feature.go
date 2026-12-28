package markdown

import (
	"github.com/onix-engine/onix"
	"github.com/onix-engine/onix/ecs"
	engineui "github.com/onix-engine/onix/ui"
)

// Feature installs Markdown conversion on top of the HTML UI runtime.
// Set omitMarkdownHighlighting in resources/packages.json for plain fenced code.
type Feature struct{}

func (Feature) InstallMarkdown(app *onix.App) error {
	if err := app.InstallSystems[onix.UIHTML](); err != nil {
		return err
	}
	engineui.RegisterRuntimeExtension(app.World, engineui.RuntimeExtension{Sync: syncMarkdown})
	return nil
}

func syncMarkdown(context *ecs.SystemContext) error {
	if context != nil && context.World != nil {
		syncMarkdownComponents(context.World)
	}
	return nil
}
