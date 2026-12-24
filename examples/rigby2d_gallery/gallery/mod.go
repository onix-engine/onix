package gallery

import (
	"errors"
	"slices"
	"strconv"

	"github.com/onix-engine/onix/examples/rigby2d_gallery/contracts"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/module"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/rigby2d"
	"github.com/onix-engine/onix/scene"
)

type galleryItem struct {
	entity     module.Entity
	player     *rigby2d.Player
	animations []string
}

type Mod struct {
	option              module.Emitter[contracts.AnimationOption]
	selection           module.Emitter[contracts.GallerySelection]
	resource, animation module.Slot
	items               [8]galleryItem
	animationRevision   module.SlotRevision
	selected, playing   int
}

func (m *Mod) Install(c *module.Context) error {
	var err error
	if m.resource, err = c.Slot("resource"); err != nil {
		return err
	}
	if m.animation, err = c.Slot("animation"); err != nil {
		return err
	}
	if m.option, err = c.BindEmitter[contracts.AnimationOption]("option"); err != nil {
		return err
	}
	if m.selection, err = c.BindEmitter[contracts.GallerySelection]("selection"); err != nil {
		return err
	}
	for index, name := range [...]string{"coin", "goblins", "raptor", "spineboy", "stretchyman", "stretchyman-ik", "tank", "vine"} {
		entity, err := c.Element(name)
		if err != nil {
			return err
		}
		component, ok := c.Get[scene.Rigby2D](entity)
		if !ok || component.Player == nil || component.Player.Track(0) == nil {
			return errors.New("rigby2d gallery: missing base animation for " + strconv.Quote(name))
		}
		m.items[index] = galleryItem{entity, component.Player, component.Player.Resource().Animations()}
	}
	m.selected, m.playing = -1, -1
	if err := module.OnSlotsChange(c, []string{"resource", "animation"}, m.applySelection); err != nil {
		return err
	}
	return m.applySelection(c)
}

func (m *Mod) OnResource(_ *module.Context, index int64) error {
	if index < 0 || index >= int64(len(m.items)) {
		return module.ErrInvalid
	}
	if err := m.resource.Set(project.SlotValue{Type: project.IntValue, Integer: index}); err != nil {
		return err
	}
	return m.animation.Set(project.SlotValue{Type: project.IntValue, Integer: -1})
}

func (m *Mod) OnAnimation(_ *module.Context, index int64) error {
	resource, err := m.resource.Read[int64]()
	if err != nil {
		return err
	}
	if resource < 0 || resource >= int64(len(m.items)) || index < 0 || index >= int64(len(m.items[resource].animations)) {
		return module.ErrInvalid
	}
	return m.animation.Set(project.SlotValue{Type: project.IntValue, Integer: index})
}

func (m *Mod) applySelection(c *module.Context) error {
	resource, err := m.resource.Read[int64]()
	if err != nil {
		return err
	}
	animation, err := m.animation.Read[int64]()
	if err != nil {
		return err
	}
	if resource < 0 || resource >= int64(len(m.items)) {
		return module.ErrInvalid
	}
	item := &m.items[resource]
	changedResource := m.selected != int(resource)
	if changedResource && m.selected >= 0 && m.animation.Revision() == m.animationRevision {
		animation = -1
	}
	if animation == -1 {
		animation = int64(max(0, slices.Index(item.animations, item.player.Track(0).Name())))
		if err := m.animation.Set(project.SlotValue{Type: project.IntValue, Integer: animation}); err != nil {
			return err
		}
	}
	if animation < 0 || animation >= int64(len(item.animations)) {
		return module.ErrInvalid
	}
	if !changedResource && m.playing == int(animation) {
		return nil
	}
	if changedResource {
		for index, entry := range m.items {
			if err := c.Set(entry.entity, scene.Visibility{Visible: index == int(resource)}); err != nil {
				return err
			}
		}
		for index, name := range item.animations {
			if err := m.option.Emit(contracts.AnimationOption{Index: int64(index), Label: name}); err != nil {
				return err
			}
		}
	}
	name := item.animations[animation]
	if item.player.Track(0).Name() == name {
		if err := item.player.Seek(0, 0); err != nil {
			return err
		}
	} else if err := item.player.SetAnimation(name, true); err != nil {
		return err
	}
	if err := fitPlayer(c, *item); err != nil {
		return err
	}
	m.selected, m.playing = int(resource), int(animation)
	m.animationRevision = m.animation.Revision()
	return m.selection.Emit(contracts.GallerySelection{Resource: resource, Animation: animation, Count: int64(len(item.animations))})
}

func fitPlayer(c *module.Context, item galleryItem) error {
	minX, minY, maxX, maxY, ok := item.player.AnimationBounds()
	if !ok || maxX <= minX || maxY <= minY {
		return errors.New("rigby2d gallery: animation " + strconv.Quote(item.player.Track(0).Name()) + " has no drawable bounds")
	}
	scale := min(900/(maxX-minX), 600/(maxY-minY), 1.6)
	transform, ok := c.Get[scene.UITransform](item.entity)
	if !ok {
		return module.ErrType
	}
	transform.Translation = scene.Px2(-(minX+maxX)*scale*.5, -(minY+maxY)*scale*.5)
	transform.Scale = mgl32.Vec2{scale, scale}
	return c.Set(item.entity, transform)
}
