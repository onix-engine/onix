//go:build onix_no_html_float

package layout

import "testing"

func TestFlexWithoutFloatsNeedsNoBoxScratch(t *testing.T) {
	root, styles, face := retainedFixture(t, `<div id="row" style="display:flex;gap:5px"><div style="width:20px"></div><div style="width:30px"></div></div>`)
	t.Cleanup(func() { _ = face.Close() })
	var cache Cache
	updateRetained(t, &cache, root, styles, face, nil, true)
	row := cache.BoxForNode(retainedNode(root, "row"))
	if row.scratch != nil {
		t.Fatal("flex row allocated a box workspace for float layout")
	}
	left, right := row.Children[0].BorderBox(), row.Children[1].BorderBox()
	if right.X != left.X+left.Width+5 {
		t.Fatalf("unexpected flex placement: left=%+v right=%+v", left, right)
	}
}
