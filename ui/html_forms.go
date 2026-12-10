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
		ensureTextFieldCaches(world)
		syncCaretBlink(world)
	}
	prepareScrollAreas(world)
	if htmlfeatures.TextEditing || htmlfeatures.Select {
		syncHTMLFormText(world)
	}
	syncFormVisuals(world, true)
	return nil
}

func syncFormsAfterLayout(context *ecs.SystemContext) error {
	if world := context.World; world != nil {
		finalizeScrollAreas(world)
		syncFormVisuals(world, false)
	}
	return nil
}

func syncFormVisuals(world *ecs.World, beforeLayout bool) {
	var skin *Skin
	var metrics syncMetrics
	if htmlfeatures.TextEditing || htmlfeatures.Select {
		skin = formSkinFor(world, controlTheme(world))
		if htmlfeatures.Select {
			metrics = formSelectorMetrics(world, beforeLayout)
			syncSelectors(world, metrics.selectors, beforeLayout, skin)
		}
	}
	syncControls(world)
	if htmlfeatures.TextEditing {
		syncAuthoredTextPositions(world)
	}
	if htmlfeatures.TextEditing || htmlfeatures.Select {
		syncControlSurfaces(world, skin, metrics, syncFormPart)
	}
	syncTextVisibility(world)
	syncSurfaceElementVisibility(world)
	syncInputBlockers(world)
	syncCornerRadii(world)
}

func formSelectorMetrics(world *ecs.World, measureWidth bool) syncMetrics {
	counts := collectSelectorCounts(world)
	if !measureWidth {
		return syncMetrics{selectors: counts}
	}
	for _, row := range world.Query2[Relation[scene.Text2D], scene.Text2D](ecs.With[Part[ItemPart]]()).All {
		owner := row.A.Ref().Owner
		if item := world.GetRef[SelectorItem](owner); item != nil && popupFor(world, item.Owner) == nil {
			text := row.B.Ref()
			if width, _, ok := scene.MeasureTextValue2D(text, text.Text()); ok {
				updateSelectorWidth(counts, item.Owner, width)
			}
		}
	}
	return syncMetrics{selectors: counts}
}

func syncFormPart(world *ecs.World, entity, owner ecs.Entity, transform scene.UITransform, size scene.Size2D, skin *Skin, metrics syncMetrics) (scene.UITransform, bool) {
	if !htmlfeatures.Select {
		return transform, false
	}
	if !world.Has[Part[BodyPart]](entity) {
		handled := syncSelectorPopupPart(world, entity, owner, &transform, &size, skin, metrics)
		return transform, handled
	}
	item := world.GetRef[SelectorItem](owner)
	control, ok := controlViewFor(world, owner)
	if item != nil && ok {
		transform.Translation.X.Value, transform.Translation.Y.Value = 0, 0
		surface := selectorItemSurface(world, item.Owner, skin, controlState(&control, false))
		setUIStackIndex(world, entity, control.StackIndex)
		applySurface(world, entity, control.Width, control.Height, surface)
	}
	return transform, true
}

// DOM layout positions static labels and options. Only editable form values
// need the shared text-field geometry after their content has been updated.
func syncHTMLFormText(world *ecs.World) {
	for entity, row := range world.Query2[Relation[scene.Text2D], scene.Text2D](ecs.With[Relation[Control]]()).All {
		owner := row.A.Ref().Owner
		next := row.B.Get()
		syncAuthoredTextContent(world, entity, owner, &next, nil)
		commitControlText(row.B, next)
		if !htmlfeatures.TextEditing || !world.Has[html.ControlText](entity) || !world.Has[TextField](owner) || world.Has[html.Editable](owner) {
			continue
		}
		transform, ok := world.Get[scene.UITransform](entity)
		if !ok {
			continue
		}
		if control, ok := controlViewFor(world, owner); ok && layoutFieldText(world, entity, owner, &transform, control) {
			world.SetIfChanged(entity, transform)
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
