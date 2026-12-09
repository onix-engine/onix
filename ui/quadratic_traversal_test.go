package ui

import (
	"fmt"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
)

func quadraticButtonGroupFixture(count int) (*ecs.World, ecs.Entity, []ecs.Entity, ecs.Entity) {
	world := ecs.NewWorld()
	items := make([]ButtonGroupItem[int], count)
	for i := range items {
		items[i].Width = float32(i%3 + 1)
	}
	owner := SpawnButtonGroup(world, ButtonGroupOptions[int]{Items: items, Height: 20, Divider: &ButtonGroupDividerOptions{Width: 1}})
	syncButtonGroups(world, &Skin{})
	group := world.GetRef[ButtonGroup](owner)
	return world, owner, group.Buttons, world.GetRef[buttonGroupDividers](owner).visual
}

func TestButtonGroupDividerPrefixesRefreshWithControls(t *testing.T) {
	world, owner, items, dividers := quadraticButtonGroupFixture(4)
	check := func(want []float32, width float32) {
		t.Helper()
		syncButtonGroups(world, &Skin{})
		group, _ := world.Get[ButtonGroup](owner)
		if group.Width != width {
			t.Fatalf("group width=%v, want %v", group.Width, width)
		}
		rects := *world.GetRef[scene.UIVisualRects2D](dividers)
		if len(rects) != len(want) {
			t.Fatal(rects)
		}
		for i, rect := range rects {
			if rect.X != want[i]-.5 {
				t.Fatalf("divider %d=%v, want %v", i, rect.X, want[i]-.5)
			}
		}
	}
	check([]float32{1, 3, 6}, 7)
	SetControlBounds(world, items[0], 10, 20)
	check([]float32{10, 12, 15}, 16)
	world.Remove[Control](items[1])
	check([]float32{10, 14, 13}, 14)
	world.Despawn(items[2])
	check([]float32{10, 11, 11}, 11)
	if n := testing.AllocsPerRun(100, func() { syncButtonGroups(world, &Skin{}) }); n != 0 {
		t.Fatalf("warm divider sync allocated %v objects", n)
	}
	world.GetMut[ButtonGroup](owner).Buttons = items[:1]
	check([]float32{10}, 10)
	world.GetMut[ButtonGroup](owner).Buttons = items
	check([]float32{10, 11, 11}, 11)
	world.Despawn(owner)
	syncSurfaceElementVisibility(world)
	if world.GetRef[scene.Visibility](dividers).Visible {
		t.Fatal("dividers are still visible after despawning their group")
	}
}

func BenchmarkButtonGroupDividerTraversal(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			world, _, _, _ := quadraticButtonGroupFixture(count)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				syncButtonGroups(world, &Skin{})
			}
		})
	}
}
