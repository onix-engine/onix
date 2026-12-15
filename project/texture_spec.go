package project

import (
	"errors"
	"github.com/onix-engine/onix/internal/errutil"
	"strings"
)

type TextureSpec struct {
	Slice  *NineSlice `json:"slice,omitempty"`
	Image  string     `json:"image,omitempty"`
	Atlas  string     `json:"atlas,omitempty"`
	Frame  string     `json:"frame,omitempty"`
	Color  string     `json:"color,omitempty"`
	Mipmap bool       `json:"mipmap,omitempty"`
}

func (s *TextureSpec) validate(allowSlice bool) error {
	if s == nil {
		return nil
	}
	image := strings.TrimSpace(s.Image) != ""
	atlas := strings.TrimSpace(s.Atlas) != ""
	color := strings.TrimSpace(s.Color) != ""
	if countTrue(image, atlas, color) != 1 {
		return errors.New("requires exactly one of image, atlas, or color")
	}
	if image {
		normalized, err := NormalizeLocalResourcePath(s.Image)
		if err != nil {
			return errutil.Wrap("image: ", err)
		}
		s.Image = normalized
	}
	if atlas {
		normalized, err := NormalizeLocalResourcePath(s.Atlas)
		if err != nil {
			return errutil.Wrap("atlas: ", err)
		}
		s.Atlas = normalized
	}
	if atlas && strings.TrimSpace(s.Frame) == "" {
		return errors.New("atlas texture requires frame")
	}
	if !atlas && strings.TrimSpace(s.Frame) != "" {
		return errors.New("non-atlas texture cannot define frame")
	}
	if s.Slice != nil {
		if !allowSlice {
			return errors.New("particle texture cannot define slice")
		}
		if color {
			return errors.New("color texture cannot define slice")
		}
	}
	return nil
}

type NineSlice struct {
	Left   int `json:"left"`
	Right  int `json:"right"`
	Top    int `json:"top"`
	Bottom int `json:"bottom"`
}

func (s NineSlice) Validate(width, height int) error {
	if width <= 0 || height <= 0 {
		return errors.New("nine-slice texture dimensions must be positive")
	}
	if s.Left < 0 || s.Right < 0 || s.Top < 0 || s.Bottom < 0 {
		return errors.New("nine-slice insets cannot be negative")
	}
	if s.Left+s.Right >= width {
		return errors.New("nine-slice horizontal insets must leave a stretchable center")
	}
	if s.Top+s.Bottom >= height {
		return errors.New("nine-slice vertical insets must leave a stretchable center")
	}
	return nil
}
