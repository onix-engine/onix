package compiler

import (
	"errors"
	"strconv"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

func (indices *modValidation) validateAnimation(mod *project.CompiledMod, owner string, animation *project.AnimationComponentSpec) error {
	if indices.claims == nil {
		indices.claims = make(map[scene.AnimationBinding]string)
	}
	claim := func(binding scene.AnimationBinding) error {
		if binding.Path == "" {
			binding.Path = owner
		}
		target, space := &mod.Components, mod.Space
		if binding.Path != "" {
			if index, ok := indices.elements[binding.Path]; ok {
				e := &mod.Elements[index]
				target, space = &e.Components, e.Space
			} else if index, ok := indices.slots[binding.Path]; ok {
				if mod.Slots[index].Type != project.VisualValue {
					return errors.New("animation target " + strconv.Quote(binding.Path) + " is a data slot, only visual slots can be animated")
				}
				target = nil
			} else {
				return errors.New("animation " + strconv.Quote(owner) + ": target " + strconv.Quote(binding.Path) + " is not private content")
			}
		}
		switch binding.Target {
		case scene.AnimationTargetSpriteTexture, scene.AnimationTargetSpriteAlpha:
			if target == nil || target.Sprite == nil && (target.Animation == nil || len(target.Animation.Clip.TextureTracks) == 0) {
				return errors.New("animation target " + strconv.Quote(binding.Path) + " requires a sprite")
			}
		case scene.AnimationTargetTransformPositionZ, scene.AnimationTargetTransformScaleZ, scene.AnimationTargetTransformRotationX, scene.AnimationTargetTransformRotationY:
			if space != project.CoordinateSpaceWorld {
				return errors.New("animation target " + string(binding.Target) + " requires world space")
			}
		}
		if previous, exists := indices.claims[binding]; exists && previous != owner {
			return errors.New("animation target " + strconv.Quote(binding.Path) + " " + string(binding.Target) + " is controlled by both " + strconv.Quote(previous) + " and " + strconv.Quote(owner))
		}
		indices.claims[binding] = owner
		return nil
	}
	if err := validateModTrackClaims(animation.Clip.FloatTracks, claim); err != nil {
		return err
	}
	if err := validateModTrackClaims(animation.Clip.TextureTracks, claim); err != nil {
		return err
	}
	return validateModTrackClaims(animation.Clip.BoolTracks, claim)
}

func validateModTrackClaims[T project.AnimationSpecValue](tracks []project.AnimationTrackSpec[T], claim func(scene.AnimationBinding) error) error {
	for _, track := range tracks {
		if err := claim(track.Binding); err != nil {
			return err
		}
	}
	return nil
}
