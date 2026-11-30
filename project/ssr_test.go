//go:build !onix_release

package project

import (
	"testing"

	"github.com/onix-engine/onix/internal/typedbin"
)

func TestSsrBinarySettings(t *testing.T) {
	spec, err := decodeJSON[Camera3DSpec]([]byte(`{"ssr":{"maxDistance":24,"steps":128}}`), "camera")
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
	if !camera.SSR.Enabled || camera.SSR.MaxDistance != 24 || camera.SSR.Steps != 128 || camera.SSR.Thickness != .1 || camera.SSR.MaxRoughness != .6 {
		t.Fatalf("SSR settings or defaults were lost: %+v", camera.SSR)
	}

}

func TestSSRSourceValidation(t *testing.T) {
	for _, raw := range []string{
		`{"ssr":{"maxDistance":0}}`, `{"ssr":{"thickness":0}}`,
		`{"ssr":{"thickness":50}}`, `{"ssr":{"steps":48}}`,
		`{"ssr":{"maxRoughness":0.045}}`, `{"ssr":{"strength":2}}`,
		`{"ssr":{"edgeFade":0}}`, `{"ssr":{"unknown":1}}`,
	} {
		value, err := decodeJSON[Camera3DSpec]([]byte(raw), "camera")
		if err == nil {
			_, err = value.renderSettings()
		}
		if err == nil {
			t.Fatalf("invalid SSR settings accepted: %s", raw)
		}
	}
}
