//go:build !purego

package sha256

import "golang.org/x/sys/cpu"

// x/sys/cpu checks OS support for AVX but does not expose the SHA feature bit.
func hasSHA() bool

var (
	useSHA  = cpu.X86.HasAVX && cpu.X86.HasSSSE3 && cpu.X86.HasSSE41 && hasSHA()
	useAVX2 = cpu.X86.HasAVX && cpu.X86.HasAVX2 && cpu.X86.HasBMI2
)

//go:noescape
func blockSHANI(dig *Digest, p []byte)

//go:noescape
func blockAVX2(dig *Digest, p []byte)

func block(dig *Digest, p []byte) {
	switch {
	case useSHA:
		blockSHANI(dig, p)
	case useAVX2:
		blockAVX2(dig, p)
	default:
		blockGeneric(dig, p)
	}
}
