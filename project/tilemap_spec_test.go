package project

import (
	"slices"
	"testing"

	"github.com/onix-engine/onix/internal/typedbin"
)

func TestTilemapValidateTilesetPath(t *testing.T) {
	var spec TilemapSpec
	if err := spec.Validate(); err != nil {
		t.Fatal(err)
	}
	spec.Tileset = "/tiles.png"
	if err := spec.Validate(); err == nil {
		t.Fatal("absolute tileset path accepted")
	}
}

func TestTilemapNormalizeDoesNotOverflowDimensions(t *testing.T) {
	spec := TilemapSpec{Width: int(^uint(0) >> 1), Height: 2, Tiles: []int{1}}
	spec.Normalize()
	if !slices.Equal(spec.Tiles, []int{1}) {
		t.Fatalf("overflowing tilemap was modified: %v", spec.Tiles)
	}
}

func TestTilemapTilesSurviveTypedBinaryPreprocessing(t *testing.T) {
	want := slices.Repeat([]int{3}, 64)
	spec := TilemapSpec{ID: "map", Width: 8, Height: 8, Tiles: want}
	spec.Normalize()
	encoded, err := typedbin.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := typedbin.Unmarshal[TilemapSpec](encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(decoded.Tiles, want) {
		t.Fatalf("typed binary tilemap = %v, want %v", decoded.Tiles, want)
	}
}
