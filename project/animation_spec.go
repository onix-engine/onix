package project

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/scene"
)

// AnimationSpecValue is a keyframe value supported by the project file format.
type AnimationSpecValue interface {
	float32 | bool | TextureSpec
}

type AnimationKeyframeSpec[T AnimationSpecValue] struct {
	Value      T                    `json:"value"`
	InTangent  T                    `json:"inTangent,omitzero"`
	OutTangent T                    `json:"outTangent,omitzero"`
	Tween      scene.AnimationTween `json:"tween,omitempty"`
	Curve      scene.AnimationCurve `json:"curve,omitzero"`
	Time       float32              `json:"time"`
}

// EffectiveAnimationTween returns the curve used for the segment starting at
// key, defaulting to the track's type-specific curve.
func (key AnimationKeyframeSpec[T]) EffectiveAnimationTween(defaultTween scene.AnimationTween) scene.AnimationTween {
	tween := key.Tween
	if tween == "" {
		tween = defaultTween
	}
	return tween
}

type AnimationTrackSpec[T AnimationSpecValue] struct {
	Binding   scene.AnimationBinding     `json:"binding"`
	TimeTween scene.AnimationTween       `json:"timeTween,omitempty"`
	Keyframes []AnimationKeyframeSpec[T] `json:"keyframes"`
	TimeCurve scene.AnimationCurve       `json:"timeCurve,omitzero"`
}

type AnimationEventSpec struct {
	Name  string  `json:"name"`
	Value string  `json:"value,omitempty"`
	Time  float32 `json:"time"`
}

type AnimationClipSpec struct {
	FloatTracks   []AnimationTrackSpec[float32]     `json:"floatTracks,omitempty"`
	TextureTracks []AnimationTrackSpec[TextureSpec] `json:"textureTracks,omitempty"`
	BoolTracks    []AnimationTrackSpec[bool]        `json:"boolTracks,omitempty"`
	Events        []AnimationEventSpec              `json:"events,omitempty"`
	Duration      float32                           `json:"duration"`
	SampleRate    float32                           `json:"sampleRate"`
	Loop          bool                              `json:"loop"`
}

// Clone returns an independent authoring copy, including texture slice data.
func (s AnimationClipSpec) Clone() AnimationClipSpec {
	clone := s
	clone.FloatTracks = cloneAnimationTrackSpecs(s.FloatTracks)
	clone.TextureTracks = cloneAnimationTrackSpecs(s.TextureTracks)
	clone.BoolTracks = cloneAnimationTrackSpecs(s.BoolTracks)
	clone.Events = slices.Clone(s.Events)
	for track := range clone.TextureTracks {
		for key := range clone.TextureTracks[track].Keyframes {
			if s.TextureTracks[track].Keyframes[key].Value.Slice != nil {
				value := *s.TextureTracks[track].Keyframes[key].Value.Slice
				clone.TextureTracks[track].Keyframes[key].Value.Slice = &value
			}
		}
	}
	return clone
}

func cloneAnimationTrackSpecs[T AnimationSpecValue](tracks []AnimationTrackSpec[T]) []AnimationTrackSpec[T] {
	clone := slices.Clone(tracks)
	for index := range clone {
		clone[index].Keyframes = slices.Clone(tracks[index].Keyframes)
	}
	return clone
}

// Validate validates an inline animation clip.
func (s AnimationClipSpec) Validate() error {
	id := "inline"
	if s.Duration <= 0 || !finiteAnimationSpecValue(s.Duration) {
		return errors.New("animation " + strconv.Quote(id) + " duration must be positive")
	}
	if !finiteAnimationSpecValue(s.SampleRate) || s.SampleRate < 0 {
		return errors.New("animation " + strconv.Quote(id) + " sampleRate must be non-negative")
	}
	if len(s.FloatTracks)+len(s.TextureTracks)+len(s.BoolTracks) == 0 {
		return errors.New("animation " + strconv.Quote(id) + " requires at least one track")
	}
	seen := make(map[scene.AnimationBinding]struct{}, len(s.FloatTracks)+len(s.TextureTracks)+len(s.BoolTracks))
	if err := validateAnimationTracks(id, s.FloatTracks, s.Duration, scene.AnimationLinear, seen, func(index int, track AnimationTrackSpec[float32]) error {
		if !isFloatAnimationTarget(track.Binding.Target) {
			return errors.New("animation " + strconv.Quote(id) + " float track " + strconv.Itoa(index) + " has unsupported target " + strconv.Quote(string(track.Binding.Target)))
		}
		return nil
	}, func(_ int, track AnimationTrackSpec[float32]) error {
		for keyIndex, key := range track.Keyframes {
			if !finiteAnimationSpecValue(key.Value) {
				return errors.New("animation " + strconv.Quote(id) + " binding " + strconv.Quote(track.Binding.Path) + " target " + strconv.Quote(string(track.Binding.Target)) + " keyframe " + strconv.Itoa(keyIndex) + " value must be finite")
			}
			if !finiteAnimationSpecValue(key.InTangent) || !finiteAnimationSpecValue(key.OutTangent) {
				return errors.New("animation " + strconv.Quote(id) + " binding " + strconv.Quote(track.Binding.Path) + " target " + strconv.Quote(string(track.Binding.Target)) + " keyframe " + strconv.Itoa(keyIndex) + " tangents must be finite")
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := validateAnimationTracks(id, s.TextureTracks, s.Duration, scene.AnimationStep, seen, func(index int, track AnimationTrackSpec[TextureSpec]) error {
		if track.Binding.Target != scene.AnimationTargetSpriteTexture {
			return errors.New("animation " + strconv.Quote(id) + " texture track " + strconv.Itoa(index) + " has unsupported target " + strconv.Quote(string(track.Binding.Target)))
		}
		return nil
	}, func(_ int, track AnimationTrackSpec[TextureSpec]) error {
		for keyIndex := range track.Keyframes {
			if err := track.Keyframes[keyIndex].Value.validate(false); err != nil {
				return errutil.Wrap("animation "+strconv.Quote(id)+" binding "+strconv.Quote(track.Binding.Path)+" target "+strconv.Quote(string(track.Binding.Target))+" keyframe "+strconv.Itoa(keyIndex)+" texture ", err)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := validateAnimationTracks(id, s.BoolTracks, s.Duration, scene.AnimationStep, seen, func(index int, track AnimationTrackSpec[bool]) error {
		if track.Binding.Target != scene.AnimationTargetVisibility {
			return errors.New("animation " + strconv.Quote(id) + " bool track " + strconv.Itoa(index) + " has unsupported target " + strconv.Quote(string(track.Binding.Target)))
		}
		return nil
	}, nil); err != nil {
		return err
	}
	previousEventTime := float32(-1)
	for index, event := range s.Events {
		if strings.TrimSpace(event.Name) == "" {
			return errors.New("animation " + strconv.Quote(id) + " event " + strconv.Itoa(index) + " name is required")
		}
		if !finiteAnimationSpecValue(event.Time) || event.Time < 0 || event.Time > s.Duration {
			return errors.New("animation " + strconv.Quote(id) + " event " + strconv.Itoa(index) + " time must be between 0 and duration")
		}
		if event.Time < previousEventTime {
			return errors.New("animation " + strconv.Quote(id) + " event times must be sorted")
		}
		previousEventTime = event.Time
	}
	return nil
}

func isFloatAnimationTarget(target scene.AnimationTarget) bool {
	switch target {
	case scene.AnimationTargetSpriteAlpha,
		scene.AnimationTargetTransformPositionX,
		scene.AnimationTargetTransformPositionY,
		scene.AnimationTargetTransformPositionZ,
		scene.AnimationTargetTransformScaleX,
		scene.AnimationTargetTransformScaleY,
		scene.AnimationTargetTransformScaleZ,
		scene.AnimationTargetTransformRotationX,
		scene.AnimationTargetTransformRotationY,
		scene.AnimationTargetTransformRotationZ:
		return true
	default:
		return false
	}
}

func finiteAnimationSpecValue(value float32) bool {
	return !math.IsNaN(float64(value)) && !math.IsInf(float64(value), 0)
}

func claimAnimationBinding(id string, binding scene.AnimationBinding, seen map[scene.AnimationBinding]struct{}) error {
	if _, exists := seen[binding]; exists {
		return errors.New("animation " + strconv.Quote(id) + " contains duplicate binding " + strconv.Quote(binding.Path) + " target " + strconv.Quote(string(binding.Target)))
	}
	seen[binding] = struct{}{}
	return nil
}

func validateAnimationTracks[T AnimationSpecValue](id string, tracks []AnimationTrackSpec[T], duration float32, defaultTween scene.AnimationTween, seen map[scene.AnimationBinding]struct{}, validateTarget, validateValues func(int, AnimationTrackSpec[T]) error) error {
	for index, track := range tracks {
		if err := scene.ValidateAnimationTimeCurve(track.TimeTween, track.TimeCurve); err != nil {
			return errutil.Wrap("animation "+strconv.Quote(id)+" track "+strconv.Itoa(index)+" target "+strconv.Quote(string(track.Binding.Target))+": ", err)
		}
		if validateTarget != nil {
			if err := validateTarget(index, track); err != nil {
				return err
			}
		}
		if err := validateAnimationTrack(id, track.Binding, track.Keyframes, duration, defaultTween); err != nil {
			return err
		}
		if validateValues != nil {
			if err := validateValues(index, track); err != nil {
				return err
			}
		}
		if err := claimAnimationBinding(id, track.Binding, seen); err != nil {
			return err
		}
	}
	return nil
}

func validateAnimationTrack[T AnimationSpecValue](id string, binding scene.AnimationBinding, keys []AnimationKeyframeSpec[T], duration float32, defaultTween scene.AnimationTween) error {
	if strings.TrimSpace(string(binding.Target)) == "" {
		return errors.New("animation " + strconv.Quote(id) + " contains a track without a target")
	}
	if err := validateAnimationBindingPath(binding.Path); err != nil {
		return errutil.Wrap("animation "+strconv.Quote(id)+" target "+strconv.Quote(string(binding.Target))+": ", err)
	}
	if len(keys) == 0 {
		return errors.New("animation " + strconv.Quote(id) + " binding " + strconv.Quote(binding.Path) + " target " + strconv.Quote(string(binding.Target)) + " requires at least one keyframe")
	}
	previous := float32(-1)
	for index, key := range keys {
		if !finiteAnimationSpecValue(key.Time) || key.Time < 0 || key.Time > duration {
			return errors.New("animation " + strconv.Quote(id) + " binding " + strconv.Quote(binding.Path) + " target " + strconv.Quote(string(binding.Target)) + " keyframe " + strconv.Itoa(index) + " time must be between 0 and duration")
		}
		if index > 0 && key.Time <= previous {
			return errors.New("animation " + strconv.Quote(id) + " binding " + strconv.Quote(binding.Path) + " target " + strconv.Quote(string(binding.Target)) + " keyframe times must be strictly increasing")
		}
		tween := key.Tween
		if tween == "" {
			tween = defaultTween
		}
		if !tween.Valid() {
			return errors.New("animation " + strconv.Quote(id) + " binding " + strconv.Quote(binding.Path) + " target " + strconv.Quote(string(binding.Target)) + " keyframe " + strconv.Itoa(index) + " has unsupported tween " + strconv.Quote(string(tween)))
		}
		if defaultTween == scene.AnimationStep && tween != scene.AnimationStep {
			return errors.New("animation " + strconv.Quote(id) + " binding " + strconv.Quote(binding.Path) + " target " + strconv.Quote(string(binding.Target)) + " only supports step tween")
		}
		if tween == scene.AnimationBezier {
			if err := key.Curve.Validate(); err != nil {
				return errutil.Wrap("animation "+strconv.Quote(id)+" binding "+strconv.Quote(binding.Path)+" target "+strconv.Quote(string(binding.Target))+" keyframe "+strconv.Itoa(index)+": ", err)
			}
		}
		previous = key.Time
	}
	return nil
}

func validateAnimationBindingPath(path string) error {
	if path == "" {
		return nil
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.TrimSpace(segment) != segment {
			return errors.New("animation binding path " + strconv.Quote(path) + " is invalid")
		}
	}
	return nil
}

// compileAnimationClipSpec builds the immutable runtime clip embedded in a
// animation component. Non-empty binding paths resolve to descendant entities.
func (r *Resources) compileAnimationClipSpec(spec AnimationClipSpec, id string) (*scene.AnimationClip, error) {
	if r == nil {
		return nil, errors.New("resources are nil")
	}
	if strings.TrimSpace(id) == "" {
		id = "inline"
	}
	if spec.SampleRate <= 0 {
		spec.SampleRate = 60
	}
	if err := spec.Validate(); err != nil {
		return nil, errutil.Wrap("animation "+strconv.Quote(id)+": ", err)
	}
	clip := &scene.AnimationClip{Duration: spec.Duration}
	clip.Events = make([]scene.AnimationEvent, len(spec.Events))
	for index, event := range spec.Events {
		clip.Events[index] = scene.AnimationEvent{Time: event.Time, Name: event.Name, Value: event.Value}
	}
	clip.FloatTracks = compileAnimationTracks(spec.FloatTracks, scene.AnimationLinear)
	clip.BoolTracks = compileAnimationTracks(spec.BoolTracks, scene.AnimationStep)
	clip.TextureTracks = make([]scene.AnimationTrack[*graphics.Texture], len(spec.TextureTracks))
	for trackIndex, track := range spec.TextureTracks {
		keys := make([]scene.AnimationKeyframe[*graphics.Texture], len(track.Keyframes))
		for keyIndex, key := range track.Keyframes {
			texture, err := r.texture(&key.Value)
			if err != nil {
				return nil, errutil.Wrap("load animation "+strconv.Quote(id)+" binding "+strconv.Quote(track.Binding.Path)+" target "+strconv.Quote(string(track.Binding.Target))+" keyframe "+strconv.Itoa(keyIndex)+": ", err)
			}
			keys[keyIndex] = key.compileAnimationKeyframe(texture, scene.AnimationStep)
		}
		// The compiler owns this freshly allocated keyframe slice, so avoid the
		// defensive copy performed by the public constructor.
		clip.TextureTracks[trackIndex] = scene.AnimationTrack[*graphics.Texture]{Binding: track.Binding, Keyframes: keys, TimeTween: track.TimeTween, TimeCurve: track.TimeCurve}
	}
	if err := clip.Prepare(); err != nil {
		return nil, errutil.Wrap("animation "+strconv.Quote(id)+": ", err)
	}
	return clip, nil
}

func compileAnimationTracks[T float32 | bool](tracks []AnimationTrackSpec[T], defaultTween scene.AnimationTween) []scene.AnimationTrack[T] {
	result := make([]scene.AnimationTrack[T], len(tracks))
	for trackIndex, track := range tracks {
		keys := make([]scene.AnimationKeyframe[T], len(track.Keyframes))
		for keyIndex, key := range track.Keyframes {
			keys[keyIndex] = key.compileAnimationKeyframe(key.Value, defaultTween)
			keys[keyIndex].InTangent = key.InTangent
			keys[keyIndex].OutTangent = key.OutTangent
		}
		// The compiler owns this freshly allocated keyframe slice, so avoid the
		// defensive copy performed by the public constructor.
		result[trackIndex] = scene.AnimationTrack[T]{Binding: track.Binding, Keyframes: keys, TimeTween: track.TimeTween, TimeCurve: track.TimeCurve}
	}
	return result
}

func (key AnimationKeyframeSpec[S]) compileAnimationKeyframe[T scene.AnimationClipValue](value T, defaultTween scene.AnimationTween) scene.AnimationKeyframe[T] {
	return scene.AnimationKeyframe[T]{
		Time: key.Time, Value: value,
		Tween: key.EffectiveAnimationTween(defaultTween),
		Curve: key.Curve,
	}
}

// DefaultAnimationClip creates the initial clip for an animation component
// that has no authored clip yet. Its first keyframe initializes the horizontal position.
func DefaultAnimationClip(x float32) AnimationClipSpec {
	return AnimationClipSpec{
		Duration:   1,
		SampleRate: 60,
		FloatTracks: []AnimationTrackSpec[float32]{{
			Binding: scene.AnimationBinding{Target: scene.AnimationTargetTransformPositionX},
			Keyframes: []AnimationKeyframeSpec[float32]{{
				Time: 0, Value: x, Tween: scene.AnimationLinear,
			}},
		}},
	}
}
