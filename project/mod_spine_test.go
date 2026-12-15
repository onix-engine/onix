package project

import (
	"image"
	"os"
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/spine"
)

func TestModSpineContentAppliesConfiguredAnimationBeforeFirstTick(t *testing.T) {
	// Generated from startup.json and startup.atlas with spine.Preprocess.
	skeleton, err := os.ReadFile("../testdata/resources/spine/startup.onix")
	if err != nil {
		t.Fatal(err)
	}
	texture := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 10, 10)), graphics.TextureOptions{Usage: graphics.ResourceUsageCPU})
	t.Cleanup(func() { _ = texture.Dispose() })
	resource, err := spine.Load(skeleton, nil, texture)
	if err != nil {
		t.Fatal(err)
	}
	resources := newResources()
	cache := newResourceCache[string, *spine.Resource](1)
	if err := cache.register("actor", func() (*spine.Resource, error) { return resource, nil }, nil); err != nil {
		t.Fatal(err)
	}
	resources.spines = cache
	bundle, err := resources.ModContent(ModComponents{Spine: &ModSpineSpec{Source: SpineSpec{ID: "actor"}, Animation: "move", Loop: true}})
	if err != nil {
		t.Fatal(err)
	}
	component, ok := bundle.Value[scene.Spine2D]()
	if !ok || component.Player == nil {
		t.Fatal("Spine content has no player")
	}
	minX, minY, maxX, maxY, valid := component.Player.Bounds()
	if !valid || minX != 15 || minY != 25 || maxX != 25 || maxY != 35 || component.Player.AnimationTime() != 0 {
		t.Fatalf("configured animation was not applied at time zero: (%g,%g)-(%g,%g)", minX, minY, maxX, maxY)
	}
}
