package ui

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
	htmlui "github.com/onix-engine/onix/ui/html"
)

type buttonLabelWidthsScratch struct{}
type selectorLabelsScratch struct{}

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

func collectSelectorLabels(world *ecs.World) map[ecs.Entity]string {
	labels := world.FrameScratchMap[selectorLabelsScratch, ecs.Entity, string]()
	for _, access := range world.Query[SelectorItem]().All {
		item := access.Ref()

		if _, exists := labels[item.Owner]; exists {
			continue
		}
		if selector := world.GetRef[Selector](item.Owner); (selector != nil) && !world.Has[htmlui.Control](item.Owner) && selector.Selected == item.Index {
			labels[item.Owner] = item.Label
		}
	}
	return labels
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
