//go:build !onix_release || !onix_no_ultra_hdr

package project

import (
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/graphics/codec/ultrahdr"
)

func importUltraHDREnvironment(data []byte, width, samples int) (graphics.EnvironmentImages, error) {
	return ultrahdr.ImportEnvironment(data, width, samples)
}
