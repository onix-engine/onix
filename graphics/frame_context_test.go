package graphics

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/render"
	"testing"
)

func TestFrameContextUsesWorldCanvas(t *testing.T) {
	a, b := &meshLifecycleDriver{}, &meshLifecycleDriver{}
	first, err := render.NewDevice(a)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Destroy()
	second, err := render.NewDevice(b)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Destroy()
	wa, wb := ecs.NewWorld(), ecs.NewWorld()
	ca, cb := NewCanvas2D(first, 100, 60), NewCanvas2D(second, 200, 80)
	fa, fb := BindFrame(wa, ca), BindFrame(wb, cb)
	second.Activate()
	if DeviceFor(wa) != first || CanvasFor(wa) != ca || DeviceFor(wb) != second || CanvasFor(wb) != cb || CanvasFor(ecs.NewWorld()) != nil {
		t.Fatal("world frames share an implicit destination")
	}
	if n := testing.AllocsPerRun(100, func() { BindFrame(wa, ca) }); n != 0 {
		t.Fatalf("warm frame binding allocated %v times", n)
	}
	if BindFrame(wa, cb) != fa || DeviceFor(wa) != second || CanvasFor(wa) != cb || FrameFor(wb) != fb {
		t.Fatal("rebinding changed frame ownership")
	}
}

func TestGPUOnlyTextureRegionBeforeFirstExplicitUpload(t *testing.T) {
	driver := &textureTestDriver{}
	device, err := render.NewDevice(driver)
	if err != nil {
		t.Fatal(err)
	}
	defer device.Destroy()
	texture := CreateEmptyTexture(2, 2, render.TextureFormatR8, TextureOptions{Usage: ResourceUsageGPU})
	defer texture.Dispose()
	texture.UpdateRegions([]TextureRegionUpdate{{X: 1, Y: 1, Width: 1, Height: 1, Pixels: []byte{173}}})
	if driver.next != 0 {
		t.Fatal("CPU patch implicitly created GPU residency")
	}
	if gotHandle, uploadErr := texture.RenderHandleFor(device); uploadErr != nil || !gotHandle.Valid() || len(driver.createdPixels) != 4 || driver.createdPixels[3] != 173 {
		t.Fatal("first explicit upload lost pending GPU-only texture patch")
	}
}
