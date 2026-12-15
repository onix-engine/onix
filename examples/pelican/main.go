package main

import (
	"github.com/onix-engine/onix"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/project"
)

// Main explicitly routes keyboard and owned HTML input to the game module.
type Main struct{}

func (*Main) OnMessage(c *module.Context, message module.Message) error {
	if message.Topic == module.InputTopic {
		return c.Forward("game", message)
	}
	return nil
}

func main() {
	compiled, source, err := project.OpenModuleProject()
	if err != nil {
		panic(err)
	}
	app := onix.NewApp()
	app.SetRenderMode(onix.RenderOnDemand)
	registry, err := OnixRegistry()
	if err != nil {
		panic(err)
	}
	if err := OnixInstallSystems(app); err != nil {
		panic(err)
	}
	if err := OnixOpenWindow(app, compiled.Spec, source); err != nil {
		panic(err)
	}
	if _, err := app.LoadModules[OnixContentProfile](compiled, registry, pelicanModuleOptions(source)); err != nil {
		panic(err)
	}
	if err := app.Run(); err != nil {
		panic(err)
	}
}
