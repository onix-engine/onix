package project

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

// Builtin reports whether a slot type has a built-in representation.
func (kind ValueType) Builtin() bool {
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
	return kind.Builtin()
}
