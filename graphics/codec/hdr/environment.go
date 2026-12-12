package hdr

import (
	"errors"

	"github.com/onix-engine/onix/graphics"
)

// ImportEnvironment retains the original background and filters lighting.
func ImportEnvironment(data []byte, width, samples int) (graphics.EnvironmentImages, error) {
	panorama, err := Decode(data)
	if err != nil {
		return graphics.EnvironmentImages{}, err
	}
	if panorama.width != panorama.height*2 {
		return graphics.EnvironmentImages{}, errors.New("hdr: environment panorama must have a 2:1 aspect ratio")
	}
	return graphics.BakePanoramaEnvironment(panorama, width, samples)
}
