package main

import (
	"maps"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

// Load the real project and generated registry without opening an editor/window.
func TestProjectInputAndLayout(t *testing.T) {
	compiled, source, err := project.OpenModuleProject()
	if err != nil {
		t.Fatal(err)
	}
	registry, err := OnixRegistry()
	if err != nil {
		t.Fatal(err)
	}
	world := ecs.NewWorld()
	runtime, err := module.New[OnixContentProfile](world, compiled, registry, OnixModuleOptions(source))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err = runtime.Manager().StartEntry(); err != nil {
		t.Fatal(err)
	}
	if err = htmlui.Sync(world); err != nil {
		t.Fatal(err)
	}
	var page ecs.Entity
	for entity := range world.Query[htmlui.Surface]().All {
		page = entity
	}
	surface, ok := world.Get[htmlui.Surface](page)
	if !ok || surface.Font == nil || surface.BoldFont == nil || surface.Font == surface.BoldFont {
		t.Fatal("2048 needs bundled regular and bold fonts for Web")
	}
	// Check the faces directly so system fallback cannot hide missing glyphs.
	for _, path := range []string{"resources/game/game.html", "resources/game/mod.go"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range string(data) {
			if r >= ' ' && (surface.Font.GlyphIndex(r) == 0 || surface.BoldFont.GlyphIndex(r) == 0) {
				t.Fatalf("missing glyph %q from %s, regenerate the font subsets per README.md", r, path)
			}
		}
	}
	nodeText := func(id string) string {
		t.Helper()
		node, ok := htmlui.NodeByID(world, page, id)
		if !ok {
			t.Fatal("missing node", id)
		}
		markup, err := node.Serialize()
		if err != nil {
			t.Fatal(err)
		}
		return markup[strings.IndexByte(markup, '>')+1 : strings.LastIndexByte(markup, '<')]
	}
	assertTileText := func() {
		t.Helper()
		want := make(map[string]int)
		for i := range 16 {
			if value := nodeText("value-" + strconv.Itoa(i)); value != "" && value != "0" {
				want[value]++
			}
		}
		got := make(map[string]int)
		record := func(value string, fontSize float64) {
			if value != "0" && fontSize >= 24 && fontSize <= 44 {
				if _, err := strconv.ParseUint(value, 10, 32); err == nil {
					got[value]++
				}
			}
		}
		for _, access := range world.Query[scene.Text2D]().All {
			text := access.Ref()
			if text.Value.Len() != 0 && len(text.Prelayout.Glyphs) == 0 {
				t.Fatalf("text %q requires general layout in a prelayout-only project", text.Value.String())
			}
			record(text.Value.String(), text.FontSize)
		}
		if list, ok := world.Get[*scene.UIPaintList2D](page); ok {
			for box := range list.Boxes {
				if box.Text.Font == nil {
					continue
				}
				var text strings.Builder
				for _, glyph := range box.Text.Layout.Glyphs {
					text.WriteRune(glyph.Rune)
				}
				record(text.String(), box.Text.FontSize)
			}
		}
		if !maps.Equal(got, want) {
			t.Fatalf("emitted tile values %v, want %v", got, want)
		}
	}
	assertTileText()
	if err := htmlui.Sync(world); err != nil {
		t.Fatal(err)
	}
	assertTileText()
	key := func(code input.KeyCode) {
		t.Helper()
		if err := runtime.HandleInput(scene.InputEvent{Kind: scene.InputEventKeyDown, Key: code}); err != nil {
			t.Fatal(err)
		}
		if err := runtime.Dispatch(); err != nil {
			t.Fatal(err)
		}
		if err := htmlui.Sync(world); err != nil {
			t.Fatal(err)
		}
		assertTileText()
	}
	key(input.KeyLeft)
	if nodeText("moves") == "0" {
		key(input.KeyRight)
	}
	if nodeText("moves") != "1" {
		t.Fatal("keyboard input did not reach the game through the scene")
	}
	key(input.KeyZ)
	if nodeText("moves") != "0" || nodeText("score") != "0" {
		t.Fatal("undo did not update the retained UI")
	}
	key(input.KeyR)
	undo, ok := htmlui.ControlByID(world, page, "undo")
	if !ok {
		t.Fatal("missing undo button")
	}
	control, _ := world.Get[htmlui.Control](undo)
	if !control.Disabled {
		t.Fatal("undo must be disabled after restart")
	}
	// Check logical geometry headlessly; visual acceptance remains manual.
	for _, id := range []string{"cell-0", "cell-15"} {
		node, ok := htmlui.NodeByID(world, page, id)
		if !ok {
			t.Fatal("missing cell", id)
		}
		bounds, ok := node.Bounds()
		if !ok || bounds.Width != 101 || bounds.Height != 101 {
			t.Fatal("unexpected cell geometry", id, bounds)
		}
	}
	if err := runtime.HandleHTMLEvent(htmlui.Event{Entity: page, ID: "right", Kind: htmlui.EventClick}); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Dispatch(); err != nil {
		t.Fatal(err)
	}
	if err := runtime.HandleHTMLEvent(htmlui.Event{Entity: page, ID: "left", Kind: htmlui.EventClick}); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Dispatch(); err != nil {
		t.Fatal(err)
	}
	if nodeText("moves") == "0" {
		t.Fatal("HTML button events did not reach the game")
	}
}
