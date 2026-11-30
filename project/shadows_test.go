//go:build !onix_release

package project

import (
	"testing"
)

func TestShadowSourceRejectsInvalidProjectionSettings(t *testing.T) {
	for _, raw := range []string{
		`{"shadows":{"resolution":100}}`, `{"shadows":{"near":0}}`,
		`{"range":1,"shadows":{"near":1}}`, `{"shadows":{"bias":-1}}`,
		`{"shadows":{"unknown":1}}`,
	} {
		value, err := decodeJSON[PointLightSpec]([]byte(raw), "point")
		if err == nil {
			_, err = value.Light()
		}
		if err == nil {
			t.Fatalf("invalid local shadow settings accepted: %s", raw)
		}
	}
	for _, raw := range []string{
		`{"shadows":{"cascades":5}}`, `{"shadows":{"cascades":4,"distance":0}}`,
		`{"shadows":{"splitLambda":1.1}}`, `{"shadows":{"cascadeBlend":0.6}}`,
	} {
		value, err := decodeJSON[DirectionalLightSpec]([]byte(raw), "sun")
		if err == nil {
			err = value.Shadows.Settings().Validate()
		}
		if err == nil {
			t.Fatalf("invalid cascade settings accepted: %s", raw)
		}
	}
}
