package scene

import (
	"image"
	"os"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/rigby2d"
)

//go:generate go run ./testdata/rigby2d_batch.go

type rigby2DBatchTestDriver struct {
	canvasTestDriver
	draws int
}

func (*rigby2DBatchTestDriver) CreateMesh([]render.Vertex3D, []uint32) (render.MeshHandle, error) {
	return render.NewHandle[render.MeshResource](1, 1), nil
}
func (*rigby2DBatchTestDriver) DestroyMesh(render.MeshHandle) error { return nil }
func (d *rigby2DBatchTestDriver) DrawMeshes(batch render.MeshBatch3D) error {
	d.draws += len(batch.Draws)
	return nil
}

func TestRigby2DSharedBatchRollsBackCulledDrawsAndReclaimsCapacity(t *testing.T) {
	driver := &rigby2DBatchTestDriver{canvasTestDriver: canvasTestDriver{viewport: render.Rect{Width: 100, Height: 80}}}
	device := rendertest.Activate(t, driver)
	canvas := graphics.NewCanvas2D(device, 100, 80)
	t.Cleanup(func() { _ = canvas.FinishFrame() })
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 10, 10)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault})
	t.Cleanup(func() { _ = texture.Dispose() })
	rigby2DBatchIR, err := os.ReadFile("../testdata/resources/rigby2d/startup.onix")
	if err != nil {
		t.Fatal(err)
	}
	resource, err := rigby2d.Load(rigby2DBatchIR, nil, map[string]*graphics.Texture{"page.png": texture})
	if err != nil {
		t.Fatal(err)
	}
	player := Rigby2D{Player: rigby2d.NewPlayer(resource)}
	items := []renderItem2D{
		{content: &player, transform: mgl32.Translate3D(20, 20, 0), ui: true},
		{content: &player, transform: mgl32.Translate3D(200, 20, 0), ui: true},
		{content: &player, transform: mgl32.Translate3D(40, 20, 0), ui: true},
	}
	world := ecs.NewWorld()
	scratch := world.FrameValue[rigby2DBatchKey, rigby2DScratch]()
	scratch.batch.Vertices = make([]render.Vertex3D, 0, 4096)
	scratch.batch.Indices = make([]uint32, 0, 8192)
	scratch.batch.Instances = make([]render.Instance3D, 0, 128)
	scratch.batch.Draws = make([]render.MeshDraw3D, 0, 128)
	viewport := renderViewport2D{clipFromLayer: canvas.ProjectionMatrix(), active: true}
	other := &canvasTestDriver{}
	rendertest.Activate(t, other)
	for _, count := range []int{2, 3} {
		drawRigby2DBatch(canvas, world, renderItemList2D{items: items, count: count}, viewport)
		batch := &scratch.batch
		if len(batch.Vertices) != (count-1)*4 || len(batch.Indices) != (count-1)*6 || len(batch.Draws) != 1 || batch.Draws[0].IndexCount != uint32(len(batch.Indices)) || len(batch.Instances) != 1 {
			t.Fatalf("culled append corrupted the visible draw range: vertices=%d indices=%d draws=%v", len(batch.Vertices), len(batch.Indices), batch.Draws)
		}
		if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || other.nextID != 0 || !batch.Draws[0].Texture.Valid() || batch.Draws[0].Texture != gotHandle {
			t.Fatal("Rigby2D draw did not use the canvas device for its texture")
		}
		for _, index := range batch.Indices {
			if int(index) >= len(batch.Vertices) {
				t.Fatal("culled append left an index outside visible geometry")
			}
		}
	}
	frame := func() {
		scratch.trim()
		drawRigby2DBatch(canvas, world, renderItemList2D{items: items, count: len(items)}, viewport)
		if err := canvas.FinishFrame(); err != nil {
			t.Fatal(err)
		}
	}
	for range reuse.RetentionFrames + 2 {
		frame()
	}
	if cap(scratch.batch.Vertices) > 64 || cap(scratch.batch.Indices) > 96 || cap(scratch.batch.Instances) > 2 || cap(scratch.batch.Draws) > 8 {
		t.Fatal("shared Rigby2D batch retained its peak geometry capacity")
	}
	if allocations := testing.AllocsPerRun(100, frame); allocations != 0 {
		t.Fatalf("warm Rigby2D draw allocated %v times", allocations)
	}
	if driver.draws < 100 {
		t.Fatal("regression did not submit the shared geometry to the driver")
	}
}
