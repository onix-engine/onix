package html

import (
	"reflect"
	"testing"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/internal/typedbin"
	"github.com/onix-engine/onix/scene/node"
)

func TestCompiledDocumentMatchesSourceAndOwnsNodes(t *testing.T) {
	source := `<style>
        @media (min-width: 1px) { main > p:nth-child(2n+1):hover {color:red} }
        @keyframes fade { from { opacity:0 } to { opacity:1 } }
    </style><main><p data-foo="a&amp;b">alpha &amp; beta</p><svg><path d="M0,0"/></svg></main>`
	packed, err := CompileDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	page, err := OpenCompiledDocument(packed)
	if err != nil {
		t.Fatal(err)
	}
	sourceRoot, sheets, err := prepareHTMLDocument(Surface{Value: source}, nil)
	if err != nil {
		t.Fatal(err)
	}
	root, _, err := prepareHTMLDocument(page, nil)
	if err != nil {
		t.Fatal(err)
	}
	if root.String() != sourceRoot.String() {
		t.Fatalf("compiled DOM %s, want %s", root, sourceRoot)
	}
	for _, size := range []float64{16, 23} {
		want, err := htmlStylesheet("", sheets, size)
		if err != nil {
			t.Fatal(err)
		}
		got, err := page.stylesheet(nil, size)
		if err != nil || got.CSS() != want.CSS() {
			t.Fatalf("stylesheet at %g differs: %v", size, err)
		}
	}
	page.CSS = "p {color:blue}"
	want, err := htmlStylesheet(page.CSS, sheets, 19)
	if err != nil {
		t.Fatal(err)
	}
	got, err := page.stylesheet(nil, 19)
	if err != nil || got.CSS() != want.CSS() {
		t.Fatalf("surface CSS order differs: %v", err)
	}
	other, err := OpenCompiledDocument(packed)
	if err != nil {
		t.Fatal(err)
	}
	root.AppendChild(node.NewText("changed"))
	if len(root.Children) == len(other.Document.Children) {
		t.Fatal("surface instances shared a mutable DOM")
	}
}

func TestPackedCSSValuesMatchSourceCascade(t *testing.T) {
	source := `<!doctype html><html><head><style>
		main { font-size:125%; color:blue; gap:8px; margin:2em; padding:5px; border-radius:7px }
		p { margin: 10% !important; margin-left:3px; padding:1px 3px; border-radius:1em }
		p { width:25vw; padding-left:1em; margin-right:10%; border-left:1px solid green;
		    border-left-color:currentColor; font-weight:bold; background:red; color:color-mix(in srgb, currentColor 50%, white) }
		p.tile { width:42px !important; background:#edcf72 }
	</style></head><body><main><p id="cell">tile</p></main></body></html>`
	data, err := CompileDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	page, err := OpenCompiledDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	_, sheets, err := prepareHTMLDocument(Surface{Value: source}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tile := page.Document.FindByID("cell")
	if tile == nil {
		t.Fatal("missing tile")
	}
	for _, size := range []float64{16, 24} {
		packed, err := page.stylesheet(nil, size)
		if err != nil {
			t.Fatal(err)
		}
		if packed.Rules[len(packed.Rules)-1].Declarations[0].Constant == nil {
			t.Fatal("fixed width was not packed")
		}
		main := packed.Rules[2].Declarations
		if main[2].Constant == nil || main[3].Constant != nil || main[4].Constant == nil || main[5].Constant == nil {
			t.Fatal("fixed shorthands must be packed and relative lengths resolved during cascade")
		}
		plain, err := htmlStylesheet("", sheets, size)
		if err != nil {
			t.Fatal(err)
		}
		for _, width := range []float64{320, 800} {
			for _, class := range []string{"", "tile"} {
				tile.SetAttr("class", class)
				viewport := style.Viewport{Width: width, Height: 600}
				got, err := style.ComputeFresh(page.Document, packed, viewport, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				cell := got[tile]
				expectedWidth := width / 4
				if class == "tile" {
					expectedWidth = 42
				}
				if cell == nil {
					t.Fatal("missing computed style")
				}
				if cell.Width != style.LengthPx(expectedWidth) || cell.Padding.Left != style.LengthPx(size*1.25) {
					t.Fatalf("relative lengths at font %g viewport %g class %q: width=%+v padding=%+v font=%+v", size, width, class, cell.Width, cell.Padding.Left, cell.FontSize)
				}
				want, err := style.ComputeFresh(page.Document, plain, viewport, nil, nil)
				if err != nil || !reflect.DeepEqual(got[tile], want[tile]) || !reflect.DeepEqual(got[tile.Parent], want[tile.Parent]) {
					t.Fatalf("cascade mismatch at font %g viewport %g class %q: %v", size, width, class, err)
				}
				if cell.Margin.Left != style.LengthPercent(0.1) || cell.BorderRadius.TopLeft.Horizontal != cell.FontSize {
					t.Fatalf("shorthand precedence or relative radius mismatch at font %g", size)
				}
			}
		}
	}
}

func TestCompiledDocumentRejectsMalformedTree(t *testing.T) {
	doc := packedDocument{
		Nodes:  []packedNode{{Type: node.DocumentNode, Children: 2}},
		Styles: css.Stylesheet{Rules: []css.Rule{{Declarations: []css.Declaration{{Property: "font-size"}}}, {}}},
	}
	data, err := typedbin.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenCompiledDocument(data); err == nil {
		t.Fatal("accepted child indices outside the document")
	}
}

func TestStaticCSSCompiledCascade(t *testing.T) {
	const source = `<style>
        button { width:25vw; padding:8px 12px !important; padding-left:1px; margin:0 0 14px;
                 border:0; line-height:24px; color:red; cursor:pointer }
        button:hover { color:blue }
        button.tile { width:42px }
        button:disabled { color:green; cursor:default }
    </style><p id="caption">title</p><button id="play">play</button>`
	data, static, err := CompileDocumentWithCSS(source)
	if err != nil || !static {
		t.Fatalf("expected static CSS, got %t, %v", static, err)
	}
	page, err := OpenCompiledDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	button := page.Document.FindByID("play")
	caption := page.Document.FindByID("caption")
	for _, size := range []float64{16, 23} {
		sheet, err := page.stylesheet(nil, size)
		if err != nil {
			t.Fatal(err)
		}
		for _, state := range []struct {
			class, cursor   string
			width           float64
			color           style.Color
			hover, disabled bool
		}{
			{"", "pointer", 80, style.Color{R: 255, A: 255}, false, false},
			{"tile", "pointer", 42, style.Color{B: 255, A: 255}, true, false},
			{"tile", "default", 42, style.Color{G: 128, A: 255}, false, true},
		} {
			button.SetAttr("class", state.class)
			if state.disabled {
				button.SetAttr("disabled", "")
			} else {
				button.RemoveAttr("disabled")
			}
			var input css.State
			if state.hover {
				input.Hovered = button
			}
			got, err := style.ComputeFresh(page.Document, sheet, style.Viewport{Width: 320, Height: 600}, &input, nil)
			if err != nil {
				t.Fatal(err)
			}
			b := got[button]
			if got[caption].Margin.Top != style.LengthPx(size) || b.Width != style.LengthPx(state.width) ||
				b.Margin.Bottom != style.LengthPx(14) || b.Padding.Left != style.LengthPx(12) || b.Padding.Top != style.LengthPx(8) ||
				b.BorderWidth.Top != style.LengthPx(0) || b.BorderColor.Top.Color != state.color ||
				b.Color.Color != state.color || b.Cursor.String() != state.cursor || b.LineHeight != style.LengthPx(24) {
				t.Fatalf("size %g state %+v: margin=%v width=%v padding=%v border color=%v color=%v cursor=%s line-height=%v", size, state, got[caption].Margin.Top, b.Width, b.Padding.Left, b.BorderColor.Top.Color, b.Color.Color, b.Cursor, b.LineHeight)
			}
		}
	}
}
