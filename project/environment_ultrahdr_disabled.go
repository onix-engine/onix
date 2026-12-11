//go:build onix_release && onix_no_ultra_hdr

package project

import (
	"errors"

	"github.com/onix-engine/onix/graphics"
)

func importUltraHDREnvironment([]byte, int, int) (graphics.EnvironmentImages, error) {
	return graphics.EnvironmentImages{}, errors.New("Ultra HDR environment support is disabled in this build")
}
