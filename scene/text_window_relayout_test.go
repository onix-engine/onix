package scene

import (
	"slices"
	"strings"
	"testing"

	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
)

func windowRelayoutFixture(t testing.TB, mode TextWrapMode) (Text2D, string, string) {
	t.Helper()
	short := strings.Repeat("x\n", 400)
	dense := strings.Repeat("x", 6000) + strings.Repeat("\nx", 399)
	value := NewText2D(short)
	value.Font = notosanssc.NotoSansSCRegular
	value.WrapMode, value.WrapWidth = mode, 80
	if !value.ensureMeasuredLayout() {
		t.Fatal("measure failed")
	}
	value.glyphBand = textGlyphBand{top: 0, bottom: value.lines[0].height / 2, valid: true}
	return value, short, dense
}

func TestTextWindowRelayoutSizesCurrentDocument(t *testing.T) {
	t.Run("unwrapped", func(t *testing.T) { testTextWindowRelayout(t, TextWrapNone) })
	t.Run("tokens", func(t *testing.T) { testTextWindowRelayout(t, TextWrapTokens) })
}

func testTextWindowRelayout(t *testing.T, mode TextWrapMode) {
	value, short, dense := windowRelayoutFixture(t, mode)
	cycle := func() {
		value.SetValue(short)
		value.ensureLayout()
		value.SetValue(dense)
		value.ensureLayout()
	}
	cycle()
	if len(value.glyphs) != 6000 || len(value.lines) != 400 {
		t.Fatalf("glyphs=%d lines=%d", len(value.glyphs), len(value.lines))
	}
	full := NewText2D(dense)
	full.Font = value.Font
	full.WrapMode, full.WrapWidth = value.WrapMode, value.WrapWidth
	if !full.ensureLayout() {
		t.Fatal("full layout failed")
	}
	if !slices.Equal(value.lines, full.lines) || !slices.Equal(value.glyphs, full.glyphs[:6000]) {
		t.Fatal("windowed geometry differs from full layout")
	}
	// Shrinking the window releases its peak buffer, then growing it needs one
	// correctly sized allocation rather than repeated growth from stale offsets.
	if allocs := testing.AllocsPerRun(20, cycle); allocs > 2 {
		t.Fatalf("switching windowed documents allocated %g times; want at most 2", allocs)
	}
	if allocs := testing.AllocsPerRun(20, func() {
		value.changed = true
		value.ensureLayout()
	}); allocs != 0 {
		t.Fatalf("rebuilding a warm window allocated %g times", allocs)
	}
}

func BenchmarkTextWindowRelayout(b *testing.B) {
	value, short, dense := windowRelayoutFixture(b, TextWrapNone)
	cycle := func() { value.SetValue(short); value.ensureLayout(); value.SetValue(dense); value.ensureLayout() }
	cycle()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		cycle()
	}
}

func TestTextWindowRelayoutWrappedGeometry(t *testing.T) {
	for _, mode := range []TextWrapMode{TextWrapWords, TextWrapCharacters, TextWrapTokens} {
		for _, height := range []float32{0, 8, 27.3} {
			for _, withObject := range []bool{false, true} {
				value := NewText2D("old")
				value.Font = notosanssc.NotoSansSCRegular
				value.WrapMode, value.WrapWidth, value.LineHeight = mode, 85, height
				value.OutlineWidth = 1
				value.glyphBand = textGlyphBand{top: 100, bottom: 140, valid: true}
				if !value.ensureLayout() {
					t.Fatal("initial layout failed")
				}
				value.SetValue(strings.Repeat("AV界\tand_more words\n", 30))
				value.TabWidth = 30
				if withObject {
					value.InlineObjects = []TextInlineObject2D{{Start: 0, End: 1, Width: 20, Height: 50, Baseline: 40}}
				}
				full := value
				full.glyphBand = textGlyphBand{}
				full.glyphs, full.outlineGlyphs, full.lines, full.wrapRangeCache, full.layoutObjects = nil, nil, nil, nil, nil
				if !full.ensureLayout() || !value.ensureLayout() {
					t.Fatal("replacement layout failed")
				}
				if !slices.Equal(value.lines, full.lines) {
					t.Fatalf("line geometry changed: mode=%v height=%v object=%v", mode, height, withObject)
				}
				count := 0
				for index, glyph := range full.glyphs {
					if !value.inGlyphBand(full.lines[glyph.line].y) {
						continue
					}
					if count >= len(value.glyphs) || value.glyphs[count] != glyph || value.outlineGlyphs[count] != full.outlineGlyphs[index] {
						t.Fatalf("window glyph mismatch: mode=%v height=%v object=%v", mode, height, withObject)
					}
					count++
				}
				if count != len(value.glyphs) {
					t.Fatal("glyphs escaped the window")
				}
			}
		}
	}
}

func TestTextEditedHardLinesMatchFullLayout(t *testing.T) {
	for _, mode := range []TextWrapMode{TextWrapNone, TextWrapTokens, TextWrapCharacters} {
		const initial = "head\nAV\t界 word wrap\r\n\nlast\n"
		text := NewText2D(initial)
		text.Font = notosanssc.NotoSansSCRegular
		text.WrapMode, text.WrapWidth, text.LineHeight = mode, 48, 19.7
		text.OutlineWidth, text.LetterSpacing, text.TabWidth = 1, .25, 30
		text.glyphBand = textGlyphBand{top: 15, bottom: 114, valid: true}
		value := initial
		check := func() {
			t.Helper()
			full := NewText2D(value)
			full.Font = text.Font
			full.WrapMode, full.WrapWidth, full.LineHeight = mode, text.WrapWidth, text.LineHeight
			full.OutlineWidth, full.LetterSpacing, full.TabWidth = text.OutlineWidth, text.LetterSpacing, text.TabWidth
			full.glyphBand = text.glyphBand
			if !text.ensureLayout() || !full.ensureLayout() || text.layoutWidth != full.layoutWidth || text.layoutHeight != full.layoutHeight ||
				!slices.Equal(text.lines, full.lines) || !slices.Equal(text.wrapRangeCache, full.wrapRangeCache) ||
				!slices.Equal(text.glyphs, full.glyphs) || !slices.Equal(text.outlineGlyphs, full.outlineGlyphs) {
				t.Fatalf("layout mismatch for mode %v after edit: %q", mode, value)
			}
		}
		check()
		edit := func(start, end int, inserted string) {
			t.Helper()
			text.Value = text.Value.Replace(start, end, inserted)
			value = value[:start] + inserted + value[end:]
			check()
		}
		edit(0, 0, "\n")
		i := strings.Index(value, "word")
		edit(i, i+4, "字\nlong_identifier")
		i = strings.Index(value, "\r\n")
		edit(i, i+2, "")
		edit(strings.Index(value, "AV"), strings.Index(value, "last"), "x\n")
		edit(len(value), len(value), "tail\n\n")
		edit(len(value)-2, len(value), "")
		edit(0, len(value), "")
	}
}

func TestTextWindowAlternationReusesThenReleasesGlyphs(t *testing.T) {
	value, short, dense := windowRelayoutFixture(t, TextWrapNone)
	value.OutlineWidth = 1
	layout := func(text string) {
		value.SetValue(text)
		if !value.ensureLayout() {
			t.Fatal("layout failed")
		}
	}
	cycle := func() { layout(dense); layout(short) }
	cycle()
	if n := testing.AllocsPerRun(8, cycle); n != 0 {
		t.Fatalf("warmed window alternation allocated %g times", n)
	}
	if cap(value.glyphs) < 6000 || cap(value.outlineGlyphs) < 6000 {
		t.Fatal("alternating layouts dropped reusable glyph storage")
	}
	layout("x")
	if cap(value.glyphs) > 4096 || cap(value.outlineGlyphs) > 4096 {
		t.Fatal("sustained small layouts retained the dense document")
	}
}
