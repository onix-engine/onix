//go:build !onix_release

package project

import (
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/typedbin"
	"github.com/onix-engine/onix/scene/render3d"
)

func TestFogBinarySettings(t *testing.T) {
	spec, err := decodeJSON[Camera3DSpec]([]byte(`{"toneMapping":"aces","fog":{"mode":"exp2","density":0.04}}`), "camera")
	if err != nil {
		t.Fatal(err)
	}
	data, err := typedbin.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	spec, err = typedbin.Unmarshal[Camera3DSpec](data)
	if err != nil {
		t.Fatal(err)
	}
	camera, err := spec.renderSettings()
	if err != nil {
		t.Fatal(err)
	}
	if camera.ToneMapping != graphics.ToneMappingACES || !camera.Fog.Enabled || camera.Fog.Mode != render3d.FogExp2 || camera.Fog.Density != .04 || camera.Fog.Brightness != 800 || camera.Fog.Start != 20 {
		t.Fatal("fog/curve defaults lost", camera)
	}

}

func TestFogAndToneSourceValidation(t *testing.T) {
	for _, raw := range []string{`{"toneMapping":"unknown"}`, `{"fog":{"mode":"height"}}`, `{"fog":{"start":-1}}`, `{"fog":{"end":0}}`, `{"fog":{"density":-1}}`, `{"fog":{"brightness":-1}}`, `{"fog":{"color":"invalid"}}`, `{"fog":{"unknown":1}}`} {
		value, err := decodeJSON[Camera3DSpec]([]byte(raw), "camera")
		if err == nil {
			_, err = value.renderSettings()
		}
		if err == nil {
			t.Fatal("invalid fog/curve source accepted", raw)
		}
	}
}
