package html

import (
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/reuse"
	uinode "github.com/onix-engine/onix/scene/node"
)

func TestHTMLComponentCompactDiffHandlesDuplicatesAndReplacements(t *testing.T) {
	world := ecs.NewWorld()
	spawn := world.NewSpawner1[htmlRenderState]()
	owner := spawn.Spawn(htmlRenderState{})
	parent := uinode.NewElement("ul")
	children := make(map[*uinode.Node]*htmlComponentVNodeChildren)
	var list htmlComponentVNodeChildren
	commit := func(next []VNode) {
		reconcileHTMLComponentVNodeChildren(world, owner, parent, &list, next, children, "")
	}
	commit([]VNode{TextVNode(0, "li", "zero"), TextVNode(^uint64(0), "li", "max"), TextVNode(7, "li", "remove")})
	zero, max, removed := parent.Children[0], parent.Children[1], parent.Children[2]
	commit([]VNode{TextVNode(^uint64(0), "li", "max updated"), TextVNode(0, "span", "replace"), TextVNode(0, "li", "duplicate"), TextVNode(8, "", "invalid")})
	if len(parent.Children) != 2 || parent.Children[0] != max || parent.Children[1] == zero || parent.Children[1].Data != "span" {
		t.Fatal("compact index confused zero/max keys, duplicates or changed tags")
	}
	if zero.Parent != nil || removed.Parent != nil || parent.Children[1].TextContent() != "replace" {
		t.Fatal("removed/replaced nodes survived or a duplicate overwrote the first value")
	}
	if n := testing.AllocsPerRun(100, func() {
		commit([]VNode{TextVNode(^uint64(0), "li", "max updated"), TextVNode(0, "span", "replace")})
	}); n != 0 {
		t.Fatalf("compact keyed diff allocated %g on a warm commit", n)
	}
}

func TestHTMLCompactDiffAndAncestorsReclaimPeaks(t *testing.T) {
	var index htmlComponentDiffIndex
	index.reset(0)
	for key := range uint64(4096) {
		index.values[key] = (key + 1) << 2
	}
	oldIndex := index.values
	for range reuse.RetentionFrames + 1 {
		index.trim(2)
		index.reset(2)
		index.values[0], index.values[^uint64(0)] = 1, 2
	}
	oldIndex[17] = 1
	if _, ok := index.values[17]; ok {
		t.Fatal("component index retained its historical map")
	}
	var ancestors htmlAncestorCache[int, int]
	parent := func(node int) int { return node - 1 }
	inherit := func(node, _ int) int { return node }
	if ancestors.resolve(4096, parent, inherit) != 4096 {
		t.Fatal("ancestor fixture did not resolve")
	}
	oldAncestors := ancestors.values
	peak := cap(ancestors.path)
	for range reuse.RetentionFrames + 2 {
		ancestors.clear()
		if ancestors.resolve(2, parent, inherit) != 2 {
			t.Fatal("shrinking ancestor cache lost its result")
		}
	}
	oldAncestors[17] = 17
	if _, ok := ancestors.values[17]; ok || cap(ancestors.path) >= peak {
		t.Fatal("ancestor cache retained peak map or path storage")
	}
	if n := testing.AllocsPerRun(100, func() {
		ancestors.clear()
		ancestors.resolve(2, parent, inherit)
	}); n != 0 {
		t.Fatalf("reclaimed ancestor cache allocated %g", n)
	}
}

func TestStableKeyedCommitUpdatesDOMAndReleasesPeak(t *testing.T) {
	world := ecs.NewWorld()
	spawn := world.NewSpawner1[htmlRenderState]()
	owner := spawn.Spawn(htmlRenderState{})
	parent := uinode.NewElement("ul")
	list := &htmlComponentKeyedList{}
	next := make([]VNode, 256)
	for i := range next {
		next[i] = TextVNode(uint64(i), "li", "old")
	}
	next[0].Attributes = []VNodeAttribute{{"class", "old"}, {"id", "remove"}}
	next[0].Children = []VNode{TextVNode(1, "span", "old")}
	commit := func() { reconcileHTMLComponentKeyedList(world, owner, parent, list, next, "scope") }
	commit()
	first, second := parent.Children[0], parent.Children[1]
	nested := first.Children[0]
	next[0].Attributes = []VNodeAttribute{{" CLASS ", "new"}, {"title", "tip"}}
	next[0].Children[0].Text = "updated"
	commit()
	if first.Children[0] != nested || nested.TextContent() != "updated" || first.AttrValue("class") != "new scope" || first.AttrValue("id") != "" || first.AttrValue("title") != "tip" {
		t.Fatal("stable keys skipped a nested change or attribute update")
	}
	parent.Children[0], parent.Children[1] = second, first
	commit()
	if parent.Children[0] != first || parent.Children[1] != second {
		t.Fatal("external DOM reordering survived a keyed commit")
	}
	next = next[:2]
	for range reuse.RetentionFrames + 2 {
		commit()
	}
	if cap(list.Scratch) > 64 || cap(parent.Children) > 64 || len(list.Index.values) > 64 || list.Children[first] == nil {
		t.Fatal("shrinking a stable list retained its peak or lost nested state")
	}
	next[0], next[1] = next[1], next[0]
	commit()
	if parent.Children[0] != second || parent.Children[1] != first || first.Children[0] != nested {
		t.Fatal("compacting the index lost keyed identity")
	}
}
