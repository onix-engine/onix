package ui

import (
	"math"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/ui/html"
)

type selectorRow struct{ item, text ecs.Entity }

// The complete option data owns selection and intrinsic width. Rows are recycled
// in a ring so options that remain on screen retain their pointer identity.
type selectorPopup struct {
	labels       []string
	options      []html.SelectOption
	rows         []selectorRow
	theme        Theme
	list         ecs.Entity
	parts        [3]ecs.Entity
	controlSize  scene.Size2D
	controlShape scene.Shape2D
	width        float32
	radius       CornerRadius
	authoredFont bool
	passThrough  bool
}

func popupFor(world *ecs.World, owner ecs.Entity) *selectorPopup {
	popup, _ := world.Get[*selectorPopup](owner)
	return popup
}

func (p *selectorPopup) count() int { return max(len(p.labels), len(p.options)) }

func (p *selectorPopup) option(index int) (string, bool) {
	if p.authoredFont {
		option := p.options[index]
		return option.Label, option.Disabled
	}
	return p.labels[index], false
}

func (p *selectorPopup) measure(theme Theme) {
	p.theme = theme
	text := scene.NewText2D("")
	text.Font, text.FontSize, text.DPI = theme.Font, theme.FontSize, theme.DPI
	p.width = 0
	for index := range p.count() {
		label, _ := p.option(index)
		width, _, _ := scene.MeasureTextValue2D(&text, label)
		p.width = max(p.width, width)
	}
}

func (p *selectorPopup) bind(world *ecs.World, owner ecs.Entity, width, itemHeight, height float32) {
	_ = world.Insert(owner, p)
	p.measure(p.theme)
	if viewport := world.GetResourceRef[scene.ViewportSize](); viewport != nil && viewport.Height > 0 {
		height = min(height, viewport.Height)
	}
	p.syncRows(world, owner, selectorItemLayout{size: scene.Size2D{Width: width, Height: itemHeight}}, height)
}

func (p *selectorPopup) newRow(world *ecs.World, owner ecs.Entity) selectorRow {
	const stack = selectorPopupStackBase + 2
	bundle := interactiveSurfaceBundle(ControlOptions{StackIndex: stack, PassThrough: p.passThrough}, graphics.ColorRGBA{})
	bundle.Put(scene.Parent{Entity: p.list})
	bundle.Put(SelectorItem{Owner: owner, Index: -1})
	bundle.Put(p.radius)
	if p.authoredFont {
		bundle.Put(html.FocusOwner{Entity: owner})
	}
	entity := world.Spawn(bundle)
	textBundle := textPartBundle(entity, 12, 0, "", p.theme, 2)
	textBundle.Put(Part[ItemPart]{})
	if p.authoredFont {
		textBundle.Put(Relation[Control]{Owner: entity})
	}
	text := world.Spawn(textBundle)
	world.SetIfChanged(text, scene.UIStackIndex(stack+1))
	setVisible(world, text, false)
	setVisible(world, entity, false)
	return selectorRow{item: entity, text: text}
}

func (p *selectorPopup) syncRows(world *ecs.World, owner ecs.Entity, layout selectorItemLayout, height float32) {
	// One extra slot covers a partially visible row on either edge.
	count := 0
	if layout.size.Height > 0 && height > 0 {
		count = int(min(float64(p.count()), math.Ceil(float64(height)/float64(layout.size.Height))+1))
	}
	keep := min(count, len(p.rows))
	for _, row := range p.rows[keep:] {
		world.Despawn(row.text)
		world.Despawn(row.item)
	}
	p.rows = p.rows[:keep]
	for len(p.rows) < count {
		p.rows = append(p.rows, p.newRow(world, owner))
	}
	if count == 0 {
		return
	}
	first := min(max(0, int(-layout.scrollY/layout.size.Height)), p.count()-count)
	for index := first; index < first+count; index++ {
		slot := &p.rows[index%count]
		item := world.GetRef[SelectorItem](slot.item)
		missing := item == nil || !world.IsAlive(slot.text)
		if !missing && item.Index == index {
			continue
		}
		// A pending release must never select the new occupant of a pressed row.
		if state := world.GetRef[scene.InputState2D](slot.item); missing || state != nil && state.Pressed {
			world.Despawn(slot.text)
			world.Despawn(slot.item)
			*slot = p.newRow(world, owner)
		}
		label, disabled := p.option(index)
		*world.GetMut[SelectorItem](slot.item) = SelectorItem{Owner: owner, Index: index, Label: label, Disabled: disabled}
		SetControlDisabled(world, slot.item, disabled)
		text := world.GetMut[scene.Text2D](slot.text)
		text.Value = label
		centerTextVertically(world, slot.text, layout.size.Height)
		if p.authoredFont {
			syncAuthoredTextContent(world, slot.text, slot.item, text, nil)
		}
	}
}

func (p *selectorPopup) entities(yield func(ecs.Entity) bool) {
	if !yield(p.list) {
		return
	}
	for _, part := range p.parts {
		if !yield(part) {
			return
		}
	}
	for _, row := range p.rows {
		if !yield(row.item) || !yield(row.text) {
			return
		}
	}
}
