package main

import "github.com/onix-engine/onix"

func main() {
	app := onix.NewApp()
	app.SetRenderMode(onix.RenderOnDemand)
	launch := OnixLaunch()
	launch.Options = pelicanModuleOptions
	if err := app.RunModules[OnixContentProfile](launch); err != nil {
		panic(err)
	}
}
