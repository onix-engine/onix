package project

import (
	"math"

	"github.com/onix-engine/onix/graphics"
)

// ParseColor shares the engine's authored CSS color parser with module loaders.
func ParseColor(value string, alpha float32) (graphics.ColorRGBA, error) {
	return parseColorValue(value, alpha)
}

// Clone copies the slot value and its nested fields.
func (value SlotValue) Clone() SlotValue {
	if len(value.Fields) == 0 {
		return value
	}
	result := value
	result.Fields = make([]SlotFieldValue, len(value.Fields))
	for index, field := range value.Fields {
		result.Fields[index] = SlotFieldValue{Name: field.Name, Value: field.Value.Clone()}
	}
	return result
}

func finiteModValues(values []float32) bool {
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	return true
}

func effectiveModSpace(space CoordinateSpace) CoordinateSpace {
	if space == "" {
		return CoordinateSpaceUI
	}
	return space
}
