package markdown

import "github.com/onix-engine/onix/ecs"

// MarkdownSystem runs the Markdown-to-HTML conversion stage without invoking
// the complete UI synchronization pipeline. Feature integrations use it when
// registering the optional runtime extension.
func MarkdownSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "markdown_sync"
	}
	return ecs.SystemConfig{Name: name, System: syncMarkdown}
}
