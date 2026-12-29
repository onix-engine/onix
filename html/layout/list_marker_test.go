package layout

import (
	"testing"

	"github.com/onix-engine/onix/html/style"
	uinode "github.com/onix-engine/onix/scene/node"
)

func TestListMarkerSharesFirstLineBaseline(t *testing.T) {
	for name, content := range map[string]string{
		"text":      `<span id="label">game-common/app/bean/redis/user/HUser.php</span>`,
		"code":      `<code id="label">game-common/app/bean/redis/user/HUser.php</code>`,
		"paragraph": `<p><code id="label">game-common/app/bean/redis/user/HUser.php</code></p>`,
	} {
		for _, lineHeight := range []string{"1", "1.7", "2"} {
			t.Run(name+"/"+lineHeight, func(t *testing.T) {
				_, _, _, boxes := tableFixture(t, `<ul><li id="item">`+content+`</li></ul>`,
					`ul {font-size:16px;line-height:`+lineHeight+`} code {display:inline-block;font-family:monospace;font-size:0.95em;padding:1px 6px}`)
				item := boxes["item"]
				want := item.TextFragments[0].Glyphs[0].Y
				if label := boxes["label"]; label != nil {
					want = firstBoxBaseline(label)
				}
				marker := item.TextFragments[len(item.TextFragments)-1]
				if marker.Text != "•" || len(marker.Glyphs) == 0 {
					t.Fatal("missing list marker")
				}
				if got := marker.Glyphs[0].Y; !closeFloat(got, want) {
					t.Fatalf("marker baseline = %g, text baseline = %g", got, want)
				}
			})
		}
	}
}

func TestListMarkerReflowDoesNotAllocate(t *testing.T) {
	root, styles, face := retainedFixture(t, `<ul><li id="item" style="line-height:1.7"><code style="display:inline-block;padding:1px 6px">game-common/app/bean/redis/user/HUser.php</code></li></ul>`)
	t.Cleanup(func() { _ = face.Close() })
	var cache Cache
	item := retainedNode(root, "item")
	dirty := []*uinode.Node{item}
	updateRetained(t, &cache, root, styles, face, nil, true)
	mutable := styles.Exclusive(item)
	if allocations := testing.AllocsPerRun(50, func() {
		for _, size := range [...]float64{18, 16} {
			mutable.FontSize = style.LengthPx(size)
			if _, err := cache.Update(root, styles, face, face, 320, 200, dirty, nil, false, false); err != nil {
				panic(err)
			}
		}
	}); allocations != 0 {
		t.Fatalf("warm list marker layout allocated %g objects", allocations)
	}
}

func TestListMarkerCacheOrdinalAndStyleChanges(t *testing.T) {
	root, styles, face := retainedFixture(t, `<ol id="list" start="3"><li id="first">First</li><li id="second" value="9">Second</li></ol><div id="plain">Plain</div>`)
	t.Cleanup(func() { _ = face.Close() })
	list, first, second := retainedNode(root, "list"), retainedNode(root, "first"), retainedNode(root, "second")
	var cache Cache
	check := func(a, b string) {
		t.Helper()
		got := updateRetained(t, &cache, root, styles, face, []*uinode.Node{list, first, second}, false)
		fresh, err := BuildWithFonts(root, styles, face, face, 320, 200)
		if err != nil {
			t.Fatal(err)
		}
		assertRetainedMatchesFull(t, got, fresh)
		for _, item := range []struct {
			node *uinode.Node
			text string
		}{{first, a}, {second, b}} {
			box := cache.nodes[item.node]
			if fragments := box.TextFragments; len(fragments) == 0 || fragments[len(fragments)-1].Text != item.text {
				t.Fatalf("list marker = %v, want %q", fragments, item.text)
			}
		}
		for _, box := range []*Box{cache.nodes[retainedNode(root, "plain")], cache.nodes[list]} {
			if box.scratch != nil && box.scratch.marker != nil {
				t.Fatal("ordinary boxes retained list item caches")
			}
		}
	}
	updateRetained(t, &cache, root, styles, face, nil, true)
	check("3.", "9.")
	list.SetAttr("start", "5")
	second.RemoveAttr("value")
	check("5.", "6.")
	list.SetAttr("reversed", "")
	check("5.", "4.")
	styles.Exclusive(first).ListStyleType = style.Keyword("lower-alpha")
	styles.Exclusive(second).ListStyleType = style.Keyword("decimal-leading-zero")
	check("e.", "04.")
}

func TestListMarkerFormatting(t *testing.T) {
	for _, tc := range []struct {
		style, want string
		ordinal     int
	}{
		{"decimal-leading-zero", "-09.", -9}, {"decimal-leading-zero", "00.", 0},
		{"decimal-leading-zero", "10.", 10}, {"upper-latin", "AA.", 27},
		{"lower-alpha", "-1.", -1}, {"lower-roman", "cmxliv.", 944},
		{"upper-roman", "MMMDCCCLXXXVIII.", 3888}, {"upper-roman", "4000.", 4000},
	} {
		marker := style.Keyword(tc.style)
		var got string
		allocs := testing.AllocsPerRun(25, func() { got = listMarkerText(tc.ordinal, marker) })
		if got != tc.want || allocs > 1 {
			t.Errorf("%s %d produced %q with %g allocations, want %q with at most one", tc.style, tc.ordinal, got, allocs, tc.want)
		}
	}
}
