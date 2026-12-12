package sha256

import (
	standard "crypto/sha256"
	"testing"
)

func TestDigest(t *testing.T) {
	data := make([]byte, 2*maxAsmSize+129)
	for i := range data {
		data[i] = byte(i*31 + i/127)
	}
	for _, n := range []int{0, 1, 55, 56, 57, 63, 64, 65, 119, 120, 127, 128, 129,
		maxAsmSize - 1, maxAsmSize, maxAsmSize + 1, len(data)} {
		input := data[:n]
		want := standard.Sum256(input)
		if got := Sum256(input); got != want {
			t.Fatalf("Sum256(%d bytes) = %x, want %x", n, got, want)
		}
		for _, stride := range []int{1, 17, 64, 129, maxAsmSize} {
			d := New()
			for pos := 0; pos < n; pos += stride {
				d.Write(input[pos:min(pos+stride, n)])
			}
			d.Write(nil)
			if d.Sum() != want || d.Sum() != want {
				t.Fatalf("digest mismatch at length %d, stride %d", n, stride)
			}
			d.Write([]byte{42})
			if d.Sum() != standard.Sum256(append(input[:n:n], 42)) {
				t.Fatalf("continued digest mismatch at length %d, stride %d", n, stride)
			}
		}
	}
}

func TestDigestAllocations(t *testing.T) {
	data := make([]byte, 1025)
	if allocs := testing.AllocsPerRun(100, func() {
		d := New()
		d.Write(data[:17])
		d.Write(data[17:])
		if d.Sum() != Sum256(data) {
			t.Fatal("streaming digest mismatch")
		}
	}); allocs != 0 {
		t.Fatalf("digest allocated %v times", allocs)
	}
}
