package html

import (
	"fmt"
	"slices"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/style"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
	uinode "github.com/onix-engine/onix/scene/node"
)

func TestHTMLAnimationTrackMatchingPreservesDuplicateTimes(t *testing.T) {
	state := htmlRenderState{}
	animation := htmlNodeAnimation{}
	track := func(name string) style.AnimationTrack {
		return style.AnimationTrack{Definition: style.CSSAnimation{Name: name}}
	}
	animation.Tracks = []htmlCSSAnimation{
		{Track: track("a"), Elapsed: 1}, {Track: track("b"), Elapsed: 2},
		{Track: track("a"), Elapsed: 3}, {Track: track("c"), Elapsed: 4},
	}
	next := []style.AnimationTrack{track("a"), track("a"), track("b"), track("a"), track("d")}
	syncHTMLAnimationTracks(&state, &animation, next)
	for i, want := range []float64{0, 1, 2, 3, 0} {
		if animation.Tracks[i].Elapsed != want || animation.Tracks[i].Track.Definition.Name != next[i].Definition.Name {
			t.Fatalf("track %d: %+v, want elapsed %v", i, animation.Tracks[i], want)
		}
	}
	for range 4 {
		syncHTMLAnimationTracks(&state, &animation, next)
	}
	if n := testing.AllocsPerRun(100, func() { syncHTMLAnimationTracks(&state, &animation, next) }); n != 0 {
		t.Fatalf("warm matching allocated %v objects", n)
	}
	syncHTMLAnimationTracks(&state, &animation, nil)
	syncHTMLAnimationTracks(&state, &animation, next)
	for _, active := range animation.Tracks {
		if active.Elapsed != 0 {
			t.Fatal("removed animation retained its time")
		}
	}
}

func TestHTMLMutationRootsCoalesceAndRefreshAncestry(t *testing.T) {
	root, left, right := uinode.NewDocument(), uinode.NewElement("div"), uinode.NewElement("div")
	child := uinode.NewElement("span")
	root.AppendChild(left)
	root.AppendChild(right)
	left.AppendChild(child)
	detached := uinode.NewElement("div")
	state := htmlRenderState{htmlDocumentState: htmlDocumentState{Root: root, Mutations: map[*uinode.Node]htmlMutation{
		left: htmlMutationStyle, child: htmlMutationStyle, right: htmlMutationStyle, detached: htmlMutationStyle,
	}}}
	check := func(want ...*uinode.Node) {
		t.Helper()
		if prepareHTMLMutationRoots(&state) {
			t.Fatal("style-only mutations forced layout")
		}
		if len(state.MutationRoots) != len(want) {
			t.Fatalf("roots=%v, want %v", state.MutationRoots, want)
		}
		for _, node := range want {
			if !slices.Contains(state.MutationRoots, node) {
				t.Fatal("missing mutation root")
			}
		}
	}
	check(left, right)
	delete(state.Mutations, left)
	check(child, right)
	left.Children = nil
	right.AppendChild(child)
	check(right)
	root.AppendChild(detached)
	check(right, detached)
	if n := testing.AllocsPerRun(100, func() { prepareHTMLMutationRoots(&state) }); n != 0 {
		t.Fatalf("warm root coalescing allocated %v objects", n)
	}
	stylesheet, err := css.Parse(`div + div {color:red}`)
	if err != nil {
		t.Fatal(err)
	}
	state.Stylesheet = stylesheet
	state.Mutations = map[*uinode.Node]htmlMutation{child: htmlMutationStyle, right: htmlMutationStyle}
	check(root)
}

func quadraticHTMLBindingFixture(count int) (*ecs.World, ecs.Entity, []ecs.Entity) {
	world := ecs.NewWorld()
	state := htmlRenderState{htmlDocumentState: htmlDocumentState{Root: uinode.NewDocument(), NodeByID: make(map[string]*uinode.Node)}}
	owners := world.NewSpawner1[htmlRenderState]()
	owner := owners.Spawn(state)
	state.RenderNodes = make(map[*uinode.Node]*htmlNodeRendering)
	children := world.NewSpawner3[htmlChild, scene.UITransform, scene.Parent]()
	for i := range count {
		id := fmt.Sprint(i)
		node := uinode.NewElement("div", uinode.Attribute{Name: "id", Value: id})
		state.Root.AppendChild(node)
		state.NodeByID[id] = node
		state.NodeOffsets = append(state.NodeOffsets, htmlNodeOffset{ID: id, Offset: mgl32.Vec2{float32(i), 1}})
		entity := children.Spawn(htmlChild{Owner: owner, Node: node}, scene.NewUITransform(), scene.Parent{Entity: owner})
		state.Children = append(state.Children, entity)
		state.RenderNodes[node] = &htmlNodeRendering{Entities: []ecs.Entity{entity}}
	}
	*world.GetMut[htmlRenderState](owner) = state
	SetNodeOffset(world, owner, "0", 0, 1)
	return world, owner, state.Children
}

func TestHTMLBindingBatchIgnoresDeadScrollAndRefreshesRoutes(t *testing.T) {
	world, owner, entities := quadraticHTMLBindingFixture(32)
	state := world.GetMut[htmlRenderState](owner)
	target := state.Root.Children[1]
	state.Root.Children = slices.Delete(state.Root.Children, 1, 2)
	state.Root.Children[0].AppendChild(target)
	state.IndexDirty = true
	first, second := htmlBindingArea(world, 0, 0), htmlBindingArea(world, 0, 0)
	SetNodeScroll(world, owner, "0", first, 0, 0)
	SetNodeScroll(world, owner, "1", second, 0, 0)
	parent, _ := world.Get[scene.Parent](entities[1])
	if parent.Entity != first {
		t.Fatal("first registered ancestor did not own the scroll")
	}
	world.Despawn(first)
	SetNodeOffset(world, owner, "0", 5, 7)
	parent, _ = world.Get[scene.Parent](entities[1])
	if parent.Entity != second {
		t.Fatal("dead earlier scroll prevented live descendant binding")
	}
	// Register the ancestor last: precedence follows registration, not depth.
	state = world.GetMut[htmlRenderState](owner)
	state.NodeOffsets[0], state.NodeOffsets[1] = state.NodeOffsets[1], state.NodeOffsets[0]
	state.NodeBindingsPrepared = false
	SetNodeOffset(world, owner, "0", 5, 7)
	child, _ := world.Get[htmlChild](entities[1])
	if child.offset != (mgl32.Vec2{5, 7}) {
		t.Fatal("late ancestor offset lost to an earlier descendant")
	}
	if n := testing.AllocsPerRun(100, func() { SetNodeOffset(world, owner, "0", 5, 7) }); n != 0 {
		t.Fatalf("warm binding batch allocated %v objects", n)
	}
	state = world.GetMut[htmlRenderState](owner)
	state.Root.Children[0].Children = nil
	state.Root.AppendChild(target)
	state.IndexDirty = true
	SetNodeOffset(world, owner, "0", 5, 7)
	child, _ = world.Get[htmlChild](entities[1])
	if child.offset != (mgl32.Vec2{1, 1}) {
		t.Fatal("reparented node retained an old ancestor route")
	}
}

func BenchmarkHTMLNodeBindingTraversal(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			world, owner, _ := quadraticHTMLBindingFixture(count)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				SetNodeOffset(world, owner, "0", 0, 1)
			}
		})
	}
}

func BenchmarkHTMLMutationRootTraversal(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			state := htmlRenderState{htmlDocumentState: htmlDocumentState{Root: uinode.NewDocument(), Mutations: make(map[*uinode.Node]htmlMutation)}}
			for range count {
				node := uinode.NewElement("div")
				state.Root.AppendChild(node)
				state.Mutations[node] = htmlMutationStyle
			}
			prepareHTMLMutationRoots(&state)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				prepareHTMLMutationRoots(&state)
			}
		})
	}
}

func TestHTMLComponentAttributeIndexPreservesScopeAndNormalizedNames(t *testing.T) {
	world, owner := incrementalHTMLFixture(t, `<div id="target" title="keep" class="scope user" data-old="remove"></div>`)
	node := incrementalHTMLNode(t, world, owner, "target")
	clearHTMLComponentAttributes(world, owner, node.node, []VNodeAttribute{{Name: " TITLE "}}, "scope")
	if title, _ := node.node.Attr("title"); title != "keep" {
		t.Fatal("normalized retained attribute was removed")
	}
	if class, _ := node.node.Attr("class"); class != "scope" {
		t.Fatal("scope class was removed or user class was retained")
	}
	if _, exists := node.node.Attr("data-old"); exists {
		t.Fatal("obsolete attribute was retained")
	}
}

func BenchmarkHTMLAnimationVisibilityTraversal(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			state := htmlRenderState{htmlDocumentState: htmlDocumentState{Root: uinode.NewDocument()}, htmlStyleState: htmlStyleState{Styles: make(style.Map)}}
			parent := state.Root
			visible := &style.ComputedStyle{}
			visible.Display = style.Keyword("block")
			for i := range count {
				node := uinode.NewElement("div")
				parent.AppendChild(node)
				state.Styles[node] = visible
				if i == 0 {
					hidden := &style.ComputedStyle{}
					hidden.Display = style.Keyword("none")
					state.Styles[node] = hidden
				}
				parent = node
			}
			for range 10 {
				syncHTMLAnimations(&state)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				syncHTMLAnimations(&state)
			}
		})
	}
}

func BenchmarkHTMLComponentAttributeTraversal(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			world := ecs.NewWorld()
			node := uinode.NewElement("div")
			attributes := make([]VNodeAttribute, count)
			for i := range attributes {
				name := fmt.Sprintf("data-%d", i)
				node.SetAttr(name, "value")
				attributes[i] = VNodeAttribute{Name: name, Value: "value"}
			}
			clearHTMLComponentAttributes(world, 0, node, attributes, "")
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				clearHTMLComponentAttributes(world, 0, node, attributes, "")
			}
		})
	}
}
