// Package xxh64 implements seed-zero XXH64 for in-memory cache keys.
package xxh64

import (
	"encoding/binary"
	"math"
	"math/bits"
)

const (
	prime1 uint64 = 11400714785074694791
	prime2 uint64 = 14029467366897019727
	prime3 uint64 = 1609587929392839161
	prime4 uint64 = 9650029242287828579
	prime5 uint64 = 2870177450012600261
)

func round(acc, word uint64) uint64 {
	return bits.RotateLeft64(acc+word*prime2, 31) * prime1
}

type lanes [4]uint64

func initial() lanes {
	first := prime1
	return lanes{first + prime2, prime2, 0, -first}
}

func (v *lanes) stripe(a, b, c, d uint64) {
	v[0] = round(v[0], a)
	v[1] = round(v[1], b)
	v[2] = round(v[2], c)
	v[3] = round(v[3], d)
}

func (v *lanes) merge() uint64 {
	h := bits.RotateLeft64(v[0], 1) + bits.RotateLeft64(v[1], 7) +
		bits.RotateLeft64(v[2], 12) + bits.RotateLeft64(v[3], 18)
	for _, lane := range v {
		h = (h^round(0, lane))*prime1 + prime4
	}
	return h
}

func tailWord(h, word uint64) uint64 {
	return bits.RotateLeft64(h^round(0, word), 27)*prime1 + prime4
}

func avalanche(h uint64) uint64 {
	h = (h ^ (h >> 33)) * prime2
	h = (h ^ (h >> 29)) * prime3
	return h ^ (h >> 32)
}

// Sum hashes the bytes of data.
func Sum[T ~string | ~[]byte](data T) uint64 {
	length := len(data)
	h := prime5
	if len(data) >= 32 {
		v := initial()
		for len(data) >= 32 {
			block := []byte(data[:32])
			v.stripe(binary.LittleEndian.Uint64(block), binary.LittleEndian.Uint64(block[8:]),
				binary.LittleEndian.Uint64(block[16:]), binary.LittleEndian.Uint64(block[24:]))
			data = data[32:]
		}
		h = v.merge()
	}
	h += uint64(length)
	for len(data) >= 8 {
		h = tailWord(h, binary.LittleEndian.Uint64([]byte(data[:8])))
		data = data[8:]
	}
	if len(data) >= 4 {
		h ^= uint64(binary.LittleEndian.Uint32([]byte(data[:4]))) * prime1
		h = bits.RotateLeft64(h, 23)*prime2 + prime3
		data = data[4:]
	}
	for i := 0; i < len(data); i++ {
		h ^= uint64(data[i]) * prime5
		h = bits.RotateLeft64(h, 11) * prime1
	}
	return avalanche(h)
}

// Words hashes the little-endian encoding of words without a byte buffer.
func Words(words ...uint64) uint64 {
	length := uint64(len(words)) * 8
	h := prime5
	if len(words) >= 4 {
		v := initial()
		for len(words) >= 4 {
			v.stripe(words[0], words[1], words[2], words[3])
			words = words[4:]
		}
		h = v.merge()
	}
	h += length
	for _, word := range words {
		h = tailWord(h, word)
	}
	return avalanche(h)
}

// Float64 and Float32 encode both signs of zero identically for Go value keys.
func Float64(v float64) uint64 {
	if v == 0 {
		return 0
	}
	return math.Float64bits(v)
}

func Float32(v float32) uint32 {
	if v == 0 {
		return 0
	}
	return math.Float32bits(v)
}

func Bool(v bool) uint64 {
	if v {
		return 1
	}
	return 0
}
