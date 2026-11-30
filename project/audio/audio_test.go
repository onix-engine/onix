package projectaudio

import (
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/audio/codec"
	"github.com/onix-engine/onix/project"
)

func TestFeatureLoadsAudioLazily(t *testing.T) {
	source := fstest.MapFS{"sound/broken.wav": {Data: []byte("not a wav")}}
	mod := project.ModPlan{ID: "sound", Spec: project.ModSpec{Resources: map[string]project.ModResourceSpec{"broken": {Kind: "audio", Path: "broken.wav"}}}, Resources: []project.ModResourcePlan{{Name: "broken", Kind: "audio", Path: "broken.wav"}}}
	resources, err := project.OpenModResources(source, &mod, Feature[codec.DefaultDecoder]{})
	if err != nil {
		t.Fatalf("load bundle: %v", err)
	}
	defer resources.Dispose()
	if _, err := Clip(resources, "broken"); err == nil {
		t.Fatal("invalid WAV decoded successfully")
	}
}
