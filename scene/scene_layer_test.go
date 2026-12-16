package scene

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/internal/smallsort"
	"github.com/onix-engine/onix/mgl32"
)

func TestSceneLayersOrderWorldAndUIAndIsolateCameras(t *testing.T) {
	canvas := graphics.NewCanvas2D(nil, 320, 180)
	w := ecs.NewWorld()
	graphics.BindFrame(w, canvas)
	RegisterSpriteRenderer2D(w)
	roots := w.NewSpawner2[SceneLayer, Visibility]()
	back := roots.Spawn(SceneLayer{ID: 1, Order: 1}, Visibility{Visible: true})
	front := roots.Spawn(SceneLayer{ID: 2, Order: 2, Overlay: true}, Visibility{Visible: true})
	fallback := SpawnCamera2D(w)
	w.GetMut[Camera](fallback).Fallback = true
	frontCamera := SpawnCamera2D(w)
	if err := w.Insert(frontCamera, Parent{Entity: front}); err != nil {
		t.Fatal(err)
	}
	// Local UI order must not put an old scene above the foreground's world.
	sprite := NewSprite2D()
	sprite.Width, sprite.Height = 20, 20
	sprite.Shape = RoundedRectShape2D(graphics.White, 0)
	ui := w.NewSpawner5[Sprite2D, UIGlobalTransform, Visibility, Parent, UIStackIndex]()
	uiEntity := ui.Spawn(sprite, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, Parent{Entity: back}, 1000)
	world := w.NewSpawner4[Sprite2D, GlobalTransform, Visibility, Parent]()
	worldEntity := world.Spawn(sprite, GlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, Parent{Entity: front})
	if err := ExtractCamerasSystem("").Run(w); err != nil {
		t.Fatal(err)
	}
	if err := ExtractRender2DSystem("").Run(w); err != nil {
		t.Fatal(err)
	}
	state := RenderWorldFor(w)
	if len(state.Cameras) != 2 || state.Cameras[0].Scene.ID != 1 || state.Cameras[1].Scene.ID != 2 || state.Cameras[1].Camera.Clear {
		t.Fatalf("overlay/fallback cameras: %+v", state.Cameras)
	}
	if len(state.Items2D) != 2 || state.Items2D[0].entity != uiEntity || state.Items2D[1].entity != worldEntity {
		t.Fatal("foreground world was sorted below background UI")
	}
	for _, camera := range state.Cameras {
		items := visibleRenderItems2D(w, state.Items2D, camera)
		if len(items) != 1 || state.Items2D[items[0]].scene.ID != camera.Scene.ID {
			t.Fatal("camera collected another scene's content")
		}
	}
}

func TestRenderBatchesDoNotCombineSeparateScenes(t *testing.T) {
	w := ecs.NewWorld()
	items := []renderItem2D{
		{scene: SceneLayer{ID: 2, Order: 2}, entity: 1},
		{scene: SceneLayer{ID: 1, Order: 1}, entity: 10},
	}
	smallsort.SortFunc(items, compareRenderPhaseItem2D)
	batches := 0
	drawRenderPhase2D(graphics.NewCanvas2D(nil, 320, 180), w, items, DrawViews2D{}, false, func(*renderItem2D) bool { return true }, func(batch renderBatch2D, _ renderViewport2D, begin bool) {
		if !begin || batch.end-batch.start != 1 {
			t.Fatal("batch crossed a scene boundary")
		}
		batches++
	})
	if batches != 2 {
		t.Fatal("missing scene batch")
	}
}

func TestSceneLayerChangesInvalidateInputPicking(t *testing.T) {
	w := ecs.NewWorld()
	graphics.BindFrame(w, graphics.NewCanvas2D(nil, 200, 100))
	RegisterSpriteRenderer2D(w)
	state := input.NewState()
	w.InsertResource(state)
	camera := spawnInputCameraForTest(t, w, 200, 100)
	if err := w.Insert(camera, SceneLayer{ID: 1, Order: 1}); err != nil {
		t.Fatal(err)
	}
	sprite := NewSprite2D()
	sprite.Width, sprite.Height = 20, 20
	sprite.Shape = RoundedRectShape2D(graphics.White, 0)
	s := w.NewSpawner6[Sprite2D, GlobalTransform, Visibility, InputTarget2D, InputState2D, SceneLayer]()
	item := s.Spawn(sprite, GlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, InputTarget2D{Width: 20, Height: 20}, InputState2D{}, SceneLayer{ID: 2, Order: 2})
	if err := ExtractCamerasSystem("").Run(w); err != nil {
		t.Fatal(err)
	}
	if err := ExtractRender2DSystem("").Run(w); err != nil {
		t.Fatal(err)
	}
	r := RenderWorldFor(w)
	if len(r.Cameras) != 1 || len(r.Items2D) != 1 {
		t.Fatal(len(r.Cameras), len(r.Items2D))
	}
	screen := visibleRenderItems2D(w, r.Items2D, r.Cameras[0])
	state.MoveMouse(100, 50)
	if err := DispatchInputEvents2DSystem("").Run(w); err != nil {
		t.Fatal(err)
	}
	if len(screen) != 0 || w.GetRef[InputState2D](item).Hovered {
		t.Errorf("layer 1 camera, layer 2 target: visible items = %d, hovered = %t", len(screen), w.GetRef[InputState2D](item).Hovered)
	}

	state.EndFrame()
	w.GetMut[SceneLayer](item).ID = 1
	if err := DispatchInputEvents2DSystem("").Run(w); err != nil {
		t.Fatal(err)
	}
	if !w.GetRef[InputState2D](item).Hovered {
		t.Fatal("idle target did not update")
	}
	state.EndFrame()
	w.GetMut[SceneLayer](camera).ID = 2
	if err := DispatchInputEvents2DSystem("").Run(w); err != nil {
		t.Fatal(err)
	}
	if w.GetRef[InputState2D](item).Hovered {
		t.Fatal("idle camera did not update")
	}
}

func TestCameraLayerResolvesNearestRootAndChecksAllAncestors(t *testing.T) {
	w := ecs.NewWorld()
	canvas := graphics.NewCanvas2D(nil, 320, 180)
	roots := w.NewSpawner3[SceneLayer, Visibility, Activity]()
	root := roots.Spawn(SceneLayer{ID: 10}, Visibility{Visible: true}, Activity{})
	parents := w.NewSpawner2[Parent, Activity]()
	module := parents.Spawn(Parent{root}, Activity{Active: true})
	layers := w.NewSpawner2[SceneLayer, Parent]()
	nearest := SceneLayer{ID: 0, Order: 2, Overlay: true}
	layer := layers.Spawn(nearest, Parent{module})
	camera := SpawnCamera2D(w)
	if err := w.Insert(camera, Parent{layer}); err != nil {
		t.Fatal(err)
	}
	var cameras []ExtractedCamera
	check := func(rendered, interactive bool) {
		t.Helper()
		cameras = collectCameras(w, cameras, nil, canvas)
		if (len(cameras) == 1) != rendered || rendered && cameras[0].Scene != nearest {
			t.Fatalf("render cameras = %+v, want visible=%t layer=%v", cameras, rendered, nearest)
		}
		cameras = collectCameras(w, cameras, nil, nil)
		if (len(cameras) == 1) != interactive || interactive && cameras[0].Scene != nearest {
			t.Fatalf("input cameras = %+v, want interactive=%t layer=%v", cameras, interactive, nearest)
		}
	}
	check(true, false)
	w.GetMut[Activity](root).Active = true
	check(true, true)
	w.GetMut[Activity](module).Active = false
	check(false, false)
	w.GetMut[Activity](module).Active = true
	w.GetMut[Visibility](root).Visible = false
	check(false, false)
}
