// Copyright 2009 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package sha256 computes Onix resource and cache digests. The compression
// functions are from Go 1.27.3's crypto/internal/fips140/sha256.
package sha256

import "encoding/binary"

const (
	Size  = 32
	chunk = 64
	// Bound the time spent in non-preemptible assembly.
	maxAsmSize = chunk * 1024
)

// Digest holds a running SHA-256 computation. Initialize it with New.
type Digest struct {
	h      [8]uint32 // The assembly routines expect the state at offset zero.
	x      [chunk]byte
	length uint64
}

func New() Digest {
	return Digest{h: [8]uint32{
		0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
		0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
	}}
}

func Sum256(data []byte) [Size]byte {
	d := New()
	d.Write(data)
	return d.Sum()
}

// Write adds p to the running digest.
func (d *Digest) Write(p []byte) {
	buffered := int(d.length % chunk)
	d.length += uint64(len(p))
	if buffered != 0 {
		n := copy(d.x[buffered:], p)
		if buffered+n < chunk {
			return
		}
		block(d, d.x[:])
		p = p[n:]
	}
	for len(p) >= chunk {
		n := min(len(p)&^(chunk-1), maxAsmSize)
		block(d, p[:n])
		p = p[n:]
	}
	copy(d.x[:], p)
}

// Sum finalizes a copy so callers can continue writing to the original.
func (d Digest) Sum() [Size]byte {
	buffered := int(d.length % chunk)
	d.x[buffered] = 0x80
	clear(d.x[buffered+1:])
	if buffered >= chunk-8 {
		block(&d, d.x[:])
		clear(d.x[:chunk-8])
	}
	binary.BigEndian.PutUint64(d.x[chunk-8:], d.length<<3)
	block(&d, d.x[:])

	var sum [Size]byte
	for i, word := range d.h {
		binary.BigEndian.PutUint32(sum[4*i:], word)
	}
	return sum
}
