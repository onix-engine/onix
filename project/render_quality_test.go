//go:build !onix_release

package project

import (
	"testing"

	"github.com/onix-engine/onix/internal/typedbin"
	"github.com/onix-engine/onix/scene/render3d"
)

func TestRenderQualityBinarySettings(t *testing.T) {
	spec, err := decodeJSON[Camera3DSpec]([]byte(`{"quality":"medium","fxaa":true}`), "camera")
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
	if camera.Quality != render3d.QualityMedium || !camera.FXAA {
		t.Fatal("camera quality/FXAA lost during spawn", camera)
	}

}
