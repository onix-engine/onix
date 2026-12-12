package project

import (
	"github.com/onix-engine/onix/internal/errutil"
	"strconv"
)

type TilemapSpec struct {
	ID         string `json:"id"`
	Tileset    string `json:"tileset,omitempty"`
	Tiles      []int  `json:"tiles"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	TileWidth  int    `json:"tileWidth"`
	TileHeight int    `json:"tileHeight"`
}

func (s TilemapSpec) validate() error {
	if s.Tileset == "" {
		return nil
	}
	if _, err := NormalizeResourcePath(s.Tileset); err != nil {
		return errutil.Wrap("tilemap "+strconv.Quote(s.ID)+" tileset: ", err)
	}
	return nil
}

func (s TilemapSpec) Validate() error {
	return s.validate()
}

func (s *TilemapSpec) Normalize() {
	if s.Width <= 0 {
		s.Width = 16
	}
	if s.Height <= 0 {
		s.Height = 16
	}
	if s.TileWidth <= 0 {
		s.TileWidth = 32
	}
	if s.TileHeight <= 0 {
		s.TileHeight = 32
	}
	cellCount, ok := tilemapCellCount(s.Width, s.Height)
	if !ok {
		return
	}
	if len(s.Tiles) < cellCount {
		s.Tiles = append(s.Tiles, make([]int, cellCount-len(s.Tiles))...)
	} else if len(s.Tiles) > cellCount {
		s.Tiles = s.Tiles[:cellCount]
	}
}

func tilemapCellCount(width, height int) (int, bool) {
	if width <= 0 || height <= 0 {
		return 0, false
	}
	maxInt := int(^uint(0) >> 1)
	if width > maxInt/height {
		return 0, false
	}
	return width * height, true
}
