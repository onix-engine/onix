package module

import (
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

// Engine protocols contain data only; consumers need no provider imports.
type TextRenderRequest struct {
	Text          string
	Size          float64
	Color         [4]float32
	Width, Height float32
	Alignment     scene.TextAlignment
}
type TextRenderResult struct {
	Output        RenderOutputHandle
	Width, Height float32
}
type SceneSwitchRequest struct {
	Scene   project.SceneID
	Startup project.SlotValue
	// Overlay keeps retained scenes visible beneath the new foreground scene.
	// The background scenes are paused and cannot receive input.
	Overlay bool
}

type ScenePreloadRequest struct {
	Scene   project.SceneID
	Startup project.SlotValue
}

type SceneActivationOptions struct {
	Startup project.SlotValue
	Overlay bool
}
type SceneStartup struct {
	From  project.SceneID
	Value project.SlotValue
}

// SceneSwitchResult reports the outcome to each live scene involved.
// Err can include resource or cleanup errors after the foreground changed.
// Use Manager().Active() to check which scene is active.
type SceneSwitchResult struct {
	Err      error
	From, To project.SceneID
}
