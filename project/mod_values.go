package project

import "math"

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

func isModValueType(kind ValueType) bool {
	switch kind {
	case StringValue, BoolValue, NumberValue, IntValue, ColorValue, Vec2Value, Vec3Value, VisualValue:
		return true
	}
	return false
}

// Reserved reports whether the engine owns the value or protocol name.
func (kind ValueType) Reserved() bool {
	switch kind {
	case "SceneSwitchRequest", "SceneSwitchResult", "SceneStartup", "TextRenderRequest", "TextRenderResult", "Collision2D", "Collision3D":
		return true
	}
	return isModValueType(kind)
}
