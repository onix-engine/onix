package main

import "github.com/onix-engine/onix"

func main() {
	app := onix.NewApp()
	app.SetRenderMode(onix.RenderOnDemand)
	app.SetIdleEnabled(true)
	if err := OnixRun(app); err != nil {
		panic(err)
	}
}
