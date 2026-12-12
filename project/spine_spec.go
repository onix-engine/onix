package project

import (
	"errors"
	"github.com/onix-engine/onix/internal/errutil"
	"strconv"
	"strings"
)

// SpineSpec groups the three files that form one Spine export.
type SpineSpec struct {
	ID       string `json:"id"`
	Skeleton string `json:"skeleton"`
	Atlas    string `json:"atlas"`
	Texture  string `json:"texture"`
}

func (s SpineSpec) validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return errors.New("spine id is required")
	}
	if strings.TrimSpace(s.Skeleton) == "" || strings.TrimSpace(s.Atlas) == "" || strings.TrimSpace(s.Texture) == "" {
		return errors.New("spine " + strconv.Quote(s.ID) + " requires skeleton, atlas, and texture files")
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
			return errutil.Wrap("spine "+strconv.Quote(s.ID)+" "+file.name+": ", err)
		}
	}
	return nil
}

func (s SpineSpec) Validate() error { return s.validate() }
