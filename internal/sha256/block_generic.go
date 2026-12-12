//go:build purego || (!amd64 && !arm64)

package sha256

func block(dig *Digest, p []byte) {
	blockGeneric(dig, p)
}
