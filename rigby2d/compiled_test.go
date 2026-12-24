package rigby2d

import (
	"bytes"
	"slices"
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/sourcejson"
)

func TestPackedExport(t *testing.T) {
	type export struct {
		animation     string
		source, atlas []byte
	}
	cases := []export{
		{"move", sampleBinary, sampleAtlas},
		{"slide", constraintsBinary, nil},
		{"walk", binary42, nil},
	}
	if sourcejson.Enabled {
		cases = append(cases, export{"move", sampleJSON, sampleAtlas}, export{"slide", constraintsJSON, nil})
	}
	for _, tc := range cases {
		packed, err := Preprocess(tc.source, tc.atlas)
		if err != nil || !IsPreprocessed(packed) {
			t.Fatalf("pack %s: %v", tc.animation, err)
		}
		second, err := Preprocess(tc.source, tc.atlas)
		if err != nil || !bytes.Equal(packed, second) {
			t.Fatalf("non-deterministic packing for %q: %v", tc.animation, err)
		}
		if _, err = Load(packed[:len(packed)-1], nil, nil); err == nil {
			t.Fatal("accepted truncated export")
		}
		a, err := Load(tc.source, tc.atlas, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Load(packed, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(a.Skins(), b.Skins()) || !slices.Equal(a.Animations(), b.Animations()) {
			t.Fatal("packed names changed")
		}
		left, right := NewPlayer(a), NewPlayer(b)
		for _, p := range []*Player{left, right} {
			if err = p.SetAnimation(tc.animation, false); err != nil {
				t.Fatal(err)
			}
		}
		for range 24 {
			left.Update(1. / 24)
			right.Update(1. / 24)
			if !slices.Equal(left.world, right.world) || !slices.Equal(left.slots, right.slots) || !slices.Equal(left.deform, right.deform) {
				t.Fatalf("packed %q changed pose at %g", tc.animation, left.AnimationTime())
			}
		}
	}
}

func TestPackedAtlasPages(t *testing.T) {
	atlas := bytes.Replace(sampleAtlas, []byte("Linear, Linear"), []byte("MipMapLinearLinear, Linear"), 1)
	packed, err := Preprocess(sampleBinary, atlas)
	if err != nil {
		t.Fatal(err)
	}
	var pages []Page
	var textures []*graphics.Texture
	r, err := LoadWithTextures(packed, nil, func(page Page) (*graphics.Texture, error) {
		pages = append(pages, page)
		texture := new(graphics.Texture)
		textures = append(textures, texture)
		return texture, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0].Name != "first.png" || pages[0].MinFilter != "MipMapLinearLinear" || !pages[1].PMA || !slices.Equal(r.Textures(), textures) {
		t.Fatal("atlas pages changed", pages)
	}
	count := 0
	NewPlayer(r).VisitGeometry(func(g Geometry) {
		if g.Texture != textures[count] || *g.Page != pages[count] {
			t.Fatal("page assignment changed", g.Slot)
		}
		count++
	})
	if count != 2 {
		t.Fatal("missing geometry")
	}
}
