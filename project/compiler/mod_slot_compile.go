package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"

	"github.com/onix-engine/onix/internal/strictjson"
	"github.com/onix-engine/onix/project"
)

func compileSlotValue(kind project.ValueType, data []byte, types map[project.ValueType]project.ValueSchema, depth int) (project.SlotValue, error) {
	result := project.SlotValue{Type: kind}
	if depth > 32 {
		return result, fmt.Errorf("cyclic or excessively nested value type %q", kind)
	}
	if kind == project.VisualValue {
		if len(data) != 0 && !bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			return result, fmt.Errorf("visual outputs are runtime handles; initial value must be null")
		}
		return result, nil
	}
	if kind.Builtin() {
		if len(data) == 0 {
			return result, nil
		}
		var err error
		switch kind {
		case project.StringValue, project.ColorValue:
			err = strictjson.Decode(data, &result.String)
			if err == nil && kind == project.ColorValue {
				color, colorErr := project.ParseColor(result.String, 1)
				err = colorErr
				result.Vector = [4]float32{color.R, color.G, color.B, color.A}
			}
		case project.BoolValue:
			err = strictjson.Decode(data, &result.Bool)
		case project.NumberValue:
			err = strictjson.Decode(data, &result.Number)
			if math.IsNaN(result.Number) || math.IsInf(result.Number, 0) {
				err = fmt.Errorf("number must be finite")
			}
		case project.IntValue:
			err = strictjson.Decode(data, &result.Integer)
		case project.Vec2Value, project.Vec3Value:
			var values []float32
			err = strictjson.Decode(data, &values)
			count := 2
			if kind == project.Vec3Value {
				count = 3
			}
			if err == nil && (len(values) != count || !finiteModValues(values)) {
				err = fmt.Errorf("expected %d finite numbers", count)
			}
			copy(result.Vector[:], values)
		}
		if err != nil {
			return result, fmt.Errorf("expected %s: %w", kind, err)
		}
		return result, nil
	}
	schema, exists := types[kind]
	if !exists {
		return result, fmt.Errorf("unknown value type %q", kind)
	}
	var fields map[string]json.RawMessage
	if len(data) != 0 {
		if err := strictjson.Decode(data, &fields); err != nil {
			return result, fmt.Errorf("expected %s object: %w", kind, err)
		}
		for name := range fields {
			if _, exists := schema.Fields[name]; !exists {
				return result, fmt.Errorf("%s.%s: unknown field", kind, name)
			}
		}
	}
	for _, name := range sortedModKeys(schema.Fields) {
		if !validModName(name) {
			return result, fmt.Errorf("%s.%s: invalid field name", kind, name)
		}
		fieldType := schema.Fields[name]
		if fieldType == project.VisualValue {
			return result, fmt.Errorf("%s.%s: visual handles must be declared as top-level slots", kind, name)
		}
		if fieldType == "" {
			return result, fmt.Errorf("%s.%s: field type is required", kind, name)
		}
		field, err := compileSlotValue(fieldType, fields[name], types, depth+1)
		if err != nil {
			return result, fmt.Errorf("%s.%s: %w", kind, name, err)
		}
		result.Fields = append(result.Fields, project.SlotFieldValue{Name: name, Value: field})
	}
	return result, nil
}
