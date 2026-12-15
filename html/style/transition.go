package style

import (
	"errors"
	"github.com/onix-engine/onix/internal/errutil"
	"strings"
)

var transitionInitial = [...]string{"all", "0s", "ease", "0s"}

func validateTransitionProperty(value string) error {
	for i, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_' || i > 0 && r >= '0' && r <= '9') {
			return errutil.Quoted("invalid transition property ", value)
		}
	}
	if value == "" {
		return errors.New("empty transition property")
	}
	return nil
}

// Resolve each list entry once, then apply it to all matching properties.
// Later entries replace earlier matches, including shorthand matches.
func resolveTransitions(values [4]string) (result [AnimatedPropertyCount]TransformTransition) {
	if values == ([4]string{}) {
		return result
	}
	var lists [4][]string
	var inline [4][4]string
	for i, value := range values {
		lists[i] = motionList(value, transitionInitial[i], inline[i][:0])
	}
	for i, name := range lists[0] {
		name = strings.ToLower(strings.TrimSpace(name))
		properties := AnimatedProperty(name)
		if name == "all" {
			properties = AnimatedTransform | AnimatedOpacity | AnimatedColors
		}
		if properties == 0 {
			continue
		}
		transition := TransformTransition{Enabled: true}
		transition.Duration, _, _ = parseCSSTime(lists[1][i%len(lists[1])])
		transition.Timing, _ = ParseTimingFunction(lists[2][i%len(lists[2])])
		transition.Delay, _, _ = parseCSSTime(lists[3][i%len(lists[3])])
		for index, property := range AnimatedPropertyList {
			if properties&property != 0 {
				result[index] = transition
			}
		}
	}
	return result
}
