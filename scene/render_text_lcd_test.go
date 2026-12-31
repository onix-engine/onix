package scene

import (
	"math"
	"strings"
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
)

type lcdBatchDriver struct {
	colors    []render.Color
	instances []render.Instance2D
	canvasTestDriver
	draws   int
	uploads int
	blend   render.BlendState
}

func (d *lcdBatchDriver) SetBlend(value render.BlendState) error {
	d.blend = value
	return nil
}

func (d *lcdBatchDriver) DrawSprites(batch render.SpriteBatch) error {
	if d.instances != nil {
		d.instances = append(d.instances, batch.Instances...)
	}
	d.draws += len(batch.Draws)
	d.sprites += len(batch.Instances)
	d.colors = append(d.colors, d.blend.Constant)
	return nil
}

func (d *lcdBatchDriver) UpdateTextures([]render.TextureUpdate) error {
	d.uploads++
	return nil
}

func lcdBatchFixture(t testing.TB, value string) (*graphics.Canvas2D, *Text2D, *lcdBatchDriver) {
	t.Helper()

	driver := &lcdBatchDriver{}
	device := rendertest.Activate(t, driver)
	canvas := graphics.NewCanvas2D(device, 20000, 100)
	text := NewText2D(value)
	text.Font, text.LCD = notosanssc.NotoSansSCRegular, true
	text.Color = graphics.ColorFromRGBA(40, 100, 200, 255)
	return canvas, &text, driver
}

func TestSidewaysTextMatchesRotatedGrayscale(t *testing.T) {
	canvas, text, driver := lcdBatchFixture(t, "Source control")
	text.FontSize = 13
	draw := func(matrix mgl32.Mat4) []render.Instance2D {
		driver.instances = driver.instances[:0]
		driver.colors = driver.colors[:0]
		if !DrawScreenText2D(canvas, text, matrix, AnchorTopLeft) {
			t.Fatal("missing text")
		}
		if err := canvas.FinishFrame(); err != nil {
			t.Fatal(err)
		}
		return driver.instances
	}
	for _, tc := range []struct{ zoom, dpr float32 }{{1, 1}, {1.25, 1}, {-1, 2}, {1.1, 1.5}} {
		zoom := tc.zoom
		// Compare the same fractional origin and physical font size in both orientations.
		canvas.SetRasterScale(float64(absFloat32(zoom)) * float64(tc.dpr))
		text.LCD = false
		driver.instances = make([]render.Instance2D, 0, 16)
		want := draw(mgl32.Translate3D(8.25, -40.375, 0))
		canvas.SetRasterScale(float64(tc.dpr))
		text.LCD = true
		driver.instances = make([]render.Instance2D, 0, 16)
		matrix := mgl32.Translate3D(40.375*zoom, 8.25*zoom, 0).
			Mul4(mgl32.HomogRotate3DZ(math.Pi / 2)).Mul4(mgl32.Scale3D(zoom, zoom, 1))
		got := draw(matrix)
		if len(got) == 0 || len(got) != len(want) {
			t.Fatalf("zoom %v: got %d glyphs, want %d", zoom, len(got), len(want))
		}
		for i, glyph := range got {
			m := want[i].Model
			rotated := [6]float32{0, -zoom * m[4], -zoom * m[5], zoom * m[0], 0, zoom * m[2]}
			for j, v := range rotated {
				if !nearFloat32(glyph.Model[j], v) {
					t.Fatalf("zoom %v glyph %d: got %v, want %v", zoom, i, glyph.Model, rotated)
				}
			}
			if glyph.TextureModel != want[i].TextureModel || glyph.Color != want[i].Color {
				t.Fatalf("zoom %v glyph %d: expected matching grayscale coverage", zoom, i)
			}
		}
		if n := testing.AllocsPerRun(50, func() { draw(matrix) }); n != 0 {
			t.Fatalf("warm sideways drawing allocated %g times", n)
		}
	}
}

func TestLCDTextBatchesGlyphsAndUploads(t *testing.T) {
	canvas, text, driver := lcdBatchFixture(t, strings.Repeat("Text", 250))
	draw := func() {
		t.Helper()
		if !DrawScreenText2D(canvas, text, mgl32.Ident4(), AnchorTopLeft) {
			t.Fatal("missing text")
		}
		if err := canvas.FinishFrame(); err != nil {
			t.Fatal(err)
		}
	}
	for _, opacity := range []float32{1, .5} {
		text.Color.A = opacity
		driver.draws, driver.sprites, driver.uploads = 0, 0, 0
		draw()
		if driver.draws != 1 || driver.sprites != 1000 {
			t.Fatalf("LCD text: %d draws, %d instances; want one draw for 1000 glyphs", driver.draws, driver.sprites)
		}
		if driver.uploads > 2 {
			t.Fatalf("glyph uploads were not batched per atlas: %d submissions", driver.uploads)
		}
		if canvas.BlendState() != render.PremultipliedAlphaBlend {
			t.Fatal("LCD text leaked its blend state")
		}
	}
	if allocations := testing.AllocsPerRun(100, func() {
		driver.colors = driver.colors[:0]
		draw()
	}); allocations != 0 {
		t.Fatalf("warm LCD drawing allocated %g times", allocations)
	}
}

func TestLCDTextColorRunsKeepPainterOrder(t *testing.T) {
	canvas, text, driver := lcdBatchFixture(t, "RedGreenBlue")
	text.LetterSpacing = -6 // Exercise overlapping glyphs without reordering.
	text.Spans = []TextSpan2D{
		{Start: 0, End: 3, Color: graphics.ColorFromRGBA(255, 0, 0, 255)},
		{Start: 3, End: 8, Color: graphics.ColorFromRGBA(0, 255, 0, 128)},
		{Start: 8, End: 12, Color: graphics.ColorFromRGBA(0, 0, 255, 255)},
	}
	DrawScreenText2D(canvas, text, mgl32.Ident4(), AnchorTopLeft)
	if err := canvas.FinishFrame(); err != nil {
		t.Fatal(err)
	}
	want := []render.Color{{R: 1}, {G: 1}, {B: 1}}
	if driver.draws != len(want) || driver.sprites != 12 || len(driver.colors) != len(want) {
		t.Fatalf("color runs: %d draws, %d instances, colors=%v", driver.draws, driver.sprites, driver.colors)
	}
	for index, color := range want {
		if driver.colors[index] != color {
			t.Fatalf("color run %d = %v, want %v", index, driver.colors[index], color)
		}
	}
}

func BenchmarkLCDText1000Glyphs(b *testing.B) {
	canvas, text, driver := lcdBatchFixture(b, strings.Repeat("Text", 250))
	DrawScreenText2D(canvas, text, mgl32.Ident4(), AnchorTopLeft)
	canvas.FinishFrame()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		driver.colors = driver.colors[:0]
		driver.draws = 0
		DrawScreenText2D(canvas, text, mgl32.Ident4(), AnchorTopLeft)
		if err := canvas.FinishFrame(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(driver.draws), "draws/op")
}
