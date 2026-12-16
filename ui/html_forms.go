package ui

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/ui/html"
)

func syncForms(context *ecs.SystemContext) error {
	world := context.World
	if world == nil {
		return nil
	}
	if htmlfeatures.TextEditing {
		prepareFields(world)
	}
	prepareScrollAreas(world)
	if htmlfeatures.TextEditing || htmlfeatures.Select {
		syncHTMLFormText(world)
	}
	syncControls(world)
	syncFormVisuals(world, true)
	return nil
}

func syncFormsAfterLayout(context *ecs.SystemContext) error {
	if world := context.World; world != nil {
		syncFormVisuals(world, false)
	}
	return nil
}

func syncFormVisuals(world *ecs.World, beforeLayout bool) {
	var skin *Skin
	var metrics map[ecs.Entity]selectorMetrics
	if htmlfeatures.TextEditing || htmlfeatures.Select {
		skin = formSkinFor(world, controlTheme(world))
		if htmlfeatures.Select {
			metrics = formSelectorMetrics(world, beforeLayout)
			syncSelectors(world, metrics, beforeLayout, skin)
		}
	}
	if htmlfeatures.TextEditing {
		syncAuthoredTextPositions(world)
	}
	if htmlfeatures.TextEditing || htmlfeatures.Select {
		syncFormSurfaces(world, skin, metrics)
	}
	syncTextVisibility(world)
	syncSurfaceElementVisibility(world)
	syncInputBlockers(world)
	syncCornerRadii(world)
}

func formSelectorMetrics(world *ecs.World, measureWidth bool) map[ecs.Entity]selectorMetrics {
	counts := collectSelectorCounts(world)
	if !measureWidth {
		return counts
	}
	for _, row := range world.Query2[Relation[scene.Text2D], scene.Text2D](ecs.With[Part[ItemPart]]()).All {
		owner := row.A.Ref().Owner
		if item := world.GetRef[SelectorItem](owner); item != nil && popupFor(world, item.Owner) == nil {
			text := row.B.Ref()
			if width, _, ok := scene.MeasureTextValue2D(text, text.Value); ok {
				updateSelectorWidth(counts, item.Owner, width)
			}
		}
	}
	return counts
}

func syncFormSurfaces(world *ecs.World, skin *Skin, metrics map[ecs.Entity]selectorMetrics) {
	var fields fieldParts
	scroll := widgetsFor(world).scroll
	for entity, row := range world.Query3[Relation[SurfaceStyle], scene.UITransform, scene.Size2D]().All {
		owner := row.A.Ref().Owner
		if htmlfeatures.Select {
			if world.Has[Part[BodyPart]](entity) {
				syncFormSelectorBody(world, entity, owner, row, skin)
				continue
			}
			if syncSelectorPopupPart(world, entity, owner, row, skin, metrics) {
				continue
			}
		}
		part := scrollPartFor(world, entity)
		if part != 0 && scroll != nil && world.Has[ScrollArea](owner) {
			scroll.part(world, entity, owner, row, skin, part)
		} else if htmlfeatures.TextEditing {
			fields = fields.sync(world, entity, owner, row, skin, part)
		}
	}
}

func syncFormSelectorBody(world *ecs.World, entity, owner ecs.Entity, row surfaceRow, skin *Skin) {
	item := world.GetRef[SelectorItem](owner)
	if item == nil {
		return
	}
	control, ok := controlViewFor(world, owner)
	if !ok {
		return
	}
	transform := row.B.Get()
	transform.Translation.X.Value, transform.Translation.Y.Value = 0, 0
	surface := selectorItemSurface(world, item.Owner, skin, controlState(&control, false))
	setUIStackIndex(world, entity, control.StackIndex)
	applySurface(world, entity, control.Width, control.Height, surface)
	ecs.CommitComponent(row.B, transform)
}

// DOM layout positions static labels and options. Only editable form values
// need the shared text-field geometry after their content has been updated.
func syncHTMLFormText(world *ecs.World) {
	for entity, row := range world.Query2[Relation[scene.Text2D], scene.Text2D](ecs.With[Relation[Control]]()).All {
		owner := row.A.Ref().Owner
		next := row.B.Get()
		switch {
		case htmlfeatures.Select && world.Has[Part[LabelPart]](entity):
			syncSelectorLabel(world, owner, &next, nil)
		case htmlfeatures.TextEditing && world.Has[Part[ValuePart]](entity):
			next = syncValueText(world, entity, owner, next, Theme{}, true)
		case htmlfeatures.Select && world.Has[Part[ItemPart]](entity):
			syncOptionColor(world, owner, &next)
		}
		commitControlText(row.B, next)
		if !htmlfeatures.TextEditing || !world.Has[html.ControlText](entity) || !world.Has[TextField](owner) || world.Has[html.Editable](owner) {
			continue
		}
		transform, ok := world.Get[scene.UITransform](entity)
		if !ok {
			continue
		}
		if control, ok := controlViewFor(world, owner); ok {
			if next, handled := layoutFieldText(world, entity, owner, transform, control); handled {
				world.SetIfChanged(entity, next)
			}
		}
	}
}

func syncHTMLTextareaScrollStyle(world *ecs.World, entity ecs.Entity, textarea *Textarea, retained bool) {
	computed, ok := html.ControlScrollStyle(world, entity)
	if !ok {
		return
	}
	textarea.BarSize = computed.BarSize
	textarea.DisableHorizontalScroll = computed.DisableHorizontalScroll
	if computed.Hidden {
		textarea.BarSize = -1
	}
	// A retained textarea may need its previous color override reset to the skin.
	if retained || computed.HasTrackColor || computed.HasThumbColor || computed.HasThumbHoverColor {
		applyHTMLScrollColors(world, entity, computed)
	}
}

func applyHTMLScrollColors(world *ecs.World, entity ecs.Entity, computed html.ScrollStyle) {
	scrollStyle := formSkinFor(world, Theme{}).Scroll
	if computed.HasTrackColor {
		scrollStyle.Track = ColorSurface(computed.TrackColor)
	}
	if computed.HasThumbColor {
		thumb := ColorSurface(computed.ThumbColor)
		scrollStyle.Thumb.Normal = thumb
		scrollStyle.Thumb.Hovered = &thumb
	}
	if computed.HasThumbHoverColor {
		hovered := ColorSurface(computed.ThumbHoverColor)
		scrollStyle.Thumb.Hovered = &hovered
	}
	_ = world.Insert(entity, StyleOverride[ScrollStyle]{Value: scrollStyle})
}
