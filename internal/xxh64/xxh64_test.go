package xxh64

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestReferenceVectors(t *testing.T) {
	// Reference XXH64(bytes(0..n-1), n, 0) across the stripe and tail boundaries.
	vectors := []struct {
		length int
		want   uint64
	}{
		{0, 0xef46db3751d8e999}, {1, 0xe934a84adb052768}, {3, 0xe5c7bb4533bc65dd},
		{4, 0xffced8604453cc1e}, {7, 0x14cc643f630c72d2}, {8, 0x884a173614b81b8d},
		{15, 0xa948f5f0f6abac2d}, {16, 0x44b6ef2fb84169f7}, {24, 0xdd14a0292632be9b},
		{31, 0xc346d2b59b4d8ee1}, {32, 0xcbf59c5116ff32b4}, {33, 0xc535d1acafb8ead},
		{63, 0xe26aa9e2a95f8e4f}, {64, 0xf7c67301db6713f0}, {65, 0xc31eb63b2ae4465b},
		{128, 0x7a7fe14647b9ab92}, {255, 0xf7d97507caad693},
	}
	var data [256]byte
	for i := range data {
		data[i] = byte(i)
	}
	for _, v := range vectors {
		if got := Sum(data[:v.length]); got != v.want {
			t.Errorf("Sum(bytes) length %d = %016x, want %016x", v.length, got, v.want)
		}
		if got := Sum(string(data[:v.length])); got != v.want {
			t.Errorf("Sum(string) length %d = %016x, want %016x", v.length, got, v.want)
		}
	}
	var words [len(data) / 8]uint64
	for i := range words {
		words[i] = binary.LittleEndian.Uint64(data[i*8:])
	}
	for n := 0; n <= len(words); n++ {
		if got, want := Words(words[:n]...), Sum(data[:n*8]); got != want {
			t.Errorf("Words length %d = %016x, want %016x", n, got, want)
		}
	}
}

func TestSignedZero(t *testing.T) {
	negative := math.Copysign(0, -1)
	if Float32(float32(negative)) != Float32(0) || Float64(negative) != Float64(0) {
		t.Fatal("equal float keys must hash identically")
	}
}
