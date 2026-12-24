package project

import (
	"image"
	"os"
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/rigby2d"
	"github.com/onix-engine/onix/scene"
)

func TestModRigby2DContentAppliesConfiguredAnimationBeforeFirstTick(t *testing.T) {
	// Generated from startup.json and startup.atlas with rigby2d.Preprocess.
	skeleton, err := os.ReadFile("../testdata/resources/rigby2d/startup.onix")
	if err != nil {
		t.Fatal(err)
	}
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 10, 10)), graphics.TextureOptions{Usage: graphics.ResourceUsageCPU})
	t.Cleanup(func() { _ = texture.Dispose() })
	resource, err := rigby2d.Load(skeleton, nil, map[string]*graphics.Texture{"page.png": texture})
	if err != nil {
		t.Fatal(err)
	}
	resources := newResources()
	cache := newResourceCache[string, *rigby2d.Resource](1)
	if err := cache.register("actor", func() (*rigby2d.Resource, error) { return resource, nil }, nil); err != nil {
		t.Fatal(err)
	}
	resources.rigs = cache
	bundle, err := resources.ModContent(ModComponents{Rigby2D: &ModRigby2DSpec{Source: Rigby2DSpec{ID: "actor"}, Animation: "move", Loop: true}})
	if err != nil {
		t.Fatal(err)
	}
	component, ok := bundle.Value[scene.Rigby2D]()
	if !ok || component.Player == nil {
		t.Fatal("Rigby2D content has no player")
	}
	minX, minY, maxX, maxY, valid := component.Player.Bounds()
	if !valid || minX != 15 || minY != -35 || maxX != 25 || maxY != -25 || component.Player.AnimationTime() != 0 {
		t.Fatalf("configured animation was not applied at time zero: (%g,%g)-(%g,%g)", minX, minY, maxX, maxY)
	}
}
