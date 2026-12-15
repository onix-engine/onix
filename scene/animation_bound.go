package scene

import (
	"errors"
	"iter"
	"strconv"

	"github.com/onix-engine/onix/ecs"
)

// Root-only playback uses precompiled indices and resolves its components once.
// Bound playback visits every track in the same order with its concrete target.
func playbackTracks[T AnimationClipValue](tracks []AnimationTrack[T], roots []int, a *Animator, targets []ecs.Entity) iter.Seq2[int, ecs.Entity] {
	return func(yield func(int, ecs.Entity) bool) {
		if !a.IsBound() {
			for _, i := range roots {
				if !yield(i, 0) {
					return
				}
			}
			return
		}
		for i := range tracks {
			if !yield(i, a.boundTarget(targets, i, tracks[i].root)) {
				return
			}
		}
	}
}

func applyAnimator(world *ecs.World, entity ecs.Entity, a *Animator, bindings *animationComponentBindings) error {
	if a == nil || a.Clip == nil || !isFiniteAnimationValue(a.Time()) {
		return nil
	}
	clip, time := a.Clip, a.Time()
	floats, textures, bools := a.boundTargetSlices()
	floatCursors, textureCursors, boolCursors := a.cursorSlices()
	bound := a.IsBound()
	var root animationTargetComponents
	var rotation animationRotationValues
	if !bound {
		var err error
		root, err = animationComponents(world, entity, clip.rootRequirements, bindings)
		if err != nil {
			return err
		}
		if clip.hasRootRotationTracks {
			rotation = animationRotationValuesForEntity(world, entity)
		}
	}
	for i, target := range playbackTracks(clip.TextureTracks, clip.rootTextureTracks, a, textures) {
		if bound && target == 0 {
			return animationTargetError("texture", i)
		}
		value, ok := clip.TextureTracks[i].sampleDiscreteAt(time, &textureCursors[i])
		if !ok {
			continue
		}
		access := root.sprite
		if bound {
			access = bindings.sprite.Access(world.Row(target))
			if access.Ref() == nil {
				return animationEntityComponentError(target, "Sprite2D")
			}
		}
		// Animated textures replace the static texture's nine-slice settings.
		if sprite := access.Ref(); sprite.Texture != value || sprite.Slice != nil {
			sprite = access.Mut()
			sprite.Texture, sprite.Slice = value, nil
		}
	}
	for i, target := range playbackTracks(clip.FloatTracks, clip.rootFloatTracks, a, floats) {
		if bound && target == 0 {
			return animationTargetError("float", i)
		}
		track := &clip.FloatTracks[i]
		if bound && isAnimationRotationTarget(track.target) {
			if a.rotationGroupFirst[i] == i {
				if err := a.applyBoundRotation(world, target, bindings, i, floatCursors, time); err != nil {
					return err
				}
			}
			continue
		}
		value, ok := sampleAnimationFloatTrackAt(track, time, &floatCursors[i])
		if !ok || !bound && rotation.set(track.target, value) {
			continue
		}
		components := &root
		if bound {
			resolved, err := animationComponents(world, target, animationRequirement(track.target), bindings)
			if err != nil {
				return err
			}
			components = &resolved
		}
		if err := applyFloatAnimationTarget(components, track.target, value); err != nil {
			return err
		}
	}
	if rotation.any() {
		if err := applyRotationAnimationTarget(&root, rotation); err != nil {
			return err
		}
	}
	a.baselinesReady = true
	for i, target := range playbackTracks(clip.BoolTracks, clip.rootBoolTracks, a, bools) {
		if bound && target == 0 {
			return animationTargetError("bool", i)
		}
		value, ok := clip.BoolTracks[i].sampleDiscreteAt(time, &boolCursors[i])
		if !ok {
			continue
		}
		access := root.visibility
		if bound {
			access = bindings.visibility.Access(world.Row(target))
			if access.Ref() == nil {
				return animationEntityComponentError(target, "Visibility")
			}
		}
		ecs.CommitComponent(access, Visibility{Visible: value})
	}
	return nil
}

func (a *Animator) applyBoundRotation(world *ecs.World, target ecs.Entity, bindings *animationComponentBindings, first int, cursors []int, time float32) error {
	if !a.baselinesReady {
		a.rotationBaselines[first] = animationRotationValuesForEntity(world, target)
	}
	group := a.rotationBaselines[first]
	for i := first; i >= 0; i = a.rotationGroupNext[i] {
		track := &a.Clip.FloatTracks[i]
		if value, ok := sampleAnimationFloatTrackAt(track, time, &cursors[i]); ok {
			group.set(track.target, value)
		}
	}
	if !group.any() {
		return nil
	}
	components, err := animationComponents(world, target, animationNeedsTransform, bindings)
	if err != nil {
		return err
	}
	return applyRotationAnimationTarget(&components, group)
}

// Link each entity's rotation tracks in authoring order in one pass. A seek
// refreshes only the baseline angles. It leaves these links intact.
func (a *Animator) bindRotationGroups() {
	a.baselinesReady = false
	clear(a.rotationTails)
	count := 0
	if a.IsBound() && a.Clip != nil && a.Clip.hasRotationTracks {
		count = len(a.Clip.FloatTracks)
	}
	a.rotationBaselines = reuseAnimationSlice(a.rotationBaselines, count)
	a.rotationGroupFirst = reuseAnimationSlice(a.rotationGroupFirst, count)
	a.rotationGroupNext = reuseAnimationSlice(a.rotationGroupNext, count)
	if count == 0 {
		return
	}
	if a.rotationTails == nil {
		a.rotationTails = make(map[ecs.Entity]int)
	}
	floats, _, _ := a.boundTargetSlices()
	for i := range a.Clip.FloatTracks {
		track := &a.Clip.FloatTracks[i]
		if !isAnimationRotationTarget(track.target) {
			continue
		}
		entity := a.boundTarget(floats, i, track.root)
		if entity == 0 {
			continue
		}
		first := i
		if tail, ok := a.rotationTails[entity]; ok {
			first = a.rotationGroupFirst[tail]
			a.rotationGroupNext[tail] = i
		}
		a.rotationGroupFirst[i], a.rotationGroupNext[i] = first, -1
		a.rotationTails[entity] = i
	}
}

func (a *Animator) boundTarget(targets []ecs.Entity, index int, root bool) ecs.Entity {
	if index < len(targets) {
		return targets[index]
	}
	if root && len(targets) == 0 {
		return a.owner
	}
	return 0
}

func isAnimationRotationTarget(target animationTargetCode) bool {
	return target == animationTargetRotationX || target == animationTargetRotationY || target == animationTargetRotationZ
}

func animationTargetError(kind string, index int) error {
	return errors.New("ecs: " + kind + " animation track " + strconv.Itoa(index) + " has no bound target")
}

func animationEntityComponentError(entity ecs.Entity, component string) error {
	return errors.New("ecs: animation target entity " + strconv.FormatUint(uint64(entity), 10) + " requires " + component)
}
