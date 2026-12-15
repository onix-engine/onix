package scene

import (
	"errors"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

type testCameraSettings struct {
	Depth float32
	Mode  render.RenderViewMode
}

func testCameraOptions(settings *testCameraSettings) CameraRenderOptions {
	return CameraRenderOptions{DepthClear: settings.Depth, ViewMode: settings.Mode}
}

func TestRegisteredCameraPipelinePreservesPrioritySnapshotAndErrors(t *testing.T) {
	canvas := graphics.NewCanvas2D(nil, 200, 100)
	world := ecs.NewWorld()
	graphics.BindFrame(world, canvas)
	var drawn ecs.Entity
	drawError := errors.New("camera draw failed")
	RenderWorldFor(world).RegisterCameraRenderer[testCameraSettings](CameraPipeline3D, testCameraOptions, func(_ *graphics.Canvas2D, _ *ecs.World, camera ExtractedCamera) error {
		drawn = camera.Entity
		return drawError
	})
	base := NewCamera()
	base.Order = -1
	cameras := world.NewSpawner5[Camera, testCameraSettings, Camera2D, Projection, GlobalTransform]()
	configured := cameras.Spawn(base, testCameraSettings{Depth: .75, Mode: render.RenderViewPicking}, Camera2D{}, PerspectiveProjection3D(), GlobalTransform{Matrix: mgl32.Ident4()})
	fallback := SpawnCamera2D(world)
	version, _ := world.ComponentRevision[testCameraSettings]()
	context := ecs.SystemContext{World: world}
	if err := ExtractCameras(&context); err != nil {
		t.Fatal(err)
	}
	state := RenderWorldFor(world)
	if len(state.Cameras) != 2 || state.Cameras[0].Entity != configured || state.Cameras[0].Pipeline != CameraPipeline3D ||
		state.Cameras[0].DepthClear != .75 || state.Cameras[0].ViewMode != render.RenderViewPicking || state.Cameras[1].Entity != fallback {
		t.Fatalf("registered camera snapshot = %+v", state.Cameras)
	}
	if err := RenderCamerasSystem("").Run(world); !errors.Is(err, drawError) || drawn != configured {
		t.Fatalf("draw routing: entity=%v error=%v", drawn, err)
	}
	if current, _ := world.ComponentRevision[testCameraSettings](); current != version {
		t.Fatal("extraction marked camera settings changed")
	}
	mutation := world.MutationVersion()
	if allocations := testing.AllocsPerRun(100, func() {
		RenderWorldFor(world).RegisterCameraRenderer[testCameraSettings](CameraPipeline3D, testCameraOptions, nil)
	}); allocations != 0 || world.MutationVersion() != mutation {
		t.Fatalf("repeated registration: allocations=%v", allocations)
	}
	if allocations := testing.AllocsPerRun(100, func() {
		if err := ExtractCameras(&context); err != nil {
			panic(err)
		}
	}); allocations != 0 {
		t.Fatalf("camera extraction allocated %v times", allocations)
	}
	world.Remove[testCameraSettings](configured)
	if err := ExtractCameras(&context); err != nil {
		t.Fatal(err)
	}
	if state.Cameras[0].Pipeline != CameraPipeline2D || state.Cameras[0].DepthClear != 0 {
		t.Fatal("removing settings did not restore the 2D camera")
	}
}

func TestCameraRegistrationInvalidatesIdleInputWithoutTopologyChange(t *testing.T) {
	world := ecs.NewWorld()
	state := input.NewState()
	world.InsertResource(state)
	camera := spawnInputCameraForTest(t, world, 200, 100)
	if err := world.Insert(camera, testCameraSettings{}); err != nil {
		t.Fatal(err)
	}
	targets := world.NewSpawner4[GlobalTransform, Visibility, InputTarget2D, InputState2D]()
	target := targets.Spawn(GlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, InputTarget2D{Width: 20, Height: 20}, InputState2D{})
	system := DispatchInputEvents2DSystem("")
	run := func() {
		if err := system.Run(world); err != nil {
			t.Fatal(err)
		}
	}
	state.MoveMouse(100, 50)
	run()
	if !world.GetRef[InputState2D](target).Hovered {
		t.Fatal("initial 2D camera missed the world target")
	}
	state.EndFrame()
	run()
	structure := world.StructureVersion()
	RenderWorldFor(world).RegisterCameraRenderer[testCameraSettings](CameraPipeline3D, testCameraOptions, nil)
	if world.StructureVersion() != structure {
		t.Fatal("registration changed entity topology")
	}
	run()
	if world.GetRef[InputState2D](target).Hovered {
		t.Fatal("idle input retained the previous camera pipeline")
	}
	world.Remove[testCameraSettings](camera)
	run()
	if !world.GetRef[InputState2D](target).Hovered {
		t.Fatal("removing registered settings did not restore 2D picking")
	}
	if allocations := testing.AllocsPerRun(100, run); allocations != 0 {
		t.Fatalf("idle input allocated %v times", allocations)
	}
}

func TestRendererRegistrationOnlyInvalidatesDependentCaches(t *testing.T) {
	w := ecs.NewWorld()
	spawnInputCameraForTest(t, w, 320, 180)
	cache := w.ScopeValue[inputPickCache2D, inputPickCache2D]()
	cache.refresh(w, 0, 0)
	RegisterSpriteRenderer2D(w)
	if cache.refresh(w, 0, 0) {
		t.Fatal("creating the draw registry invalidated input")
	}
	state := RenderWorldFor(w)
	register := func() {
		RegisterSpriteRenderer2D(w)
		RegisterUIRenderer2D(w)
		RegisterTextRenderer2D(w)
		RegisterCameraRenderer2D(w)
		RegisterParticleRenderer2D(w)
		state.RegisterMaterial2D[customMaterial2DTest]()
	}
	register()
	revision := state.registry2D
	if cache.refresh(w, 0, 0) {
		t.Fatal("drawing registration invalidated input")
	}
	if n := testing.AllocsPerRun(50, register); n != 0 || state.registry2D != revision {
		t.Fatalf("repeat registration allocated %g or changed registry", n)
	}
	state.RegisterCameraRenderer[testCameraSettings](CameraPipeline3D, testCameraOptions, nil)
	if state.registry2D != revision || !cache.refresh(w, 0, 0) {
		t.Fatal("camera registration invalidated the wrong cache")
	}
}

func TestFallbackCameraCaptureAcrossScenes(t *testing.T) {
	w := ecs.NewWorld()
	fallback := spawnInputCameraForTest(t, w, 320, 180)
	w.GetMut[Camera](fallback).Fallback = true
	roots := w.NewSpawner1[SceneLayer]()
	back := roots.Spawn(SceneLayer{ID: 1, Order: 1})
	front := roots.Spawn(SceneLayer{ID: 2, Order: 2})
	targets := w.NewSpawner4[UIGlobalTransform, Visibility, InputTarget2D, Parent]()
	spawn := func(parent ecs.Entity) ecs.Entity {
		return targets.Spawn(UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, InputTarget2D{Width: 20, Height: 20}, Parent{Entity: parent})
	}
	first := spawn(front)
	second := spawn(back)
	cache := w.ScopeValue[inputPickCache2D, inputPickCache2D]()
	cache.refresh(w, second, fallback)
	if len(cache.cameras) != 2 || cache.lookup.camera == nil || cache.lookup.camera.Scene.ID != 1 {
		t.Fatal("capture lost the fallback camera of the lower scene")
	}
	picked, _, _, ok := pickInputTarget2D(cache.cameras, cache.targets, 1, 1)
	if !ok || picked.entity != first {
		t.Fatal("pick order did not match scene order")
	}
	explicit := spawnInputCameraForTest(t, w, 320, 180)
	if err := w.Insert(explicit, Parent{Entity: front}); err != nil {
		t.Fatal(err)
	}
	cache.refresh(w, second, fallback)
	if len(cache.cameras) != 2 || cache.cameras[1].defaultUI != explicit || cache.lookup.camera == nil {
		t.Fatal("authored camera replaced another scene's fallback")
	}
}
