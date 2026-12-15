package style

import (
	"testing"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/parse"
	uinode "github.com/onix-engine/onix/scene/node"
)

func TestBackgroundInheritanceAndInterningKeepLayersIndependent(t *testing.T) {
	root, err := parse.Parse(`<section><div id="first"></div><div id="second"></div></section>`)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := css.Parse(`section { background: url(first.png) left top / 20px 30px no-repeat, url(second.png) right bottom / 40px 50px repeat-x; } div { background: inherit; }`)
	if err != nil {
		t.Fatal(err)
	}
	var cache MutationCache
	styles, err := cache.Compute(root, sheet, Viewport{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	parent := root.Children[0]
	first, second := parent.Children[0], parent.Children[1]
	if styles[first] != styles[second] || styles[first].BackgroundLayerCount() != 2 {
		t.Fatal("identical inherited backgrounds did not share their computed style")
	}
	for index, image := range [...]string{"first.png", "second.png"} {
		if styles[first].BackgroundLayer(index).Image != image {
			t.Fatalf("inherited layer %d lost its image", index)
		}
	}
	first.SetAttr("style", "background-size: 20px 30px, 80px 90px")
	if _, _, err := cache.RecomputeSubtrees(root, sheet, Viewport{}, nil, styles, []*uinode.Node{first}, nil); err != nil {
		t.Fatal(err)
	}
	if styles[first] == styles[second] || styles[first].Background.SizeX != LengthPx(20) || styles[first].ExtraBackgroundLayers[0].SizeX != LengthPx(80) {
		t.Fatal("overriding background sizes did not detach both layers")
	}
	for _, node := range []*uinode.Node{parent, second} {
		if styles[node].Background.SizeX != LengthPx(20) || styles[node].ExtraBackgroundLayers[0].SizeX != LengthPx(40) {
			t.Fatal("changing one child corrupted another background")
		}
	}
	first.SetAttr("style", "background: red")
	if _, _, err := cache.RecomputeSubtrees(root, sheet, Viewport{}, nil, styles, []*uinode.Node{first}, nil); err != nil {
		t.Fatal(err)
	}
	if styles[first].BackgroundLayerCount() != 1 || styles[first].Background.Image != "" || styles[first].BackgroundColor.Color != (Color{R: 255, A: 255}) {
		t.Fatal("a color shorthand retained the previous images")
	}
}

func TestBackgroundComponentOrderAndAtomicLayers(t *testing.T) {
	const image = "linear-gradient(red, blue)"
	for _, input := range []string{"rgb(1, 2, 3) " + image, image + " rgb(1, 2, 3)"} {
		doc, err := parse.Parse("<div></div>")
		if err != nil {
			t.Fatal(err)
		}
		sheet, err := css.Parse("div {background: " + input + "}")
		if err != nil {
			t.Fatal(err)
		}
		styles, err := Compute(doc, sheet)
		if err != nil {
			t.Fatal(err)
		}
		got := styles[doc.Children[0]]
		if got.Background.Image != image || got.BackgroundColor.Color != (Color{1, 2, 3, 255}) {
			t.Fatalf("background %q = %q, %+v", input, got.Background.Image, got.BackgroundColor)
		}
	}
	style := defaultStyle(nil)
	if err := applyLayerProperty(&style, propertyBackground, "url(one), red url(two)", parseContext{}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"red, url(x)", "red blue", "url(one) url(two)", "left /", "url(x),", "border-box border-box border-box"} {
		if err := applyLayerProperty(&style, propertyBackground, bad, parseContext{}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := applyLayerProperty(&style, propertyBackgroundImage, "url(changed), invalid", parseContext{}); err == nil || style.Background.Image != "one" || style.BackgroundLayer(1).Image != "two" {
		t.Fatal("invalid list partially updated background")
	}
	if err := applyLayerProperty(&style, propertyBackground, "none", parseContext{}); err != nil || style.BackgroundColor.Color.A != 0 || style.BackgroundLayerCount() != 1 {
		t.Fatal("shorthand retained an earlier layer or color")
	}
}

func TestBackgroundAndSVGParsingAllocations(t *testing.T) {
	var c ComputedStyle
	if allocs := testing.AllocsPerRun(100, func() {
		err := applyLayerProperty(&c, propertyBackground, "linear-gradient(red, blue) center / 50% 50% no-repeat padding-box", parseContext{})
		n, e := parseSVGNumberPair("2, 3")
		m, me := parseColorMatrixValues("1 0 0 0 0  0 1 0 0 0  0 0 1 0 0  0 0 0 1 0")
		if err != nil || e != nil || me != nil || n != 2.5 || m != identityColorMatrix() {
			panic("unexpected parse result")
		}
	}); allocs != 0 {
		t.Fatalf("single background and SVG numbers allocated %g times", allocs)
	}
	for _, v := range []string{"2, 3, 4", "2,,3", ",2", "2,", "-2", "NaN", "1e999", "2px"} {
		if _, err := parseSVGNumberPair(v); err == nil {
			t.Errorf("accepted %q", v)
		}
	}
}
