package style

import (
	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/parse"
	"testing"
)

func TestFontStyleCascade(t *testing.T) {
	doc, err := parse.Parse(`<div style="font-style:italic"><span id="inherited">a</span><span id="reset" style="font-style:initial">b</span><span id="short" style="font:16px sans-serif">c</span><span id="both" style="font:italic bold 16px sans-serif">d</span><em id="em">e</em><i id="normal" style="font-style:normal">f</i><span id="oblique" style="font-style:oblique">g</span></div>`)
	if err != nil {
		t.Fatal(err)
	}
	sheet, _ := css.Parse("")
	styles, err := Compute(doc, sheet)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"inherited": "italic", "reset": "normal", "short": "normal", "both": "italic", "em": "italic", "normal": "normal", "oblique": "oblique"}
	for node, value := range styles {
		id, _ := node.Attr("id")
		if expected, ok := want[id]; ok {
			if value.FontStyle != fontStyleKeyword(expected) {
				t.Errorf("%s style = %v", id, value.FontStyle)
			}
			if id == "both" && value.FontWeight != Number(700) {
				t.Errorf("shorthand weight = %v", value.FontWeight)
			}
			delete(want, id)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing nodes: %v", want)
	}
}

func TestShorthandLineHeightUsesWinningFontSize(t *testing.T) {
	for _, test := range []struct {
		rule, inline string
		size, height float64
		normal       bool
	}{
		{"font: italic 700 12px/1.5 ui", "font-size:20px", 20, 30, false},
		{"font:12px/150% ui", "font-size:20px", 20, 30, false},
		{"font:12px/1.5em ui", "font-size:20px", 20, 30, false},
		{"line-height:42px!important", "font:12px/1.5 ui", 12, 42, false},
		{"font:12px/2 ui!important", "line-height:42px", 12, 24, false},
		{"font:12px/2 ui!important", "line-height:42px!important", 12, 42, false},
		{"line-height:42px", "font:12px ui;font-size:20px", 20, 24, true},
		{"font:InHeRiT", "line-height:1.5", 18, 27, false},
		{"font:12px/2 ui", "line-height:UnSeT", 12, 32, false},
		{"line-height:42px", "font:inherit", 18, 32, false},
	} {
		doc, err := parse.Parse(`<div style="font-size:18px;line-height:32px"><span id="child" style="` + test.inline + `"></span></div>`)
		if err != nil {
			t.Fatal(err)
		}
		sheet, err := css.Parse("#child {" + test.rule + "}")
		if err != nil {
			t.Fatal(err)
		}
		PrecompileConstants(sheet)
		styles, err := Compute(doc, sheet)
		if err != nil {
			t.Fatal(err)
		}
		got := styles[cachedStyleNode(doc, "child")]
		if got.FontSize != LengthPx(test.size) || got.LineHeight != LengthPx(test.height) || got.LineHeightNormal != test.normal {
			t.Errorf("rule %q inline %q got size %g height %g normal %v", test.rule, test.inline, got.FontSize.LengthPx, got.LineHeight.LengthPx, got.LineHeightNormal)
		}
	}
}

func TestFontShorthandWarmAllocations(t *testing.T) {
	doc, err := parse.Parse(`<div style="font:italic 700 12px/1.5 'Open Sans';font-size:20px"></div>`)
	if err != nil {
		t.Fatal(err)
	}
	var cache MutationCache
	styles, err := cache.Compute(doc, nil, Viewport{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if styles[doc.Children[0]].FontFamily != Keyword("Open Sans") {
		t.Fatal("quoted font family was split")
	}
	if allocs := testing.AllocsPerRun(100, func() {
		styles, err = cache.Compute(doc, nil, Viewport{}, nil, styles)
		if err != nil {
			panic(err)
		}
	}); allocs != 0 {
		t.Fatalf("warm font shorthand allocated %g times", allocs)
	}
}
