package html

import (
	"math"
	"testing"

	"github.com/onix-engine/onix/ecs"
	onixfont "github.com/onix-engine/onix/font"
	"github.com/onix-engine/onix/scene"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
	onixtext "github.com/onix-engine/onix/text"
)

func TestHTMLFlexButtonPaintsLabelAtLayoutBaseline(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `
		<style>
			button { display:flex; align-items:center; height:36px; gap:6px }
			img { width:16px; height:16px }
			span { font:13px/18px ui; text-box-trim:trim-both; text-box-edge:cap alphabetic }
		</style>
		<button id="button"><img id="icon" src="icon.svg"><span id="label">模型</span></button>
	`)
	control := incrementalControl(t, world, owner, "button")
	label := incrementalHTMLNode(t, world, owner, "label")
	icon := incrementalHTMLNode(t, world, owner, "icon")
	face, err := onixfont.Parse(notosanssc.NotoSansSCRegular.Data)
	if err != nil {
		t.Fatal(err)
	}
	alternate := onixtext.NewFont(face)
	t.Cleanup(func() { _ = alternate.Dispose() })
	// Exercise a second font's vertical metrics with deterministic glyph data.
	face.Hhea.Ascent += 200
	face.Hhea.Descent -= 100

	for _, font := range []*onixtext.Font{notosanssc.NotoSansSCRegular, alternate} {
		world.GetMut[Surface](owner).Font = font
		incrementalSync(t, world)
		state := world.GetRef[htmlRenderState](owner)
		iconBox := state.BoxRenderings[icon.node].Box.BorderBox()
		wantCenter := iconBox.Y + iconBox.Height/2
		capHeight := float64(font.CapHeight()) * 13 / float64(font.Head.UnitsPerEm)
		var glyphs int
		for entity, access := range world.Query[ControlText]().All {
			if access.Ref().Control != control {
				continue
			}
			text := world.GetRef[scene.Text2D](entity)
			if text == nil || htmlEntityNode(world, entity).Parent != label.node {
				continue
			}
			layout := text.Prelayout
			if len(layout.Glyphs) == 0 {
				t.Fatal("button label lost its HTML glyph positions")
			}
			for _, glyph := range layout.Glyphs {
				glyphs++
				if center := glyph.Y - capHeight/2; math.Abs(center-wantCenter) > 1e-6 {
					t.Errorf("%c center = %g, icon center = %g", glyph.Rune, center, wantCenter)
				}
			}
		}
		if glyphs != 2 {
			t.Fatalf("rendered %d label glyphs, want 2", glyphs)
		}
	}
}

func TestHTMLControlFontKeepsTabWidthAcrossSiblingHover(t *testing.T) {
	face, err := onixfont.Parse(append([]byte(nil), notosanssc.NotoSansSCRegular.Data...))
	if err != nil {
		t.Fatal(err)
	}
	face.Metrics[face.GlyphIndex(' ')].AdvanceWidth += 1000
	codeFont := onixtext.NewFont(face)
	t.Cleanup(func() { _ = codeFont.Dispose() })
	world, owner := incrementalHTMLFixture(t, `<button id="row">File</button><textarea id="editor" style="width:200px;height:100px;font-size:13px;white-space:pre;tab-size:2">&#9;source</textarea><style>#row:hover{background:#445566}</style>`)
	control := incrementalControl(t, world, owner, "editor")
	row := incrementalControl(t, world, owner, "row")
	if err := world.Insert(control, ControlTextFont{Font: codeFont}); err != nil {
		t.Fatal(err)
	}
	// Pencode installs its selected code face before the next HTML sync.
	var entity ecs.Entity
	for candidate, access := range world.Query[ControlText]().All {
		if access.Ref().Control == control {
			entity = candidate
			break
		}
	}
	text := world.GetMut[scene.Text2D](entity)
	if text == nil {
		t.Fatal("editor text missing")
	}
	text.Font = codeFont
	text.TabWidth, _ = ControlTextTabWidth(world, control, text)
	advance, _ := codeFont.FontFace(text.FontSize, text.DPI).GlyphAdvance(' ')
	want := float32(advance) / 64 * 2
	check := func() {
		t.Helper()
		text := world.GetRef[scene.Text2D](entity)
		if text == nil || text.Font != codeFont || text.TabWidth != want {
			t.Fatalf("editor font or tab width changed: %+v, want width %v", text, want)
		}
	}
	for _, hovered := range [...]bool{true, false, true, false} {
		if !SetControlHover(world, row, hovered) {
			t.Fatal("sibling hover failed")
		}
		check()
		incrementalSync(t, world)
		check()
	}
	// A full reconciliation (for example resizing) must honor the binding too.
	world.GetMut[Surface](owner).Width += 20
	incrementalSync(t, world)
	check()
	if allocs := testing.AllocsPerRun(100, func() {
		incrementalSync(t, world)
	}); allocs != 0 {
		t.Fatalf("stable bound editor sync allocated %g times", allocs)
	}
}
