package style

import (
	"fmt"
	"strings"
	"testing"

	"github.com/onix-engine/onix/html/css"
	uinode "github.com/onix-engine/onix/scene/node"
)

func TestCandidateTraversalCascadeWeights(t *testing.T) {
	// Class order and bucket order must never replace stylesheet source order.
	for _, classes := range []string{"a b", "b a", "a b a b"} {
		node := uinode.NewElement("div", uinode.Attribute{Name: "id", Value: "target"}, uinode.Attribute{Name: "class", Value: classes}, uinode.Attribute{Name: "style", Value: "height:7px;color:purple"})
		sheet, err := css.Parse(`
			.b {width:10px;margin-left:8px;color:red!important}
			#target {height:3px}
			.a {width:20px;margin:2px;color:blue!important}
			div {height:4px}
			* {height:5px}
			#target {height:6px}
		`)
		if err != nil {
			t.Fatal(err)
		}
		styles, err := Compute(node, sheet)
		if err != nil {
			t.Fatal(err)
		}
		got := styles[node]
		if got.Width != LengthPx(20) || got.Height != LengthPx(7) || got.Margin.Left != LengthPx(2) || got.Color != ColorValue(Color{B: 255, A: 255}) {
			t.Fatalf("class=%q: incorrect source order, shorthand, inline or important precedence", classes)
		}
	}
}

func BenchmarkCandidateCascade(b *testing.B) {
	for _, count := range []int{8, 64, 256} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			var source strings.Builder
			for index := range count {
				fmt.Fprintf(&source, ".c%d {width:%dpx} ", index%4, index+1)
			}
			sheet, err := css.Parse(source.String())
			if err != nil {
				b.Fatal(err)
			}
			node := uinode.NewElement("div", uinode.Attribute{Name: "class", Value: "c3 c1 c0 c2"})
			scratch := acquireCascadeScratch()
			defer releaseCascadeScratch(scratch)
			scratch.compiled = compileStylesheet(sheet)
			run := func() {
				scratch.matcher.Reset()
				collectSpecifiedValuesInto(node, sheet, nil, nil, scratch)
			}
			run()
			b.ReportAllocs()
			for b.Loop() {
				run()
			}
		})
	}
}

func TestCascadeBorrowsWinningDeclarationsUntilReset(t *testing.T) {
	node := uinode.NewElement("div", uinode.Attribute{Name: "style", Value: "color:blue;width:2px!important"})
	sheet, err := css.Parse("div{color:red!important;width:1px!important}")
	if err != nil {
		t.Fatal(err)
	}
	PrecompileConstants(sheet)
	scratch := acquireCascadeScratch()
	defer releaseCascadeScratch(scratch)
	scratch.compiled = compileStylesheet(sheet)
	inline := inlineStyleCache.parse(node.AttrValue("style"))
	values := collectSpecifiedValuesInto(node, sheet, nil, nil, scratch)
	if color, width := values.get(propertyColor), values.get(propertyWidth); color == nil || width == nil || color.preparedDeclaration != &scratch.compiled.declarations[0][0] || width.preparedDeclaration != &inline[1] {
		t.Fatal("cascade did not borrow the winning stylesheet and inline declarations")
	}
	entries := values.entries
	values.reset()
	if values.get(propertyColor) != nil || values.get(propertyWidth) != nil {
		t.Fatal("reset left stale property indices")
	}
	for i := range entries {
		if entries[i].preparedDeclaration != nil {
			t.Fatal("reused workspace retained a declaration")
		}
	}
}
