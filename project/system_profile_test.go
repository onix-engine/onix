package project

import (
	"testing"
)

func TestEngineConfigValidate(t *testing.T) {
	if err := (EngineConfig{Features: []RuntimeFeatureID{FeatureRender2D, FeatureUIWidgets, FeatureInput2D}}).Validate(); err != nil {
		t.Fatalf("validate supported features: %v", err)
	}
	if err := (EngineConfig{Features: []RuntimeFeatureID{FeatureRender2D, FeatureInput2D, FeatureUIHTML}}).Validate(); err != nil {
		t.Fatalf("validate HTML feature: %v", err)
	}
	if err := (EngineConfig{Features: []RuntimeFeatureID{FeaturePhysics3D}}).Validate(); err != nil {
		t.Fatalf("validate 3D physics feature: %v", err)
	}
	if err := (EngineConfig{Features: []RuntimeFeatureID{FeatureWebView}}).Validate(); err != nil {
		t.Fatalf("validate WebView feature: %v", err)
	}
	for _, features := range [][]RuntimeFeatureID{{"unknown"}, {FeatureRender2D, FeatureRender2D}, {FeatureParticles2D}, {FeatureRender2D, FeatureUIHTML}} {
		if err := (EngineConfig{Features: features}).Validate(); err == nil {
			t.Fatalf("invalid features %v were accepted", features)
		}
	}
}

func TestEngineConfigImageDecoders(t *testing.T) {
	for _, decoders := range [][]ImageDecoderID{{ImageDecoderJPEG, ImageDecoderPNG}, {"bmp"}, {ImageDecoderPNG, ImageDecoderPNG}} {
		err := (EngineConfig{ImageDecoders: decoders}).Validate()
		if len(decoders) == 2 && decoders[0] == ImageDecoderJPEG && err != nil {
			t.Fatalf("valid image decoders rejected: %v", err)
		}
		if len(decoders) != 2 || decoders[0] != ImageDecoderJPEG {
			if err == nil {
				t.Fatalf("invalid image decoders %v were accepted", decoders)
			}
		}
	}
}

func TestEngineResourceFamilies(t *testing.T) {
	if err := (EngineConfig{Resources: []ResourceID{ResourceFont, ResourceAudio, ResourceVideo, ResourceHTML}}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, resource := range []ResourceID{"fonts", "videos", "images", "particles", "tilemaps", "models", "rigby2d", "shaders"} {
		if err := (EngineConfig{Resources: []ResourceID{resource}}).Validate(); err == nil {
			t.Errorf("accepted removed resource %q", resource)
		}
	}
}
