package ui

import (
	"math"
	"strings"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func TestHTMLTextareaOverflowPreservesRoundedBorder(t *testing.T) {
	world := ecs.NewWorld()
	RegisterRuntimeFeature[HTMLRenderer](world)
	const style = "display:block;box-sizing:border-box;width:664px;height:345px;margin:0;padding:16px;background:#12151c;border:2px solid #353d50;border-radius:18px;overflow:"
	html := htmlui.New(`<div id="frame" style="width:700px;height:380px;overflow:hidden;background:#1a1e28"><textarea id="ed" style="` + style + `auto"></textarea></div>`)
	html.Width, html.Height, html.Font = 720, 400, notosanssc.NotoSansSCRegular
	bundle := ecs.NewBundle(1)
	bundle.Put(html)
	owner := world.Spawn(bundle)
	verify := func(width, height, inset float32) {
		t.Helper()
		if err := SyncSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		if err := scene.SyncUIGlobalTransformSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		control := htmlControlByID(t, world, owner, "ed")
		sprite := world.GetRef[scene.Sprite2D](control)
		if sprite.Shape.BorderWidth != 2 || sprite.Shape.Radius != 18 {
			t.Fatalf("missing rounded border: %+v", sprite.Shape)
		}
		checkClip := func(entity ecs.Entity, want scene.ClipRect2D) {
			t.Helper()
			got, ok := world.GetRef[scene.UIGlobalTransform](entity).ClipRect()
			if !ok || got != want {
				t.Errorf("entity %v clip = %+v, want %+v", entity, got, want)
			}
		}
		checkClip(control, scene.ClipRect2D{Width: min(width, 664), Height: min(height, 345)})
		padding := scene.ClipRect2D{X: inset, Y: inset, Width: min(width-inset, 664-2*inset), Height: min(height-inset, 345-2*inset)}
		text, _ := htmlTextareaValueText(t, world, control)
		checkClip(text, padding)
		for entity, access := range world.Query[htmlui.ControlVisual]().All {
			if access.Ref().Control == control {
				checkClip(entity, padding)
			}
		}
	}
	verify(700, 380, 2)
	textarea, _ := htmlui.NodeByID(world, owner, "ed")
	textarea.SetAttribute("style", style+"hidden")
	verify(700, 380, 2)
	frame, _ := htmlui.NodeByID(world, owner, "frame")
	frame.SetAttribute("style", "width:600px;height:300px;overflow:hidden")
	verify(600, 300, 2)
	textarea.SetAttribute("style", style+"visible")
	verify(600, 300, 0)
}

func TestHTMLTextareaScrollbarsInheritRoundedOverflowClip(t *testing.T) {
	world := ecs.NewWorld()
	RegisterRuntimeFeature[HTMLRenderer](world)
	value := strings.Repeat("long source ", 40) + "\n" + strings.Repeat("line\n", 40)
	html := htmlui.New(`<div id="frame" style="width:120px;height:80px;overflow:hidden;border-radius:8px"><textarea id="ed" style="display:block;box-sizing:border-box;width:140px;height:100px;margin:0;padding:0;border:0;white-space:pre;overflow:scroll">` + value + `</textarea></div>`)
	html.Width, html.Height, html.Font = 300, 200, notosanssc.NotoSansSCRegular
	bundle := ecs.NewBundle(1)
	bundle.Put(html)
	owner := world.Spawn(bundle)
	for range 2 {
		if err := SyncSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
	}
	control := htmlControlByID(t, world, owner, "ed")
	verifyClip := func(width, height float32) {
		t.Helper()
		if err := scene.SyncUIGlobalTransformSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		controlGlobal, _ := world.Get[scene.UIGlobalTransform](control)
		clip, ok := controlGlobal.ClipRect()
		if !ok || clip.Width != width || clip.Height != height {
			t.Fatalf("textarea lost its ancestor overflow bounds: %+v, ok=%v", clip, ok)
		}
		count := 0
		for entity, access := range world.Query2[htmlui.ControlVisual, scene.Size2D]().All {
			visual, size := access.A.Get(), access.B.Get()
			if visual.Control != control || visual.Kind < htmlui.ControlVisualScrollTrackHorizontal || visual.Kind > htmlui.ControlVisualScrollThumbVertical {
				continue
			}
			if size.Width <= 0 || size.Height <= 0 {
				t.Fatalf("scrollbar part %v is not visible: %+v", visual.Kind, size)
			}
			global, _ := world.Get[scene.UIGlobalTransform](entity)
			want := controlGlobal
			want.Matrix = global.Matrix
			// Compare the full transform value so this checks the inherited
			// rounded mask as well as the rectangular scissor bounds.
			if global != want {
				t.Fatalf("scrollbar part %v escaped the textarea's inherited rounded clip", visual.Kind)
			}
			count++
		}
		if count != 4 {
			t.Fatalf("scrollbar parts = %d, want 4", count)
		}
	}
	verifyClip(120, 80)
	frame, _ := htmlui.NodeByID(world, owner, "frame")
	frame.SetAttribute("style", "width:110px;height:70px;overflow:hidden;border-radius:12px")
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	textarea := world.GetMut[Textarea](control)
	textarea.ScrollX, textarea.ScrollY = 1e6, 1e6
	if err := SyncAfterLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	verifyClip(110, 70)
	frame.SetAttribute("style", "width:160px;height:120px;overflow:hidden;border-radius:12px")
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	verifyClip(140, 100)
}

func TestHTMLTextareaScrollUsesCSSContentBox(t *testing.T) {
	world := ecs.NewWorld()
	RegisterRuntimeFeature[HTMLRenderer](world)
	const boxStyle = "box-sizing:border-box;margin:0;padding:7px 11px 19px 23px;border:3px solid red;font-size:13px;line-height:20px;white-space:pre;tab-size:2"
	value := strings.Repeat("long source ", 40) + "\n" + strings.Repeat("line\n", 40)
	html := htmlui.New(`<textarea id="ed" style="width:300px;height:140px;` + boxStyle + `">` + value + `</textarea>`)
	html.Width, html.Height, html.Font = 500, 300, notosanssc.NotoSansSCRegular
	bundle := ecs.NewBundle(1)
	bundle.Put(html)
	owner := world.Spawn(bundle)
	for range 2 {
		if err := SyncSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
	}
	control := htmlControlByID(t, world, owner, "ed")
	verifyTracks := func(width, height float32) {
		t.Helper()
		geometry, ok := textareaScrollGeometryFor(world, control)
		if !ok || geometry.trackX != 3 || geometry.trackY != 3 || geometry.verticalX+geometry.barSize != width-3 || geometry.horizontalY+geometry.barSize != height-3 {
			t.Fatalf("scrollbar tracks must follow the inside of the border: %+v", geometry)
		}
		if geometry.trackWidth != width-6-geometry.barSize || geometry.trackHeight != height-6-geometry.barSize {
			t.Fatalf("tracks must span the padding box and exclude the scrollbar corner: %+v", geometry)
		}
		if textareaScrollAxisAt(geometry, width-4, 4) != textareaScrollAxisVertical || textareaScrollAxisAt(geometry, 4, height-4) != textareaScrollAxisHorizontal {
			t.Fatal("scrollbars do not accept input along the inside border edges")
		}
		for entity, access := range world.Query3[Relation[SurfaceStyle], scene.UITransform, scene.Size2D]().All {
			if access.A.Ref().Owner != control {
				continue
			}
			position, size := access.B.Get(), access.C.Get()
			if world.Has[Part[ScrollTrackVerticalPart]](entity) && (position.Translation.X.Value+size.Width != width-3 || position.Translation.Y.Value != 3 || size.Height != geometry.trackHeight) {
				t.Fatal("painted vertical track does not match the edge hit area")
			}
			if world.Has[Part[ScrollTrackHorizontalPart]](entity) && (position.Translation.Y.Value+size.Height != height-3 || position.Translation.X.Value != 3 || size.Width != geometry.trackWidth) {
				t.Fatal("painted horizontal track does not match the edge hit area")
			}
		}
	}
	verifyTracks(300, 140)
	field := world.GetMut[TextField](control)
	field.Caret, field.Anchor, field.Focused = 0, 0, true
	if err := SyncAfterLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	textarea := world.GetMut[Textarea](control)
	textarea.ScrollX, textarea.ScrollY = 64, 40
	for range 5 {
		if err := SyncAfterLayoutSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		_, transform := htmlTextareaValueText(t, world, control)
		if transform.Translation.X.Value != 26-64 || transform.Translation.Y.Value != 10-40 {
			t.Fatalf("CSS origin drifted after scrolling: %+v", transform.Translation)
		}
		caret, _ := world.Get[scene.UITransform](htmlCaretVisual(t, world, control))
		if caret.Translation != transform.Translation {
			t.Fatal("caret did not move with the value in the same layout pass")
		}
	}
	geometry, ok := textareaScrollGeometryFor(world, control)
	if !ok || geometry.viewportWidth != 260 || geometry.viewportHeight != 108 {
		t.Fatalf("asymmetric CSS content geometry = %+v, ok=%v", geometry, ok)
	}
	node, _ := htmlui.NodeByID(world, owner, "ed")
	node.SetAttribute("style", "width:340px;height:160px;"+boxStyle)
	for range 2 {
		if err := SyncSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
	}
	geometry, ok = textareaScrollGeometryFor(world, control)
	if !ok || geometry.viewportWidth != 300 || geometry.viewportHeight != 128 {
		t.Fatalf("resized CSS content geometry = %+v, ok=%v", geometry, ok)
	}
	verifyTracks(340, 160)
}

func TestHTMLTextareaFollowTailOnContentAndViewportChanges(t *testing.T) {
	world := ecs.NewWorld()
	RegisterRuntimeFeature[HTMLRenderer](world)
	html := htmlui.New(`<textarea id="log" readonly style="width:200px;height:100px;padding:7px 9px;white-space:pre-wrap">` + strings.Repeat("line\n", 30) + `</textarea>`)
	html.Width, html.Height, html.Font = 400, 300, notosanssc.NotoSansSCRegular
	bundle := ecs.NewBundle(1)
	bundle.Put(html)
	owner := world.Spawn(bundle)
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	control := htmlControlByID(t, world, owner, "log")
	world.GetMut[Textarea](control).FollowTail = true
	verifyTail := func() {
		t.Helper()
		if err := SyncAfterLayoutSystem("").Run(world); err != nil {
			t.Fatal(err)
		}
		geometry, ok := textareaScrollGeometryFor(world, control)
		textarea, _ := world.Get[Textarea](control)
		want := max(geometry.contentHeight-geometry.viewportHeight, 0)
		if !ok || want <= 0 || math.Abs(float64(textarea.ScrollY-want)) > .01 {
			t.Fatalf("tail offset = %g, want %g", textarea.ScrollY, want)
		}
	}
	verifyTail()
	world.GetMut[Textarea](control).ScrollY = 0
	if err := SyncAfterLayoutSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	if state, _ := world.Get[Textarea](control); state.ScrollY != 0 {
		t.Fatal("idle synchronization prevented reading earlier log lines")
	}
	field := world.GetMut[TextField](control)
	field.Focused, field.Caret, field.Anchor = true, 0, 0
	htmlui.SetControlValue(world, control, field.Value+strings.Repeat("latest line wraps across the viewport ", 10))
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	verifyTail()
	node, _ := htmlui.NodeByID(world, owner, "log")
	node.SetAttribute("style", "width:120px;height:60px;padding:7px 9px;white-space:pre-wrap")
	if err := SyncSystem("").Run(world); err != nil {
		t.Fatal(err)
	}
	verifyTail()
}

func TestHTMLTextareaTabSizeUsesNumberAndLength(t *testing.T) {
	for _, size := range []string{"2", "30px", "0"} {
		world := ecs.NewWorld()
		RegisterRuntimeFeature[HTMLRenderer](world)
		html := htmlui.New(`<textarea id="ed" style="width:300px;height:100px;white-space:pre;tab-size:` + size + `">A&#9;B</textarea>`)
		html.Width, html.Height, html.Font = 400, 200, notosanssc.NotoSansSCRegular
		bundle := ecs.NewBundle(1)
		bundle.Put(html)
		owner := world.Spawn(bundle)
		for range 2 {
			if err := SyncSystem("").Run(world); err != nil {
				t.Fatal(err)
			}
		}
		control := htmlControlByID(t, world, owner, "ed")
		entity, _ := htmlTextareaValueText(t, world, control)
		text, _ := world.Get[scene.Text2D](entity)
		want := float32(30)
		if size == "2" {
			face := text.Font.FontFace(text.FontSize, text.DPI)
			advance, _ := face.GlyphAdvance(' ')
			want = float32(advance) / 64 * 2
		} else if size == "0" {
			want = 0
		}
		if math.Abs(float64(text.TabWidth-want)) > .001 {
			t.Fatalf("tab-size:%s interval = %v, want %v", size, text.TabWidth, want)
		}
	}
}
