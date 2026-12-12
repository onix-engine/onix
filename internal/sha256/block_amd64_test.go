//go:build !purego

package sha256

import "testing"

func TestAMD64Blocks(t *testing.T) {
	data := make([]byte, maxAsmSize+1)
	for i := range data {
		data[i] = byte(i*37 + i/53)
	}
	for _, n := range []int{chunk, 2 * chunk, 3 * chunk, maxAsmSize} {
		p := data[1 : n+1]
		want := New()
		blockGeneric(&want, p)
		if useSHA {
			d := New()
			blockSHANI(&d, p)
			if d != want {
				t.Fatalf("SHA-NI mismatch for %d bytes", n)
			}
		}
		if useAVX2 {
			d := New()
			blockAVX2(&d, p)
			if d != want {
				t.Fatalf("AVX2 mismatch for %d bytes", n)
			}
		}
	}
}
