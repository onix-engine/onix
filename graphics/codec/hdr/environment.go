package hdr

import "github.com/onix-engine/onix/graphics"

// ImportEnvironment retains the original background and filters lighting.
func ImportEnvironment(data []byte, width, samples int) (graphics.EnvironmentImages, error) {
	panorama, err := Decode(data)
	if err != nil {
		return graphics.EnvironmentImages{}, err
	}
	return graphics.BakePanoramaEnvironment(panorama, width, samples)
}
