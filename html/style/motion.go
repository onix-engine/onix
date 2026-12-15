package style

import (
	"errors"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/html/css"
)

type motionInputs struct {
	transition [4]string
	animation  [8]string
}

// motionStyle is immutable after interning. Static styles have no extension;
// unrelated layout/paint styles can share the same resolved motion values.
type motionStyle struct {
	motionInputs
	animations  []CSSAnimation
	transitions [AnimatedPropertyCount]TransformTransition
	shared      bool
}

func (computed *ComputedStyle) mutableMotion() *motionStyle {
	if computed.motion == nil {
		computed.motion = new(motionStyle)
	} else if computed.motion.shared {
		copy := *computed.motion
		copy.shared = false
		computed.motion = &copy
	}
	return computed.motion
}

// Animations returns immutable animation definitions shared by computed styles.
func (computed *ComputedStyle) Animations() []CSSAnimation {
	if computed.motion == nil {
		return nil
	}
	return computed.motion.animations
}

func (computed *ComputedStyle) HasMotion() bool {
	if computed.motion == nil {
		return false
	}
	for _, animation := range computed.motion.animations {
		if animation.Name != "" {
			return true
		}
	}
	for _, transition := range computed.motion.transitions {
		if transition.Enabled {
			return true
		}
	}
	return false
}

func motionEqual(a, b *motionStyle) bool {
	return a == b || a != nil && b != nil && a.motionInputs == b.motionInputs
}

func resolveMotion(motion *motionStyle) {
	motion.transitions = resolveTransitions(motion.transition)
	motion.animations = resolveAnimations(motion.animation)
	motion.shared = true
}

// Prepared motion declarations contain only the fields their property sets.
// Merge raw longhands before resolving lists, preserving cascade and inherit.
func applyPreparedMotion(computed *ComputedStyle, property propertyID, inputs *motionInputs) {
	motion := computed.mutableMotion()
	switch {
	case property == propertyTransition:
		motion.transition = inputs.transition
	case property == propertyAnimation:
		motion.animation = inputs.animation
	case property.isTransition():
		i := property - propertyTransitionProperty
		motion.transition[i] = inputs.transition[i]
	case property.isAnimation():
		i := property - propertyAnimationName
		motion.animation[i] = inputs.animation[i]
	}
}

// Both shorthands begin with name/property, duration, timing and delay.
// A single item borrows its fields. Longer shorthands transpose their rows
// into the longhand strings used by the cascade, sharing one backing buffer.
type motionRow [len(animationInitial)]string

var errMotion = errors.New("invalid CSS animation or transition list")

func applyMotionProperty(computed *ComputedStyle, property propertyID, raw string) error {
	animation := property.isAnimation()
	initial, base := transitionInitial[:], propertyTransition
	if animation {
		initial, base = animationInitial[:], propertyAnimation
	}
	index := int(property) - int(base) - 1
	var inline [4]motionRow
	rows := inline[:0]
	count := 0
	none := false
	for entry := range css.Values(raw, css.Commas) {
		if entry == "" || none {
			return errMotion
		}
		name := entry
		if index < 0 {
			row, err := parseMotionEntry(entry, initial, animation)
			if err != nil {
				return err
			}
			name = row[0]
			rows = append(rows, row)
		} else if err := validateMotionField(index, entry, animation); err != nil {
			return err
		}
		if !animation && index <= 0 && strings.EqualFold(name, "none") {
			if count != 0 {
				return errMotion
			}
			none = true
		}
		count++
	}
	if count == 0 {
		return errMotion
	}
	motion := computed.mutableMotion()
	dst := motion.transition[:]
	if animation {
		dst = motion.animation[:]
	}
	if index >= 0 {
		dst[index] = raw
		return nil
	}
	if count == 1 {
		copy(dst, rows[0][:])
		return nil
	}
	size := (count - 1) * len(dst)
	for i := range rows {
		for _, part := range rows[i][:len(dst)] {
			size += len(part)
		}
	}
	var b strings.Builder
	b.Grow(size)
	for i := range dst {
		begin := b.Len()
		for j := range rows {
			if j != 0 {
				b.WriteByte(',')
			}
			b.WriteString(rows[j][i])
		}
		dst[i] = b.String()[begin:]
	}
	return nil
}

func validateMotionField(index int, field string, animation bool) error {
	if !animation && index == 0 {
		return validateTransitionProperty(field)
	}
	return parseAnimationField(index, field, &CSSAnimation{})
}

func parseMotionEntry(entry string, initial []string, animation bool) (motionRow, error) {
	var row motionRow
	copy(row[:], initial)
	var assigned [len(animationInitial)]bool
	for field := range css.Values(entry, css.Whitespace) {
		index := animationName
		if time, valid, err := parseCSSTime(field); valid || err != nil {
			if err != nil || !assigned[animationDuration] && time < 0 {
				return row, errMotion
			}
			index = animationDuration
			if assigned[index] {
				index = animationDelay
			}
		} else if _, ok := ParseTimingFunction(field); ok && (!animation || !assigned[animationTiming]) {
			index = animationTiming
		} else {
			if animation {
				switch strings.ToLower(field) {
				case "infinite":
					index = animationIterations
				case "normal", "reverse", "alternate", "alternate-reverse":
					index = animationDirection
				case "forwards", "backwards", "both", "none":
					index = animationFill
				case "running", "paused":
					index = animationPlay
				default:
					if strings.ContainsAny(field[:1], "+-.0123456789") {
						if n, err := strconv.ParseFloat(field, 64); err == nil && n >= 0 {
							index = animationIterations
						}
					}
				}
				if assigned[index] {
					index = animationName
				}
			}
			if err := validateMotionField(index, field, animation); err != nil {
				return row, err
			}
		}
		if assigned[index] {
			return row, errMotion
		}
		assigned[index] = true
		row[index] = field
	}
	return row, nil
}

// Lists repeat independently when a later longhand changes one column.
func motionList(raw, fallback string, dst []string) []string {
	if raw == "" {
		return append(dst, fallback)
	}
	for value := range css.Values(raw, css.Commas) {
		dst = append(dst, value)
	}
	return dst
}
