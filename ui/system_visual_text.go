package ui

import (
	"iter"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/text/piecetree"
	"github.com/onix-engine/onix/ui/html"
)

func syncFrameBorder(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, size *scene.Size2D, skin *Skin) {
	transform.Translation.X.Value, transform.Translation.Y.Value = 0, 0
	frame := SurfaceStyle{}
	stackIndex := 0
	switch {
	case world.Has[ButtonGroup](owner):
		group, _ := world.Get[ButtonGroup](owner)
		size.Width, size.Height = group.Width, group.Height
		stackIndex = group.StackIndex + 3
		frame = styleFor(world, owner, &skin.ButtonGroup).Frame
	case world.Has[Tab](owner):
		tab, _ := world.Get[Tab](owner)
		size.Width, size.Height = tab.Width, max(tab.HeaderHeight, 0)
		if stack, ok := world.Get[scene.UIStackIndex](owner); ok {
			stackIndex = int(stack) + 3
		}
		frame = styleFor(world, owner, &skin.Tab).Frame
	default:
		size.Width, size.Height = 0, 0
	}
	setUIStackIndex(world, entity, stackIndex)
	applySurface(world, entity, size.Width, size.Height, SurfaceStyle{
		Background: scene.RoundedRectShape2D(graphics.ColorRGBA{}, 0),
		Border:     frame.Border,
	})
}

func syncTabItemBorder(world *ecs.World, entity ecs.Entity, width, height float32, border scene.Shape2D, selected bool) {
	paint := world.GetRef[scene.UIPaint2D](entity)
	if paint == nil {
		return
	}
	var edges [4]scene.UIShapeFragment2D
	if thickness := border.BorderWidth; thickness > 0 && border.Border.A > 0 {
		shape := scene.RoundedRectShape2D(border.Border, 0)
		edges[0] = scene.UIShapeFragment2D{Width: width, Height: thickness, Shape: shape, StackOffset: 3}
		edges[1] = scene.UIShapeFragment2D{X: width - thickness, Width: thickness, Height: height, Shape: shape, StackOffset: 3}
		if !selected {
			edges[2] = scene.UIShapeFragment2D{Y: height - thickness, Width: width, Height: thickness, Shape: shape, StackOffset: 3}
		}
		edges[3] = scene.UIShapeFragment2D{Width: thickness, Height: height, Shape: shape, StackOffset: 3}
	}
	// The first four slots belong to the tab. Allocate them only for a painted
	// border and leave any subsequently appended decorations in place.
	if len(paint.Fragments()) < len(edges) {
		if edges[0].Shape.Kind != 0 {
			scene.SetUIShapeFragments2D(world, entity, edges[:])
		}
		return
	}
	for i, edge := range edges {
		scene.SetUIShapeFragment2D(world, entity, i, edge)
	}
}

func setVisualRects(world *ecs.World, entity ecs.Entity, next []scene.TextRangeRect2D) {
	if rects := world.GetRef[scene.UIVisualRects2D](entity); rects != nil && !slices.Equal(*rects, next) {
		*world.GetMut[scene.UIVisualRects2D](entity) = append((*rects)[:0], next...)
	}
}

func syncIconElement(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, labelWidth float32) {
	control, ok := controlViewFor(world, owner)
	if !ok {
		return
	}
	var icon IconStyle
	var label string
	step := world.GetRef[NumberInputStep](owner)
	selector := world.GetRef[Selector](owner)
	switch {
	case step != nil:
		icon = numberInputStepIcon(world, step)
	case selector != nil:
		icon = selector.Icon
	default:
		if content := world.GetRef[IconContent](owner); content != nil {
			icon = content.Value
			if value := world.GetRef[Content[string]](owner); value != nil {
				label = value.Value
			}
		} else if item := world.GetRef[TabItem](owner); item != nil {
			icon, label = item.Icon, item.Label
		}
	}
	width, height := iconTextureSize(icon)
	if icon.Texture == nil {
		world.SetIfChanged(entity, scene.Size2D{})
		world.SetIfChanged(entity, scene.NewUIImage2D(nil))
		return
	}
	x := textIconX
	switch {
	case step != nil:
		width, height = fitIconSize(icon, control.Width-4, control.Height-4)
		x = (control.Width - width) * 0.5
	case selector != nil:
		x = control.Width - width - 12
	case label == "":
		x = (control.Width - width) * 0.5
	default:
		if alignment, ok := world.Get[ButtonContentAlignment](owner); ok {
			x = buttonContentX(control.Width, width, labelWidth, alignment)
		}
	}
	transform.Translation.X.Value, transform.Translation.Y.Value = x, (control.Height-height)*0.5
	world.SetIfChanged(entity, scene.NewUIImage2D(icon.Texture))
	world.SetIfChanged(entity, scene.Size2D{Width: width, Height: height})
	setUIStackIndex(world, entity, control.StackIndex+2)
}

func syncSelectorPanel(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, skin *Skin) {
	list := world.GetRef[SelectorList](owner)
	if list == nil {
		return
	}
	listSize := world.GetRef[scene.Size2D](owner)
	if !world.Has[Selector](list.Selector) || listSize == nil {
		return
	}
	transform.Translation.X.Value, transform.Translation.Y.Value = 0, 0
	surface := styleFor(world, list.Selector, &skin.Selector).Popup
	setUIStackIndex(world, entity, selectorPopupStackBase+1)
	applySurface(world, entity, listSize.Width, listSize.Height, surface)
	syncBorderOverlay(world, entity, listSize.Width, listSize.Height, surface.Border, 3)
}

func syncBorderOverlay(world *ecs.World, entity ecs.Entity, width, height float32, border scene.Shape2D, stackOffset int) {
	scene.SetUIShapeFragment2D(world, entity, 0, scene.UIShapeFragment2D{
		StackOffset: stackOffset, Width: width, Height: height,
		Shape: withSurfaceRadius(border, cornerRadiusPixels(world, entity, width, height)),
	})
}

const (
	selectorScrollBarSize      float32 = 8
	selectorScrollThumbSize    float32 = 6
	selectorScrollMinThumbSize float32 = 20
)

func syncSelectorScrollElement(world *ecs.World, entity, owner ecs.Entity, thumb bool, transform *scene.UITransform, size *scene.Size2D, skin *Skin, counts map[ecs.Entity]selectorMetrics) {
	list := world.GetRef[SelectorList](owner)
	if list == nil {
		return
	}
	selector := world.GetRef[Selector](list.Selector)
	control := world.GetRef[scene.InputTarget2D](list.Selector)
	listSize := world.GetRef[scene.Size2D](owner)
	if selector == nil || control == nil || listSize == nil || !world.Has[Control](list.Selector) {
		return
	}
	contentHeight := selectorItemHeight(selector, control) * float32(counts[list.Selector].count)
	listHeight := listSize.Height
	visible := contentHeight > listHeight && listHeight > 0
	style := skin.Scroll
	if !thumb {
		transform.Translation.X.Value = listSize.Width - selectorScrollBarSize
		transform.Translation.Y.Value = 0
		size.Width = visibleLength(visible, selectorScrollBarSize)
		size.Height = visibleLength(visible, listHeight)
		setUIStackIndex(world, entity, selectorPopupStackBase+3)
		applySurface(world, entity, size.Width, size.Height, style.Track)
	} else {
		maxScroll := max(contentHeight-listHeight, 0)
		thumbHeight := scrollThumbSize(listHeight, listHeight, contentHeight, selectorScrollMinThumbSize)
		transform.Translation.X.Value = listSize.Width - (selectorScrollBarSize+selectorScrollThumbSize)*.5
		scrollY := float32(0)
		if scroll, exists := world.Get[scene.UIScroll](owner); exists {
			scrollY = -scroll.Position.Y()
		}
		transform.Translation.Y.Value = scrollThumbOffset(listHeight, thumbHeight, scrollY, maxScroll)
		size.Width = visibleLength(visible, selectorScrollThumbSize)
		size.Height = visibleLength(visible, thumbHeight)
		setUIStackIndex(world, entity, selectorPopupStackBase+4)
		applySurface(world, entity, size.Width, size.Height, style.Thumb.Normal)
	}
}

func syncCaretElement(world *ecs.World, entity, owner, valueEntity ecs.Entity, transform *scene.UITransform, size *scene.Size2D, skin *Skin) {
	value, composition, caret, focused := textFieldState(world, owner)
	field, fieldExists := world.Get[TextField](owner)
	valueText := world.GetRef[scene.Text2D](valueEntity)
	valueTransform, transformOK := world.Get[scene.UITransform](valueEntity)
	if valueText == nil || !transformOK || valueText.Font == nil {
		applySurface(world, entity, 0, 0, SurfaceStyle{})
		return
	}

	caret = max(0, caret) // TextCaretRect2D clamps while locating the caret.
	caretValue := value
	caretIndex := caret
	if fieldExists && field.Password {
		caretValue = piecetree.FromString(maskedTextFieldPrefix(world, owner, field, caret))
		caretIndex = caretValue.Runes()
	} else if composition != "" {
		if !fieldExists {
			field = TextField{Value: value.String(), Composition: composition, Caret: caret, Focused: focused}
		}
		caretValue = textFieldVisualSnapshot(world, owner, field)
		caretIndex = caret + utf8.RuneCountInString(composition)
	}
	caretX, caretY, caretWidth, caretHeight, ok := scene.TextCaretRect2D(valueText, caretValue, caretIndex)
	if !ok {
		applySurface(world, entity, 0, 0, SurfaceStyle{})
		return
	}
	transform.Translation.X.Value = valueTransform.Translation.X.Value + caretX
	transform.Translation.Y.Value = valueTransform.Translation.Y.Value + caretY
	size.Width = caretWidth
	size.Height = caretHeight
	applySurface(world, entity, size.Width, size.Height, textFieldStyleFor(world, owner, skin).Caret)
	if control, ok := controlViewFor(world, owner); ok {
		setUIStackIndex(world, entity, control.StackIndex+3)
	}
}

type selectionRect struct{ X, Y, W, H float32 }

func syncSelection(world *ecs.World, entity, owner, valueEntity ecs.Entity, skin *Skin) {
	visual := world.GetRef[scene.UIVisualRects2D](entity)
	if visual == nil {
		return
	}
	rects := *visual
	count := 0
	changed := false
	field := world.GetRef[TextField](owner)
	text := world.GetRef[scene.Text2D](valueEntity)
	transform := world.GetRef[scene.UITransform](valueEntity)
	if field != nil && field.Focused && field.Anchor != field.Caret && text != nil && text.Font != nil && transform != nil {
		value := field.Text()
		if field.Password {
			value = piecetree.FromString(maskedTextFieldValue(world, owner, *field))
		}
		start, end := orderedSelection(field.Anchor, field.Caret)
		for r := range textSelectionRects(text, *transform, value, start, end, textFieldViewportHeight(world, owner)) {
			rect := scene.TextRangeRect2D{X: r.X, Y: r.Y, Width: r.W, Height: r.H}
			if count == len(rects) {
				rects = append(rects, rect)
				changed = true
			} else if rects[count] != rect {
				rects[count] = rect
				changed = true
			}
			count++
		}
	}
	if changed || len(rects) != count {
		*world.GetMut[scene.UIVisualRects2D](entity) = rects[:count]
	}
	if control, ok := controlViewFor(world, owner); ok {
		setUIStackIndex(world, entity, control.StackIndex+1)
	}
	applySurface(world, entity, 0, 0, textFieldStyleFor(world, owner, skin).Selection)
}

func textSelectionRects[V piecetree.Value](text *scene.Text2D, transform scene.UITransform, value V, start, end int, viewportHeight float32) iter.Seq[selectionRect] {
	x, y := transform.Translation.X.Value, transform.Translation.Y.Value
	return func(yield func(selectionRect) bool) {
		top, bottom := float32(0), float32(0)
		if viewportHeight > 0 {
			top = -y
			bottom = top + viewportHeight
		}
		for rect := range scene.TextSelectionRects2D(text, value, start, end, top, bottom) {
			if !yield(selectionRect{X: x + rect.X, Y: y + rect.Y, W: rect.Width, H: rect.Height}) {
				return
			}
		}
	}
}

// textFieldViewportHeight is the scroll window a selection can paint inside.
func textFieldViewportHeight(world *ecs.World, owner ecs.Entity) float32 {
	if control, ok := world.Get[html.Control](owner); ok && control.PaddingBox.Height > 0 {
		return control.PaddingBox.Height
	}
	if size, ok := world.Get[scene.Size2D](owner); ok {
		return size.Height
	}
	return 0
}

func textFieldSelection(world *ecs.World, owner ecs.Entity) (int, int, bool) {
	if field, ok := world.Get[TextField](owner); ok {
		start, end := orderedSelection(field.Anchor, field.Caret)
		return start, end, field.Focused
	}
	return 0, 0, false
}

func textFieldState(world *ecs.World, owner ecs.Entity) (value piecetree.Snapshot, composition string, caret int, focused bool) {
	if field, ok := world.Get[TextField](owner); ok {
		return field.Text(), field.Composition, field.Caret, field.Focused
	}
	return piecetree.Snapshot{}, "", 0, false
}

type textFieldMaskCache struct {
	mask                         string
	valueRunes, compositionRunes int
	valid                        bool
}

type textFieldDisplayCache struct {
	source, visual      piecetree.Snapshot
	composition         string
	placeholder         string
	display             string
	value               string
	anchor              int
	caret               int
	focused             bool
	valid, displayValid bool
}

type textFieldMaskMissingScratch struct{}
type textFieldDisplayMissingScratch struct{}

func ensureTextFieldCaches(world *ecs.World) {
	masks := world.FrameScratch[textFieldMaskMissingScratch, ecs.Entity]()
	displays := world.FrameScratch[textFieldDisplayMissingScratch, ecs.Entity]()
	visuals := world.FrameScratch[nativeFieldVisuals, ecs.Entity]()
	defer visuals.ReleaseUnused()
	defer masks.ReleaseUnused()
	defer displays.ReleaseUnused()
	for entity, access := range world.Query[TextField]().All {
		field := access.Ref()
		if field.Focused {
			if parts := world.GetRef[nativeFieldVisuals](entity); parts != nil && (!world.IsAlive(parts.caret) || field.Anchor != field.Caret && !world.IsAlive(parts.selection)) {
				visuals.Values = append(visuals.Values, entity)
			}
		}
		if field.Password {
			if !world.Has[textFieldMaskCache](entity) {
				masks.Values = append(masks.Values, entity)
			}
		} else if field.Composition != "" && !world.Has[textFieldDisplayCache](entity) {
			displays.Values = append(displays.Values, entity)
		}
	}
	// Structural changes must happen after the query has closed.
	for _, owner := range visuals.Values {
		parts := world.GetRef[nativeFieldVisuals](owner)
		next := *parts
		stack, _ := world.Get[scene.UIStackIndex](owner)
		if !world.IsAlive(next.caret) {
			next.caret = spawnSurfacePart[CaretPart](world, owner, 0, 0, 0, 0, graphics.ColorRGBA{}, int(stack)+3)
		}
		field := world.GetRef[TextField](owner)
		if field.Anchor != field.Caret && !world.IsAlive(next.selection) {
			bundle := newSurfacePartBundle[SelectionPart](owner, 0, 0, 0, 0, scene.Shape2D{}, int(stack)+1, 1)
			bundle.Put(scene.UIVisualRects2D(nil))
			next.selection = world.Spawn(bundle)
		}
		world.SetIfChanged(owner, next)
	}
	if len(visuals.Values) > 0 {
		refreshUIChildren(world)
	}
	for _, entity := range masks.Values {
		_ = world.Insert(entity, textFieldMaskCache{})
	}
	for _, entity := range displays.Values {
		_ = world.Insert(entity, textFieldDisplayCache{})
	}
}

func textFieldMask(world *ecs.World, owner ecs.Entity, field TextField) textFieldMaskCache {
	valueRunes := runeCount(field.Value)
	compositionRunes := runeCount(field.Composition)
	cache, ok := world.Get[textFieldMaskCache](owner)
	if ok && cache.valid && cache.valueRunes == valueRunes && cache.compositionRunes == compositionRunes {
		return cache
	}
	total := valueRunes + compositionRunes
	if len(cache.mask) < total {
		cache.mask = strings.Repeat("*", total)
	}
	cache.valueRunes = valueRunes
	cache.compositionRunes = compositionRunes
	cache.valid = true
	if current := world.GetMut[textFieldMaskCache](owner); current != nil {
		*current = cache
	}
	return cache
}

func maskedTextFieldValue(world *ecs.World, owner ecs.Entity, field TextField) string {
	cache := textFieldMask(world, owner, field)
	return cache.mask[:cache.valueRunes]
}

func maskedTextFieldPrefix(world *ecs.World, owner ecs.Entity, field TextField, caret int) string {
	cache := textFieldMask(world, owner, field)
	caret = max(0, min(caret, cache.valueRunes))
	return cache.mask[:caret+cache.compositionRunes]
}

func textFieldDisplay(world *ecs.World, owner ecs.Entity, field TextField) string {
	if !field.Password {
		if field.Composition != "" {
			if cache := textFieldDisplayCacheRef(world, owner, field, field.Caret); cache != nil && cache.displayValid {
				return cache.display
			}
			if cache := textFieldDisplayCacheMut(world, owner, field, field.Caret); cache != nil {
				if !cache.displayValid {
					cache.display = inputDisplay(field.Value, field.Placeholder, false, field.Focused, field.Composition, field.Caret)
					cache.displayValid = true
				}
				return cache.display
			}
		}
		return inputDisplay(field.Value, field.Placeholder, false, field.Focused, field.Composition, field.Caret)
	}
	if field.Value == "" && field.Composition == "" && !field.Focused {
		return field.Placeholder
	}
	cache := textFieldMask(world, owner, field)
	return cache.mask[:cache.valueRunes+cache.compositionRunes]
}

func textFieldDisplayCacheMatches(cache *textFieldDisplayCache, field TextField, caret int) bool {
	return cache.valid && cache.value == field.Value && cache.placeholder == field.Placeholder && cache.composition == field.Composition && cache.caret == caret && cache.focused == field.Focused
}

func textFieldDisplayCacheRef(world *ecs.World, owner ecs.Entity, field TextField, caret int) *textFieldDisplayCache {
	cache := world.GetRef[textFieldDisplayCache](owner)
	if cache == nil || !textFieldDisplayCacheMatches(cache, field, caret) {
		return nil
	}
	return cache
}

func textFieldDisplayCacheMut(world *ecs.World, owner ecs.Entity, field TextField, caret int) *textFieldDisplayCache {
	cache := world.GetMut[textFieldDisplayCache](owner)
	if cache == nil {
		return nil
	}
	if !textFieldDisplayCacheMatches(cache, field, caret) {
		*cache = textFieldDisplayCache{
			value: field.Value, placeholder: field.Placeholder, composition: field.Composition,
			caret: caret, focused: field.Focused, valid: true,
		}
	}
	return cache
}

func runeCount(value string) int {
	return utf8.RuneCountInString(value)
}

func runeByteIndex(value string, target int) int {
	if target <= 0 {
		return 0
	}
	index := 0
	for byteIndex := range value {
		if index == target {
			return byteIndex
		}
		index++
	}
	return len(value)
}

func numberInputStepIcon(world *ecs.World, step *NumberInputStep) IconStyle {
	input, ok := world.Get[NumberInput](step.Input)
	if !ok {
		return IconStyle{}
	}
	if step.Direction > 0 {
		return input.UpIcon
	}
	return input.DownIcon
}

// The display version is independent of the committed document while IME
// composition is active. Unchanged pieces remain shared with the document.
func textFieldVisualSnapshot(world *ecs.World, owner ecs.Entity, field TextField) piecetree.Snapshot {
	if field.Buffer == nil {
		return piecetree.FromString(textFieldDisplay(world, owner, field))
	}
	source := field.Source
	if field.Password {
		return piecetree.FromString(textFieldDisplay(world, owner, field))
	}
	if field.Composition == "" {
		if source.Len() == 0 && !field.Focused {
			return piecetree.FromString(field.Placeholder)
		}
		return source
	}
	if cache := world.GetMut[textFieldDisplayCache](owner); cache != nil {
		if cache.source == source && cache.composition == field.Composition && cache.caret == field.Caret && cache.anchor == field.Anchor && cache.displayValid {
			return cache.visual
		}
		start, end := orderedSelection(field.Caret, field.Anchor)
		visual := source.Replace(source.ByteOffset(start), source.ByteOffset(end), field.Composition)
		*cache = textFieldDisplayCache{source: source, visual: visual, composition: field.Composition, caret: field.Caret, anchor: field.Anchor, displayValid: true}
		return visual
	}
	start, end := orderedSelection(field.Caret, field.Anchor)
	return source.Replace(source.ByteOffset(start), source.ByteOffset(end), field.Composition)
}
func setTextFieldVisual(world *ecs.World, owner ecs.Entity, field TextField, text *scene.Text2D) {
	if field.Buffer != nil {
		text.Value = ""
		text.Source = textFieldVisualSnapshot(world, owner, field)
	} else {
		text.Source = piecetree.Snapshot{}
		text.Value = textFieldDisplay(world, owner, field)
	}
}
