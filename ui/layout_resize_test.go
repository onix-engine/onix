package ui

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
)

func TestWidgetStretchCommitsFinalDimensionsOnce(t *testing.T) {
	world := ecs.NewWorld()
	parents := world.NewSpawner1[scene.Size2D]()
	parent := parents.Spawn(scene.Size2D{Width: 100, Height: 80})
	widget := NewWidget()
	widget.AlignLeft, widget.AlignRight, widget.AlignTop, widget.AlignBottom = true, true, true, true
	widget.Left, widget.Right, widget.Top, widget.Bottom = scene.Px(2), scene.Px(3), scene.Px(4), scene.Px(5)
	nodes := world.NewSpawner7[Widget, scene.Parent, scene.UITransform, scene.Size2D, scene.InputTarget2D, scene.InputBlocker2D, scene.Anchor]()
	child := nodes.Spawn(widget, scene.Parent{Entity: parent}, scene.NewUITransform(),
		scene.Size2D{Width: 20, Height: 10},
		scene.InputTarget2D{Width: 20, Height: 10, Receiver: parent, PassThrough: true},
		scene.InputBlocker2D{Width: 20, Height: 10, Receiver: parent, PassThrough: true}, scene.AnchorTopLeft)
	sizeVersion, _ := world.ComponentRevision[scene.Size2D]()
	targetVersion, _ := world.ComponentRevision[scene.InputTarget2D]()
	blockerVersion, _ := world.ComponentRevision[scene.InputBlocker2D]()
	widgetVersion, _ := world.ComponentRevision[Widget]()
	syncUIWidgets(world)
	size := world.GetRef[scene.Size2D](child)
	target := world.GetRef[scene.InputTarget2D](child)
	blocker := world.GetRef[scene.InputBlocker2D](child)
	if size.Width != 95 || size.Height != 71 || target.Width != 95 || target.Height != 71 || blocker.Width != 95 || blocker.Height != 71 {
		t.Fatal("stretched visual and input dimensions diverged")
	}
	if target.Receiver != parent || !target.PassThrough || blocker.Receiver != parent || !blocker.PassThrough {
		t.Fatal("resizing changed input behavior")
	}
	currentSize, _ := world.ComponentRevision[scene.Size2D]()
	currentTarget, _ := world.ComponentRevision[scene.InputTarget2D]()
	currentBlocker, _ := world.ComponentRevision[scene.InputBlocker2D]()
	if currentSize != sizeVersion+1 || currentTarget != targetVersion+1 || currentBlocker != blockerVersion+1 {
		t.Fatal("dual-axis stretch wrote intermediate dimensions")
	}
	if current, _ := world.ComponentRevision[Widget](); current != widgetVersion {
		t.Fatal("layout marked its configuration as changed")
	}
	version := world.MutationVersion()
	if allocations := testing.AllocsPerRun(100, func() { syncUIWidgets(world) }); allocations != 0 || world.MutationVersion() != version {
		t.Fatalf("unchanged layout: allocations=%v, mutation=%d, want %d", allocations, world.MutationVersion(), version)
	}
}
