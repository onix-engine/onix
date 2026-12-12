package font

import (
	"github.com/onix-engine/onix/internal/errutil"
	"os"
)

func Load(path string) (*Face, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errutil.Wrap("read font: ", err)
	}
	face, err := Parse(data)
	if err != nil {
		return nil, errutil.Wrap("parse font: ", err)
	}
	face.attachBacking(&fontBacking{data: data})
	return face, nil
}
