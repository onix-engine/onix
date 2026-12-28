package module

import (
	"errors"
	"strconv"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

func transformBundle(t project.ModTransform, ui bool, parent ecs.Entity, order int, visible, active bool, anchor *scene.Anchor) ecs.Bundle {
	b := ecs.NewBundle(7)
	if ui {
		b.Put(moduleUITransform(t))
		b.Put(scene.UIGlobalTransform{Matrix: mgl32.Ident4()})
	} else {
		b.Put(moduleTransform(t))
		b.Put(scene.GlobalTransform{Matrix: mgl32.Ident4()})
	}
	if anchor != nil {
		b.Put(*anchor)
	} else if ui {
		b.Put(scene.AnchorTopLeft)
	}
	if parent != 0 {
		b.Put(scene.Parent{Entity: parent})
	}
	b.Put(scene.SiblingOrder(order))
	b.Put(scene.Visibility{Visible: visible})
	b.Put(scene.Activity{Active: active})
	return b
}

func moduleUITransform(t project.ModTransform) scene.UITransform {
	local := scene.NewUITransform()
	local.Translation = scene.Px2(t.Position[0], t.Position[1])
	local.Scale = mgl32.Vec2{t.Scale[0], t.Scale[1]}
	local.Rotation = t.Rotation[2]
	return local
}

func moduleTransform(t project.ModTransform) scene.Transform {
	rotation := mgl32.QuatRotate(t.Rotation[2], mgl32.Vec3{0, 0, 1}).Mul(mgl32.QuatRotate(t.Rotation[1], mgl32.Vec3{0, 1, 0})).Mul(mgl32.QuatRotate(t.Rotation[0], mgl32.Vec3{1, 0, 0}))
	return scene.Transform{Translation: mgl32.Vec3(t.Position), Rotation: rotation, Scale: mgl32.Vec3(t.Scale)}
}

func installAlternateTransform(w *ecs.World, e ecs.Entity, t project.ModTransform, ui bool) {
	if ui && !w.Has[scene.UITransform](e) {
		_ = w.Insert2(e, moduleUITransform(t), scene.UIGlobalTransform{Matrix: mgl32.Ident4()})
	} else if !ui && !w.Has[scene.Transform](e) {
		_ = w.Insert2(e, moduleTransform(t), scene.GlobalTransform{Matrix: mgl32.Ident4()})
	}
}

type privateResources struct {
	store *project.Resources
	refs  int
}

func (r *Runtime) acquireResources(c *Context) error {
	shared := r.contentResources[c.definition.ID]
	if shared == nil {
		store, err := project.OpenModResources(r.options.Source, c.definition, r.options.Resources)
		if err != nil {
			return err
		}
		store.BindStartupImages(r.world)
		shared = &privateResources{store: store}
		r.contentResources[c.definition.ID] = shared
	}
	shared.refs++
	c.resources = shared
	return nil
}

func (r *Runtime) spawnContent(c *Context, t project.ModTransform, spec project.ModComponents, parent ecs.Entity, order int, ui, visible bool) (ecs.Entity, error) {
	b := transformBundle(t, ui, parent, order, visible, c.enabled, spec.Anchor)
	prepared := false
	if p := r.preparedContent; p != nil && p.index < len(p.items) {
		item := &p.items[p.index]
		p.index++
		if item.store == c.resources {
			b.Extend(item.bundle)
			prepared = true
		}
	}
	if !prepared {
		if err := r.content.appendTo(c.resources.store, &b, spec); err != nil {
			return 0, err
		}
	}

	return r.world.Spawn(b), nil
}

func (r *Runtime) installContent(c *Context) error {
	if err := r.bindContent(c, c.root, "", c.definition.Components); err != nil {
		return err
	}
	for _, element := range c.definition.Elements {
		if err := r.bindContent(c, c.elements[element.ID], element.ID, element.Components); err != nil {
			return errutil.Wrap("element "+element.ID+": ", err)
		}
	}
	return nil
}

func (r *Runtime) bindContent(c *Context, entity ecs.Entity, name string, components project.ModComponents) error {
	if collision := components.Collision; collision != nil {
		bridge := r.content.collision2D
		if components.RigidBody3D != nil {
			bridge = r.content.collision3D
		}
		if err := bridge.bind(c, entity, name, collision.Emit); err != nil {
			return err
		}
	}
	if components.Material != nil {
		r.content.registerMaterial(r.world)
	}
	if spec := components.Input; spec != nil && spec.Pointer {
		width, height := float32(0), float32(0)
		if len(components.Size) == 2 {
			width, height = components.Size[0], components.Size[1]
		}
		if sprite, ok := r.world.Get[scene.Sprite2D](entity); ok {
			width, height = sprite.Width, sprite.Height
		}
		if err := r.world.Insert(entity, scene.InputTarget2D{Width: width, Height: height, Disabled: !c.enabled}); err != nil {
			return err
		}

	}
	if components.Animation != nil {
		return r.content.bindAnimation(c, entity)
	}
	return nil
}

func (c *Context) bindAnimation(entity ecs.Entity) error {
	a := c.runtime.world.GetMut[scene.Animator](entity)
	if a == nil || a.Clip == nil {
		return errors.New("animation component is missing")
	}
	floats, err := c.bindPrivateTracks(entity, a.Clip.FloatTracks)
	if err != nil {
		return err
	}
	textures, err := c.bindPrivateTracks(entity, a.Clip.TextureTracks)
	if err != nil {
		return err
	}
	bools, err := c.bindPrivateTracks(entity, a.Clip.BoolTracks)
	if err != nil {
		return err
	}
	a.BindTargets(entity, floats, textures, bools)
	return nil
}

func (c *Context) bindPrivateTracks[T scene.AnimationClipValue](owner ecs.Entity, tracks []scene.AnimationTrack[T]) ([]ecs.Entity, error) {
	result := make([]ecs.Entity, len(tracks))
	for i := range tracks {
		target, err := c.animationTarget(owner, tracks[i].Binding)
		if err != nil {
			return nil, err
		}
		result[i] = target
	}
	return result, nil
}

func (c *Context) animationTarget(owner ecs.Entity, binding scene.AnimationBinding) (ecs.Entity, error) {
	e := owner
	if binding.Path != "" {
		e = c.elements[binding.Path]
		if e == 0 {
			return 0, errors.New("animation target " + strconv.Quote(binding.Path) + " is not private content")
		}
	}
	w := c.runtime.world
	switch binding.Target {
	case scene.AnimationTargetSpriteTexture, scene.AnimationTargetSpriteAlpha:
		if !w.Has[scene.Sprite2D](e) {
			return 0, errors.New("animation target " + strconv.Quote(binding.Path) + " has no sprite")
		}
	case scene.AnimationTargetVisibility:
		if !w.Has[scene.Visibility](e) {
			return 0, ErrType
		}
	default:
		if !w.Has[scene.UITransform](e) && !w.Has[scene.Transform](e) {
			return 0, ErrType
		}
	}
	return e, nil
}
