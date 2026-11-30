//go:build !onix_release

package project

import (
	"testing"

	"github.com/onix-engine/onix/internal/typedbin"
)

func TestSsaoBinarySettings(t *testing.T) {
	spec, err := decodeJSON[Camera3DSpec]([]byte(`{"ssao":{"radius":0.8,"samples":32}}`), "camera")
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
	if !camera.SSAO.Enabled || camera.SSAO.Radius != .8 || camera.SSAO.Samples != 32 || camera.SSAO.Bias != .025 || camera.SSAO.ResolutionScale != .5 {
		t.Fatalf("SSAO settings or defaults were lost: %+v", camera.SSAO)
	}

}

func TestSSAOSourceValidation(t *testing.T) {
	for _, raw := range []string{
		`{"ssao":{"radius":0}}`, `{"ssao":{"bias":-1}}`,
		`{"ssao":{"bias":0.5}}`, `{"ssao":{"samples":12}}`,
		`{"ssao":{"resolutionScale":0.1}}`, `{"ssao":{"strength":5}}`,
		`{"ssao":{"unknown":1}}`,
	} {
		value, err := decodeJSON[Camera3DSpec]([]byte(raw), "camera")
		if err == nil {
			_, err = value.renderSettings()
		}
		if err == nil {
			t.Fatalf("invalid SSAO settings accepted: %s", raw)
		}
	}
}
