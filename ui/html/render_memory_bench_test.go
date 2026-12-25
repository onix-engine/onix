package html

import (
	"strings"
	"testing"

	"github.com/onix-engine/onix/html/parse"
	"github.com/onix-engine/onix/html/style"
	uinode "github.com/onix-engine/onix/scene/node"
)

func BenchmarkHTMLStaticAnimationPreparation(b *testing.B) {
	node := uinode.NewElement("div")
	styles, err := style.Compute(node, nil)
	if err != nil {
		b.Fatal(err)
	}
	state := htmlRenderState{htmlStyleState: htmlStyleState{Styles: styles}}
	prepareHTMLNodeAnimation(&state, node, styles[node])
	b.ReportAllocs()
	for b.Loop() {
		delete(state.AnimationBaselines, node)
		prepareHTMLNodeAnimation(&state, node, styles[node])
	}
}

func BenchmarkHTMLStaticAnimationPopulation(b *testing.B) {
	root, err := parse.Parse(`<section>` + strings.Repeat(`<div></div>`, 1000) + `</section>`)
	if err != nil {
		b.Fatal(err)
	}
	styles, err := style.Compute(root, nil)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		state := htmlRenderState{htmlDocumentState: htmlDocumentState{Root: root}, htmlStyleState: htmlStyleState{Styles: styles}}
		syncHTMLAnimations(&state)
	}
}

func BenchmarkHTMLFullRenderStylesheetReuse(b *testing.B) {
	world, owner := incrementalHTMLFixture(b, `<div style="width:20px;height:20px;background:red"></div>`)
	value := world.GetMut[Surface](owner)
	value.CSS = strings.Repeat(`.unused {color:#123456}`, 800)
	incrementalSync(b, world)
	update := func() {
		surface := world.GetMut[Surface](owner)
		if surface.Width == 320 {
			surface.Width = 321
		} else {
			surface.Width = 320
		}
		if err := Sync(world); err != nil {
			b.Fatal(err)
		}
	}
	update()
	update()
	b.ReportAllocs()
	for b.Loop() {
		update()
	}
}

func BenchmarkHTMLHoverStyleReuse(b *testing.B) {
	world, owner := incrementalHTMLFixture(b, `<style>#target {width:20px;height:20px;background:red} #target:hover {background:blue;color:green}</style><button id="target">Hover</button>`)
	target := incrementalHTMLNode(b, world, owner, "target")
	state := world.GetRef[htmlRenderState](owner)
	visual := state.RenderNodes[target.node].Entities[0]
	update := func() {
		for _, hovered := range []bool{true, false} {
			if !SetVisualHover(world, visual, hovered) {
				b.Fatal("hover failed")
			}
			if err := Sync(world); err != nil {
				b.Fatal(err)
			}
		}
	}
	update()
	b.ReportAllocs()
	for b.Loop() {
		update()
	}
}

func BenchmarkHTMLTextPopulation(b *testing.B) {
	for _, tc := range []struct{ name, source string }{
		{"paragraph", "<div>" + strings.Repeat("long text 中文排版 ", 100) + "</div>"},
		{"controls", strings.Repeat("<button>Open file</button>", 80)},
		{"table", "<table>" + strings.Repeat("<tr><td>Name</td><td>Some text</td><td>中文</td></tr>", 40) + "</table>"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			world, owner := incrementalHTMLFixture(b, tc.source)
			count := len(world.GetRef[htmlRenderState](owner).Children)
			b.ReportAllocs()
			for b.Loop() {
				world, owner = incrementalHTMLFixture(b, tc.source)
			}
			b.ReportMetric(float64(count), "entities/op")
		})
	}
}
