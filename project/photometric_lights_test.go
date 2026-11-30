package project

import (
	"testing"
)

func TestPhotometricSourceValidation(t *testing.T) {
	for _, raw := range []string{
		`{"illuminance":1000}`, `{"unit":"nits"}`, `{"range":0}`, `{"unit":"lux","luxDistance":0}`,
	} {
		light, err := decodeJSON[PointLightSpec]([]byte(raw), "point")
		if err == nil {
			_, err = light.Light()
		}
		if err == nil {
			t.Fatalf("invalid point accepted: %s", raw)
		}
	}
	for _, raw := range []string{`{"shape":"box","unit":"lumen"}`, `{"outerConeAngle":3.141593}`, `{"shape":"pyramid","aspectRatio":0}`} {
		light, err := decodeJSON[SpotLightSpec]([]byte(raw), "spot")
		if err == nil {
			_, err = light.Light()
		}
		if err == nil {
			t.Fatalf("invalid spot accepted: %s", raw)
		}
	}
}
