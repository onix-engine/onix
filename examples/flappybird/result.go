package main

import "github.com/onix-engine/onix/module"

type SceneResult struct{}

func (*SceneResult) OnAction(c *module.Context, _ module.Signal) error {
	return c.Switch(module.SceneSwitchRequest{Scene: "main.json"})
}

func (*SceneResult) OnMessage(_ *module.Context, message module.Message) error {
	return switchError(message)
}
