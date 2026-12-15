package scene

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/font"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/mgl32"
	onixtext "github.com/onix-engine/onix/text"
	"github.com/onix-engine/onix/text/piecetree"
)

func outputTestFont(t testing.TB) *onixtext.Font {
	t.Helper()
	data, err := os.ReadFile("../testdata/fonts/Noto_Sans_SC/static/NotoSansSC-Regular.ttf")
	if err != nil {
		t.Fatal(err)
	}
	f, err := onixtext.LoadFont(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Dispose(); err != nil {
			t.Error(err)
		}
	})
	return f
}

func TestRenderOutputLeasesAreIndependentAndRejectRecycledIdentity(t *testing.T) {
	f := outputTestFont(t)
	p := NewRenderOutputPool(2)
	released := 0
	h, err := p.TextBox(Text2D{Value: piecetree.FromString("Lease"), Font: f, FontSize: 18, DPI: 72, Color: graphics.White, Alpha: 1}, Size2D{}, func() error { released++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	consumer, err := h.Retain()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.Retain(); !errors.Is(err, ErrOutputCapacity) {
		t.Fatal("lease capacity not enforced")
	}
	if err = h.Release(); err != nil {
		t.Fatal(err)
	}
	if h.Valid() || !consumer.Valid() || released != 0 {
		t.Fatal("provider lease release invalidated consumer")
	}
	second, err := consumer.Retain()
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Release(); !errors.Is(err, ErrOutputReleased) || !second.Valid() {
		t.Fatal("old identity released a recycled lease")
	}
	if err = consumer.Release(); err != nil {
		t.Fatal(err)
	}
	if err = second.Release(); err != nil || released != 1 || p.Leases() != 0 {
		t.Fatal("last lease did not release output once")
	}
}

func TestRenderOutputFreezesLayoutAndComposesConsumerTransform(t *testing.T) {
	f := outputTestFont(t)
	value := Text2D{Value: piecetree.FromString("Output"), Font: f, FontSize: 18, DPI: 72, Color: graphics.White, Alpha: 1, Spans: []TextSpan2D{{Start: 0, End: 1, Color: graphics.White}}}
	if !value.ensureLayout() {
		t.Fatal("layout failed")
	}
	p := NewRenderOutputPool(4)
	h, err := p.TextBox(value, Size2D{Width: 50, Height: 12}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	value.SetValue("changed")
	value.Spans[0].Color = graphics.Black
	if !value.ensureLayout() || h.output().text.Value.String() != "Output" || h.output().text.Spans[0].Color != graphics.White {
		t.Fatal("producer modified frozen output")
	}
	w, hgt, ok := h.Size()
	if !ok || w != 50 || hgt != 12 {
		t.Fatalf("bounds %v %v", w, hgt)
	}
	world := ecs.NewWorld()
	b := ecs.NewBundle(3)
	b.Put(RenderOutput2D{Handle: h})
	b.Put(UIGlobalTransform{Matrix: mgl32.Translate3D(123, 45, 0)})
	b.Put(Visibility{Visible: true})
	b.Put(AnchorTopLeft)
	e := world.Spawn(b)
	snapshots := renderSnapshots2D{}
	hierarchy := frameRenderHierarchy2DCachePtr(world)
	items := snapshots.appendOutputRenderItems2D[UIGlobalTransform](world, hierarchy, nil, true)
	if len(items) == 0 || items[0].entity != e || items[0].transform[12] != 123 || items[0].transform[13] != 45 {
		t.Fatalf("output did not use consumer coordinates: %+v", items)
	}
	if items[0].clip.minX != 123 || items[0].clip.maxX != 173 || items[0].clip.maxY != 57 {
		t.Fatalf("output clip %+v", items[0].clip)
	}
	step := func() {
		snapshots.reset()
		items = snapshots.appendOutputRenderItems2D[UIGlobalTransform](world, hierarchy, items[:0], true)
	}
	for range 8 {
		step()
	}
	if allocs := testing.AllocsPerRun(100, step); allocs != 0 {
		t.Fatalf("stable output extraction: %v allocs", allocs)
	}
}

func TestRenderOutputKeepsDocumentSnapshot(t *testing.T) {
	source := piecetree.FromString(strings.Repeat("Snapshot\n", 600)).Replace(4, 4, "文")
	text := NewText2D(source)
	text.Font = outputTestFont(t)
	text.LineLayout = &TextLineLayout2D{Offsets: []float32{5}, Hidden: []TextHiddenLines2D{{Start: 12, End: 21}}, Revision: 1}
	w, _, ok := MeasureText2D(&text)
	if !ok || w <= 0 {
		t.Fatal(w, ok)
	}
	pool := NewRenderOutputPool(1)
	handle, err := pool.TextBox(text, Size2D{}, nil)
	if err != nil {
		t.Fatalf("source width %v, output: %v", w, err)
	}
	defer handle.Release()
	text.LineLayout.Offsets[0] = 10
	text.LineLayout.Hidden[0].End = 30
	frozen := &handle.output().text
	if ow, _, _ := handle.Size(); ow != w || frozen.Value != source || source.Materialized() {
		t.Fatalf("output width=%v, want %v with original unflattened snapshot", ow, w)
	}
	if frozen.LineLayout.Offsets[0] != 5 || frozen.LineLayout.Hidden[0].End != 21 {
		t.Fatal("producer modified frozen line layout")
	}
}

func TestRenderOutputFreezesPrelayoutAcrossTextChunks(t *testing.T) {
	source := piecetree.FromString("AB").Replace(1, 1, "文")
	text := NewText2D(source)
	text.Font = outputTestFont(t)
	text.WrapMode = TextWrapNone
	text.Prelayout = TextPrelayout2D{
		Glyphs: []font.PositionedGlyph{{Rune: 'A'}, {Rune: '文', PenX: 15}, {Rune: 'B', PenX: 35}},
		Width:  50, Height: 24, Revision: 1,
	}
	handle, err := NewRenderOutputPool(1).TextBox(text, Size2D{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Release()
	text.Prelayout.Glyphs[1].PenX = 99
	frozen := &handle.output().text
	if !frozen.prelayoutActive || frozen.Prelayout.Glyphs[1].PenX != 15 || source.Materialized() {
		t.Fatal("output did not preserve prelayout and snapshot")
	}
	if len(frozen.glyphs) != 3 || frozen.glyphs[2].byteIndex != 4 {
		t.Fatal("incorrect UTF-8 byte index after the inserted glyph")
	}
}
