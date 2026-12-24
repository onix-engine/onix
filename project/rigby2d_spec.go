package project

import (
	"errors"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/internal/errutil"
)

// Rigby2DSpec groups the three files that form one Rigby2D export.
type Rigby2DSpec struct {
	ID       string `json:"id"`
	Skeleton string `json:"skeleton"`
	Atlas    string `json:"atlas"`
	Texture  string `json:"texture"`
}

func (s Rigby2DSpec) Validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return errors.New("rigby2d id is required")
	}
	if strings.TrimSpace(s.Skeleton) == "" || strings.TrimSpace(s.Atlas) == "" || strings.TrimSpace(s.Texture) == "" {
		return errors.New("rigby2d " + strconv.Quote(s.ID) + " requires skeleton, atlas, and texture files")
	}
	for _, file := range [...]struct {
		name string
		path string
	}{
		{name: "skeleton", path: s.Skeleton},
		{name: "atlas", path: s.Atlas},
		{name: "texture", path: s.Texture},
	} {
		if _, err := NormalizeResourcePath(file.path); err != nil {
			return errutil.Wrap("rigby2d "+strconv.Quote(s.ID)+" "+file.name+": ", err)
		}
	}
	return nil
}
