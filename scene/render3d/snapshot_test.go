package render3d

import (
	"testing"
	"unsafe"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/scene"
)

func TestSharedSnapshotsKeepPerViewCPUAndGPUChoices(t *testing.T) {
	for _, pickingFirst := range []bool{false, true} {
		name := "GPU-first"
		if pickingFirst {
			name = "CPU-first"
		}
		t.Run(name, func(t *testing.T) {
			base := &meshTestDriver{}

			device := rendertest.Activate(t, &gpuMeshTestDriver{meshTestDriver: base})
			canvas := graphics.NewCanvas2D(device, 800, 600)
			w := ecs.NewWorld()
			graphics.BindFrame(w, canvas)
			Register(w)
			state := WorldFor(w)
			t.Cleanup(func() { _ = state.Dispose() })
			cameras := w.NewSpawner4[scene.Camera, Camera, scene.Projection, scene.GlobalTransform]()
			first := cameras.Spawn(scene.NewCamera(), Camera{}, scene.PerspectiveProjection3D(), scene.GlobalTransform{Matrix: mgl32.Ident4()})
			second := cameras.Spawn(scene.NewCamera(), Camera{}, scene.PerspectiveProjection3D(), scene.GlobalTransform{Matrix: mgl32.Translate3D(0, 0, 1)})
			picking, normal := second, first
			if pickingFirst {
				picking, normal = first, second
			}
			mesh := graphics.CubeMesh(1)
			t.Cleanup(func() { _ = mesh.Dispose() })
			mesh.MorphTargets = []graphics.MorphTarget{{PositionDelta: make([][3]float32, len(mesh.Vertices))}}
			meshes := w.NewSpawner3[Mesh, Deformation, scene.GlobalTransform]()
			meshes.Spawn(Mesh{Mesh: mesh}, Deformation{MorphWeights: []float32{.5}}, scene.GlobalTransform{Matrix: mgl32.Translate3D(0, 0, -5)})
			lights := w.NewSpawner2[DirectionalLight, scene.GlobalTransform]()
			sun := NewDirectionalLight()
			sun.Shadows = NewShadowSettings()
			lights.Spawn(sun, scene.GlobalTransform{Matrix: mgl32.Ident4()})
			frame := func() {
				if err := scene.ExtractCamerasSystem("").Run(w); err != nil {
					t.Fatal(err)
				}
				for i := range scene.RenderWorldFor(w).Cameras {
					camera := &scene.RenderWorldFor(w).Cameras[i]
					if camera.Entity == picking {
						camera.ViewMode = render.RenderViewPicking
					}
				}
				for _, system := range []ecs.SystemConfig{ExtractSystem(""), PrepareSystem(""), SortSystem("")} {
					if err := system.Run(w); err != nil {
						t.Fatal(err)
					}
				}
			}
			frame()
			cpu, gpu := state.views[picking], state.views[normal]
			if state.snapshotCount != 1 || len(cpu.extracted) != 1 || len(gpu.extracted) != 1 {
				t.Fatal("multiple cameras duplicated or lost the shared mesh payload")
			}
			c, g := cpu.extracted[0], gpu.extracted[0]
			if c.meshSnapshot3D != g.meshSnapshot3D || len(c.vertices) == 0 || len(g.vertices) != 0 || !g.meshHandle.Valid() {
				t.Fatal("CPU preparation changed another view's GPU choice/handle")
			}
			casters := 0
			for _, shadow := range gpu.shadow.views[:gpu.shadow.count] {
				for _, item := range shadow.extracted {
					if item.meshSnapshot3D != g.meshSnapshot3D || len(item.vertices) != 0 {
						t.Fatal("shadow duplicated the shared material or inherited CPU geometry")
					}
					casters++
				}
			}
			if casters == 0 {
				t.Fatal("fixture lost its shadow caster")
			}
			for _, view := range []*renderView3D{cpu, gpu} {
				view.appendPhase(view.opaque.items, false)
				if len(view.draws) != 1 || view.draws[0].Mesh.Valid() != (view == gpu) {
					t.Fatal("shared payload changed CPU/GPU draw submission")
				}
			}
			if n := testing.AllocsPerRun(100, frame); n != 0 {
				t.Fatalf("shared extraction/preparation allocated %g", n)
			}
		})
	}
}

func TestCulledCandidatesDoNotAllocateMaterialSnapshots(t *testing.T) {
	w, _ := memoryPreparationFixture(t, 0)
	cameras := w.NewSpawner4[scene.Camera, Camera, scene.Projection, scene.GlobalTransform]()
	cameras.Spawn(scene.NewCamera(), Camera{}, scene.PerspectiveProjection3D(), scene.GlobalTransform{Matrix: mgl32.Ident4()})
	mesh := graphics.CubeMesh(1)
	t.Cleanup(func() { _ = mesh.Dispose() })
	meshes := w.NewSpawner2[Mesh, scene.GlobalTransform]()
	var first ecs.Entity
	for i := range 4096 {
		e := meshes.Spawn(Mesh{Mesh: mesh}, scene.GlobalTransform{Matrix: mgl32.Translate3D(10000, 0, -5)})
		if i == 0 {
			first = e
		}
	}
	frame := func() {
		for _, system := range []ecs.SystemConfig{scene.ExtractCamerasSystem(""), ExtractSystem("")} {
			if err := system.Run(w); err != nil {
				t.Fatal(err)
			}
		}
	}
	frame()
	state := WorldFor(w)
	if state.snapshotCount != 0 || len(state.snapshotBlocks) != 0 {
		t.Fatal("fully culled meshes allocated large material snapshots")
	}
	w.GetMut[scene.GlobalTransform](first).Matrix[12] = 0
	frame()
	if state.snapshotCount != 1 {
		t.Fatal("first visible mesh did not capture a snapshot")
	}
	w.GetMut[scene.GlobalTransform](first).Matrix[12] = 10000
	for range reuse.RetentionFrames + 1 {
		frame()
	}
	if state.snapshotCount != 0 || len(state.snapshotBlocks) != 0 {
		t.Fatal("inactive shared snapshot blocks were not released")
	}
	t.Logf("shared payload=%d B, view reference=%d B, candidate=%d B", unsafe.Sizeof(meshSnapshot3D{}), unsafe.Sizeof(extractedMesh3D{}), unsafe.Sizeof(extractedMeshCandidate3D{}))
}

func TestSharedSnapshotIncludesShadowCasterOutsideCamera(t *testing.T) {
	w, _ := memoryPreparationFixture(t, 0)
	cameras := w.NewSpawner4[scene.Camera, Camera, scene.Projection, scene.GlobalTransform]()
	for range 2 {
		cameras.Spawn(scene.NewCamera(), Camera{}, scene.PerspectiveProjection3D(), scene.GlobalTransform{Matrix: mgl32.Ident4()})
	}
	mesh := graphics.CubeMesh(1)
	t.Cleanup(func() { _ = mesh.Dispose() })
	meshes := w.NewSpawner2[Mesh, scene.GlobalTransform]()
	meshes.Spawn(Mesh{Mesh: mesh}, scene.GlobalTransform{Matrix: mgl32.Translate3D(0, 0, 5)})
	light := NewPointLight()
	light.Shadows = NewPunctualShadowSettings()
	lights := w.NewSpawner2[PointLight, scene.GlobalTransform]()
	lights.Spawn(light, scene.GlobalTransform{Matrix: mgl32.Ident4()})
	for _, system := range []ecs.SystemConfig{scene.ExtractCamerasSystem(""), ExtractSystem(""), PrepareSystem("")} {
		if err := system.Run(w); err != nil {
			t.Fatal(err)
		}
	}
	state := WorldFor(w)
	if state.snapshotCount != 1 {
		t.Fatalf("shadow-only caster captured %d payloads, want 1", state.snapshotCount)
	}
	casters := 0
	for _, entity := range state.viewOrder {
		view := state.views[entity]
		if len(view.extracted) != 0 {
			t.Fatal("fixture's caster is visible to the main camera")
		}
		for _, shadow := range view.shadow.views[:view.shadow.count] {
			for _, item := range shadow.extracted {
				if item.meshSnapshot3D != state.snapshotAt(0) {
					t.Fatal("shadow views duplicated the off-camera caster")
				}
				casters++
			}
		}
	}
	if casters != 2 {
		t.Fatalf("shadow-only caster appeared %d times, want once per camera", casters)
	}
}

func TestSharedMaterialAndCandidateInvalidation(t *testing.T) {
	w, _ := memoryPreparationFixture(t, 0)
	cameras := w.NewSpawner4[scene.Camera, Camera, scene.Projection, scene.GlobalTransform]()
	cam := cameras.Spawn(scene.NewCamera(), Camera{}, scene.PerspectiveProjection3D(), scene.GlobalTransform{Matrix: mgl32.Ident4()})
	mesh := graphics.CubeMesh(1)
	t.Cleanup(func() { _ = mesh.Dispose() })
	material := graphics.NewStandardMaterial(graphics.White)
	meshes := w.NewSpawner4[Mesh, Material[graphics.StandardMaterial], scene.GlobalTransform, scene.RenderLayers]()
	spawn := func() ecs.Entity {
		return meshes.Spawn(Mesh{Mesh: mesh}, Material[graphics.StandardMaterial]{Material: material}, scene.GlobalTransform{Matrix: mgl32.Translate3D(0, 0, -5)}, scene.RenderLayer(0))
	}
	first := spawn()
	spawn()
	frame := func(count int) []extractedMesh3D {
		ctx := &ecs.SystemContext{World: w}
		if err := scene.ExtractCameras(ctx); err != nil {
			t.Fatal(err)
		}
		if err := extractRender3D(ctx); err != nil {
			t.Fatal(err)
		}
		if err := prepareRenderResources3D(ctx); err != nil {
			t.Fatal(err)
		}
		items := WorldFor(w).views[cam].extracted
		if len(items) != count {
			t.Fatalf("got %d meshes, want %d", len(items), count)
		}
		return items
	}
	items := frame(2)
	if items[0].materialSnapshot3D != items[1].materialSnapshot3D {
		t.Fatal("identical materials were duplicated")
	}
	material.BaseColor = graphics.Black
	if items[0].material.BaseColor != graphics.White {
		t.Fatal("snapshot borrowed an editable material")
	}
	if frame(2)[0].material.BaseColor != graphics.Black {
		t.Fatal("external material change was ignored")
	}
	w.GetMut[scene.GlobalTransform](first).Matrix[12] = 200
	frame(1)
	w.GetMut[scene.GlobalTransform](first).Matrix[12] = 0
	frame(2)
	*w.GetMut[scene.RenderLayers](first) = scene.RenderLayersNone()
	frame(1)
	mesh.Bounds.Center[0] = 200
	frame(0)
}
