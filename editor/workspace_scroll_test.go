package editor

import (
	"fmt"
	"strings"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/project/compiler"
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func TestWorkspaceBuildOutputWrapsBeforeSubmit(t *testing.T) {
	a := workspaceEditorFixture(t)
	world := ecs.NewWorld()
	a.action("debug.build")
	a.buildOptions.Platform, a.buildOptions.PackageFormat = BuildPlatformHarmonyOS, BuildPackageHAP
	a.buildOptions.ProjectDir = "/home/developer/workspace/onix/examples/flappybird"
	for _, long := range []bool{false, true} {
		if long {
			a.buildOptions.ProjectDir += strings.Repeat("/nested-directory", 16)
			a.changed()
		}
		syncWorkspaceTest(t, a, world)
		dialog := a.dialogUI.htmlDialogs["build"]
		output, _ := htmlui.NodeByID(world, dialog, "build-output")
		submit, _ := htmlui.NodeByID(world, dialog, "build-submit")
		path, visible := output.Bounds()
		button, ok := submit.Bounds()
		if !visible || !ok || path.X+path.Width >= button.X {
			t.Fatalf("output overlaps submit: %+v, %+v", path, button)
		}
		area, ok := output.ScrollContainer()
		if !ok {
			t.Fatal("build output has no overflow protection")
		}
		scroll, _ := world.Get[scene.UIScroll](area)
		if scroll.Horizontal || scroll.Vertical != long {
			t.Fatalf("unexpected wrapping for %q: %+v", a.buildOptions.outputDir(), scroll)
		}
	}
}

func TestWorkspaceBuildErrorScrollbars(t *testing.T) {
	a := workspaceEditorFixture(t)
	world := ecs.NewWorld()
	a.buildError = strings.Repeat("x", 256) + strings.Repeat("\ncompile error", 40)
	a.showWorkspaceDialog("build-error")
	syncWorkspaceTest(t, a, world)

	dialog := a.dialogUI.htmlDialogs["build-error"]
	body, _ := htmlui.NodeByID(world, dialog, "build-error-body")
	area, ok := body.ScrollContainer()
	if !ok {
		t.Fatal("missing build error scroll container")
	}
	scroll, _ := world.Get[scene.UIScroll](area)
	if !scroll.Horizontal || !scroll.Vertical || scroll.ScrollbarSize != 10 {
		t.Fatalf("expected thin scrollbars on both axes: %+v", scroll)
	}
	idle, ok := htmlui.NodeScrollStyle(world, dialog, "build-error-body")
	if !ok || !idle.HasTrackColor || idle.TrackColor.A != 0 || !idle.HasThumbColor || idle.ThumbColor.A == 0 {
		t.Fatalf("expected a visible thumb on a transparent track: %+v", idle)
	}
	if !htmlui.SetVisualHover(world, area, true) {
		t.Fatal("could not hover build output")
	}
	if err := htmlui.Sync(world); err != nil {
		t.Fatal(err)
	}
	hover, _ := htmlui.NodeScrollStyle(world, dialog, "build-error-body")
	if hover.ThumbColor == idle.ThumbColor || !hover.HasTrackColor || hover.TrackColor.A != 0 {
		t.Fatalf("expected hover to highlight only the thumb: %+v", hover)
	}

	a.showWorkspaceDialog("run-failure")
	syncWorkspaceTest(t, a, world)
	output, ok := htmlui.NodeScrollStyle(world, a.dialogUI.htmlDialogs["run-failure"], htmlDialogFieldID("run-failure", "output"))
	if !ok || output != idle {
		t.Fatalf("build and run output use different scrollbar styles: %+v and %+v", idle, output)
	}
}

func TestWorkspaceOutlinerLongListScrolls(t *testing.T) {
	a := workspaceEditorFixture(t)
	for i := range 100 {
		a.Document.Scene().Spec.Modules = append(a.Document.Scene().Spec.Modules, compiler.ModInstanceSpec{ID: fmt.Sprintf("row-%d", i), Mod: "empty"})
	}
	world := ecs.NewWorld()
	syncWorkspaceTest(t, a, world)
	control, ok := htmlui.ControlByID(world, a.shell, "scene:main.json")
	if !ok {
		t.Fatal("missing scene heading")
	}
	content, ok := world.Get[htmlui.ScrollContent](control)
	if !ok {
		t.Fatal("scene list has no scroll container")
	}
	scroll, ok := world.Get[scene.UIScroll](content.Area)
	if !ok || !scroll.Vertical || scroll.ContentSize[1] <= scroll.ViewportSize[1] {
		t.Fatalf("long list is not scrollable: %+v", scroll)
	}
	if scroll.Horizontal {
		t.Fatal("scene list has an unnecessary horizontal scrollbar")
	}
	if scroll.ViewportSize[1] > a.layout().Files.H-34 {
		t.Fatalf("list viewport extends beyond panel: %+v", scroll)
	}
	if err := scene.SyncUIGlobalTransformSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	in := input.NewState()
	world.InsertResource(in)
	layout := a.layout()
	in.MoveMouse(float64(layout.Files.X+40), float64(layout.Files.Y+60))
	in.ScrollMouse(0, -1)
	if err := scene.UIScrollSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	scroll, _ = world.Get[scene.UIScroll](content.Area)
	if scroll.Position[1] >= 0 {
		t.Fatalf("wheel did not scroll the list: %+v", scroll)
	}
	position := scroll.Position
	a.selectInstance("row-20")
	syncWorkspaceTest(t, a, world)
	control, _ = htmlui.ControlByID(world, a.shell, "scene:main.json")
	content, _ = world.Get[htmlui.ScrollContent](control)
	scroll, _ = world.Get[scene.UIScroll](content.Area)
	if scroll.Position != position {
		t.Fatalf("selection reset list scroll: got %v, want %v", scroll.Position, position)
	}
	a.Document.Scene().Spec.Modules = a.Document.Scene().Spec.Modules[:3]
	a.changed()
	syncWorkspaceTest(t, a, world)
	if shortScroll := a.outlinerScroll(world); shortScroll != nil && (shortScroll.Vertical || shortScroll.Position[1] != 0) {
		t.Fatalf("short list retained overflow or invalid scroll position: %+v", shortScroll)
	}
}
