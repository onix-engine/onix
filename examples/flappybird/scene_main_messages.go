package main

import "github.com/onix-engine/onix/module"

type SceneMain struct {
	Restart module.Out[module.Signal]
}

func (m *SceneMain) Resume(_ *module.Context, _ module.SceneStartup) error {
	return m.Restart.Emit(module.Signal{})
}

func (*SceneMain) OnGameOver(c *module.Context, _ module.Signal) error {
	return c.Switch(module.SceneSwitchRequest{Scene: "result.json", Overlay: true})
}

func (*SceneMain) OnMessage(_ *module.Context, message module.Message) error {
	return switchError(message)
}

func switchError(message module.Message) error {
	if result, ok := message.Value[module.SceneSwitchResult](); ok {
		return result.Err
	}
	return nil
}
