package ui

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
)

func syncAuthoredTextPositions(world *ecs.World) {
	for entity, row := range world.Query3[Relation[Control], scene.Text2D, scene.UITransform](ecs.With[Part[ValuePart]]()).All {
		owner := row.A.Ref().Owner
		textarea, ok := world.Get[Textarea](owner)
		if !ok {
			continue
		}
		if control, exists := controlViewFor(world, owner); exists {
			transform := row.C.Get()
			syncTextareaVisual(world, entity, owner, &textarea, row.B.Ref(), &transform, control)
			world.SetIfChanged(owner, textarea)
			ecs.CommitComponent(row.C, transform)
		}
	}
}

func syncAuthoredControlParts(world *ecs.World) {
	for entity, row := range world.Query3[Relation[Control], scene.UITransform, scene.Sprite2D]().All {
		owner := row.A.Ref().Owner
		transform, sprite := row.B.Get(), row.C.Get()
		switch {
		case world.Has[Part[CaretPart]](entity):
			syncAuthoredCaret(world, entity, owner, &transform, &sprite)
		case world.Has[Part[FillPart]](entity):
			syncAuthoredProgressFill(world, owner, &sprite)
		default:
			part := scrollPartFor(world, entity)
			if part == 0 {
				continue
			}
			syncAuthoredScrollElement(world, entity, owner, part, &transform, &sprite)
		}
		ecs.CommitComponent(row.B, transform)
		ecs.CommitComponent(row.C, sprite)
	}
	for entity, row := range world.Query3[Relation[Control], scene.SpriteLayers2D, scene.Visibility](ecs.With[Part[SelectionPart]]()).All {
		syncAuthoredSelectionLayers(world, entity, row.A.Ref().Owner, row.B, row.C)
	}
}

func syncAuthoredCaret(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, sprite *scene.Sprite2D) {
	r, ok := textCaretRect(world, owner, authoredValueEntity(world, owner))
	if ok {
		transform.Translation.X.Value, transform.Translation.Y.Value = r.X, r.Y
		sprite.Width, sprite.Height = r.W, r.H
	}
	if visibility, exists := world.Get[scene.Visibility](entity); exists {
		visibility.Visible = visibility.Visible && ok && CaretVisible(world)
		world.SetIfChanged(entity, visibility)
	}
}

func syncAuthoredSelectionLayers(world *ecs.World, entity, owner ecs.Entity, layersAccess ecs.ComponentAccess[scene.SpriteLayers2D], visibilityAccess ecs.ComponentAccess[scene.Visibility]) {
	valueEntity := authoredValueEntity(world, owner)
	text := world.GetRef[scene.Text2D](valueEntity)
	textTransform := world.GetRef[scene.UITransform](valueEntity)
	if text == nil || textTransform == nil {
		ecs.CommitComponent(visibilityAccess, scene.Visibility{})
		return
	}
	value, start, end, selected := fieldSelection(world, owner)
	viewportHeight := textFieldViewportHeight(world, owner)
	visibleLayers := 0
	layers := layersAccess.Ref()
	changed := false
	slot := 0
	for r := range textSelectionRects(text, *textTransform, value, start, end, viewportHeight) {
		if slot >= len(layers.Layers) {
			break
		}
		layer := layers.Layers[slot]
		layer.Visible = selected
		layer.Transform.X, layer.Transform.Y = r.X, r.Y
		layer.Sprite.Width, layer.Sprite.Height = r.W, r.H
		visibleLayers++
		if layer != layers.Layers[slot] {
			if !changed {
				layers = layersAccess.Mut()
				changed = true
			}
			layers.Layers[slot] = layer
		}
		slot++
	}
	for ; slot < len(layers.Layers); slot++ {
		if layers.Layers[slot].Visible {
			if !changed {
				layers = layersAccess.Mut()
				changed = true
			}
			layers.Layers[slot].Visible = false
		}
	}
	if changed {
		layers.InvalidateMatrices()
	}
	visibility := visibilityAccess.Get()
	visibility.Visible = visibility.Visible && selected && visibleLayers > 0
	ecs.CommitComponent(visibilityAccess, visibility)
	world.SetIfChanged(entity, scene.Size2D{Width: 1, Height: 1})
}

func authoredValueEntity(world *ecs.World, owner ecs.Entity) ecs.Entity {
	entity, ok := FindPart[ValuePart, scene.Text2D](world, owner)
	if !ok || !world.Has[Relation[Control]](entity) {
		return 0
	}
	return entity
}

func syncAuthoredProgressFill(world *ecs.World, owner ecs.Entity, sprite *scene.Sprite2D) {
	progress := world.GetRef[Progress](owner)
	control, controlOK := controlViewFor(world, owner)
	if progress == nil || !controlOK {
		return
	}
	width := control.Width * progressRatio(*progress)
	if progress.Indeterminate {
		width = control.Width * .35
	}
	sprite.Width, sprite.Height = width, control.Height
}

func syncAuthoredScrollElement(world *ecs.World, entity, owner ecs.Entity, part scrollPart, transform *scene.UITransform, sprite *scene.Sprite2D) {
	area := world.GetRef[ScrollArea](owner)
	if area == nil {
		return
	}
	g := area.scrollbarGeometry(world, owner, part)
	transform.Translation.X.Value, transform.Translation.Y.Value = g.X, g.Y
	sprite.Width, sprite.Height = g.Width, g.Height
	if visibility, ok := world.Get[scene.Visibility](entity); ok {
		visibility.Visible = visibility.Visible && g.visible
		world.SetIfChanged(entity, visibility)
	}
}
