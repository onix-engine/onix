//go:build !onix_release

package project

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/typedbin"
	"github.com/onix-engine/onix/scene/render3d"
)

func fresnelGLTF() string {
	return fmt.Sprintf(`{"asset":{"version":"2.0"},"extensionsRequired":["KHR_materials_ior","KHR_materials_emissive_strength"],
"buffers":[{"uri":"data:application/octet-stream;base64,%s","byteLength":36}],
"bufferViews":[{"buffer":0,"byteLength":36}],"accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"}],
"materials":[{"emissiveFactor":[0.25,0.5,1],"extensions":{"KHR_materials_ior":{"ior":2.42},"KHR_materials_emissive_strength":{"emissiveStrength":64}}}],
"meshes":[{"primitives":[{"attributes":{"POSITION":0},"material":0}]}]}`, base64.StdEncoding.EncodeToString(testTriangleBuffer()))
}

func TestModelFresnelImportOverridesAndPreprocessing(t *testing.T) {
	for _, override := range []string{``, `,"ior":0,"emissiveStrength":0`, `,"ior":1.33,"emissiveStrength":8`} {
		for _, binary := range []bool{false, true} {
			source := fstest.MapFS{"model.gltf": {Data: []byte(fresnelGLTF())}}
			spec, err := decodeJSON[ModelSpec]([]byte(fmt.Sprintf(`{"id":"surface","path":"model.gltf","material":{"metallic":0%s}}`, override)), "model")
			if err != nil {
				t.Fatal(err)
			}
			if binary {
				files, err := preprocessModelResources(source, ".", []ModelSpec{spec}, nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, file := range files {
					source[file.Path] = &fstest.MapFile{Data: file.Data}
				}
			}
			resources := newResources()
			resources.source, resources.baseDir = source, "."
			bundle, err := resources.ModContent(ModComponents{Model: &spec})
			if err != nil {
				t.Fatal(err)
			}
			material, ok := bundle.Value[render3d.Material[graphics.StandardMaterial]]()
			if !ok || material.Material == nil {
				t.Fatal("missing material")
			}
			ior, strength := float32(2.42), float32(64)
			if override == `,"ior":0,"emissiveStrength":0` {
				ior, strength = 0, 0
			}
			if override == `,"ior":1.33,"emissiveStrength":8` {
				ior, strength = 1.33, 8
			}
			if m := material.Material; m.IOR != ior || m.EmissiveStrength != strength || m.Emissive != (graphics.ColorRGBA{R: .25, G: .5, B: 1, A: 1}) {
				t.Fatalf("binary=%t override=%s material=%+v", binary, override, m)
			}
			if err := resources.Dispose(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestModelMaterialExplicitZerosSurviveSaveAndBinary(t *testing.T) {
	for _, source := range []string{`{}`, `{"ior":0,"emissiveStrength":0,"metallic":0,"roughness":0}`, `{"ior":2.42,"emissiveStrength":64}`} {
		var spec ModelMaterialSpec
		if err := json.Unmarshal([]byte(source), &spec); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		var saved ModelMaterialSpec
		if err := json.Unmarshal(encoded, &saved); err != nil {
			t.Fatal(err)
		}
		binary, err := typedbin.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		compiled, err := typedbin.Unmarshal[ModelMaterialSpec](binary)
		if err != nil || saved != spec || compiled != spec {
			t.Fatalf("material override changed after save/preprocess: %s saved=%+v binary=%+v err=%v", source, saved, compiled, err)
		}
	}
}

func TestGLTFFresnelDefaultsAndBoundaryValues(t *testing.T) {
	for _, test := range []struct {
		source        string
		ior, strength float32
	}{
		{`{"extensions":{"KHR_materials_ior":{},"KHR_materials_emissive_strength":{}}}`, 1.5, 1},
		{`{"extensions":{"KHR_materials_ior":{"ior":0},"KHR_materials_emissive_strength":{"emissiveStrength":0}}}`, 0, 0},
		{`{"extensions":{"KHR_materials_ior":{"ior":1},"KHR_materials_emissive_strength":{"emissiveStrength":1e30}}}`, 1, 1e30},
	} {
		var input gltfMaterial
		if err := json.Unmarshal([]byte(test.source), &input); err != nil {
			t.Fatal(err)
		}
		var output compiledModelMaterial
		if err := (&gltfImporter{}).appendMaterialSurface(&output, input); err != nil {
			t.Fatal(err)
		}
		if output.Surface.IOR != test.ior || output.Surface.EmissiveStrength != test.strength {
			t.Fatal(output.Surface)
		}
	}
}
