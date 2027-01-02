package ui

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

type buttonLabelWidthsScratch struct{}
type selectorIndex struct {
	labels    map[ecs.Entity]string
	counts    map[ecs.Entity]int
	versions  [4]uint64
	retention [2]reuse.MapRetention
	ttl       uint8
}

func (index *selectorIndex) MaintainCache() {
	if index.ttl == 0 {
		return
	}
	index.ttl--
	if index.ttl == 0 {
		*index = selectorIndex{}
		return
	}
	index.labels = index.retention[0].Trim(index.labels, 64)
	index.counts = index.retention[1].Trim(index.counts, 64)
}

func collectButtonLabelWidths(world *ecs.World) map[ecs.Entity]float32 {
	widths := world.FrameScratchMap[buttonLabelWidthsScratch, ecs.Entity, float32]()
	for _, access := range world.Query2[Relation[scene.Text2D], scene.Text2D](ecs.With[Part[LabelPart]]()).All {
		relation := access.A.Ref()
		text := access.B.Ref()

		if _, exists := widths[relation.Owner]; !exists {
			widths[relation.Owner], _, _ = scene.MeasureTextValue2D(text, text.Value)
		}
	}
	return widths
}

func selectorIndexFor(world *ecs.World) *selectorIndex {
	index := world.ScopeValue[SelectorItem, selectorIndex]()
	index.ttl = reuse.RetentionFrames
	var versions [4]uint64
	versions[0], _ = world.ComponentRevision[SelectorItem]()
	versions[1], _ = world.ComponentValueRevision[Selector]()
	_, versions[2] = world.ComponentValueRevision[htmlui.Control]()
	_, versions[3] = world.QueryScopeKey()
	if index.labels != nil && index.versions == versions {
		return index
	}
	index.versions = versions
	if index.labels == nil {
		index.labels = make(map[ecs.Entity]string)
		index.counts = make(map[ecs.Entity]int)
	}
	clear(index.labels)
	clear(index.counts)
	for _, access := range world.Query[SelectorItem]().All {
		item := access.Ref()
		index.counts[item.Owner]++
		if _, exists := index.labels[item.Owner]; exists {
			continue
		}
		if selector := world.GetRef[Selector](item.Owner); selector != nil && selector.Selected == item.Index && !world.Has[htmlui.Control](item.Owner) {
			index.labels[item.Owner] = item.Label
		}
	}
	return index
}

func collectSelectorLabels(world *ecs.World) map[ecs.Entity]string {
	return selectorIndexFor(world).labels
}

func selectorCurrentLabel(world *ecs.World, labels map[ecs.Entity]string, owner ecs.Entity, selector *Selector) string {
	if control := world.GetRef[htmlui.Control](owner); control != nil && control.Tag == "select" {
		if control.Selected >= 0 && control.Selected < len(control.Options) {
			return control.Options[control.Selected].Label
		}
		return ""
	}
	if p := popupFor(world, owner); p != nil && selector.Selected >= 0 && selector.Selected < p.count() {
		label, _ := p.option(selector.Selected)
		return label
	}
	if label, ok := labels[owner]; ok {
		return label
	}
	return selector.Label
}
