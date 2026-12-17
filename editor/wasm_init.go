package editor

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
)

// Go's linker emits many small initializers, each with an absolute address.
// For large release modules, store their bytes in a single passive segment.
// A start function scatters those bytes into the fresh, zeroed memory before
// the host observes the instance. No Go indices or memory limits change.
type wasmInitLayout struct {
	types, functions, code wasmVector
	startAt                int64
	imports                uint32
}

type wasmVector struct {
	offset, body, end int64
	count             uint32
}

func readWASMVector(source io.ReaderAt, offset, body, end int64) wasmVector {
	var buf [5]byte
	n, _ := source.ReadAt(buf[:min(5, end-body)], body)
	p := wasmBytes(buf[:n])
	count, ok := p.u32()
	if !ok || count == math.MaxUint32 {
		return wasmVector{}
	}
	return wasmVector{offset, body + int64(n-len(p)), end, count}
}

// The index consists of (literal byte count, zero byte count) pairs. Put it
// just beyond the last initializer and clear it before the start function exits.
func (layout wasmInitLayout) pack(source io.ReaderAt, size, offset, end int64, memory uint64, runs []wasmDataRun) io.Reader {
	if layout.types.offset == 0 || layout.functions.offset < layout.types.end ||
		layout.startAt < layout.functions.end || layout.code.offset < layout.startAt ||
		layout.code.end > offset || layout.functions.count != layout.code.count ||
		layout.functions.count > math.MaxUint32-layout.imports || memory > math.MaxInt32 ||
		len(runs) == 0 || end-offset < 256<<10 {
		return nil
	}
	last := runs[len(runs)-1]
	scratch := int(last.offset) + len(last.data)
	limit := min(int(memory)-scratch, int(end-offset))
	if limit <= 0 {
		return nil
	}
	index := make([]byte, 0, min(limit, 2*len(runs)))
	literals := make([]byte, 0, int(end-offset))
	position, pending := 0, 0
	flush := func(gap int) {
		for pending > 255 {
			index = append(index, 255, 0)
			pending -= 255
		}
		for gap > 255 {
			index = append(index, byte(pending), 255)
			pending = 0
			gap -= 255
		}
		if pending+gap > 0 {
			index = append(index, byte(pending), byte(gap))
		}
		pending = 0
	}
	var zeros [16]byte
	for _, run := range runs {
		gap := int(run.offset) - position
		if gap < len(zeros) {
			literals = append(literals, zeros[:gap]...)
			pending += gap
		} else {
			flush(gap)
		}
		position = int(run.offset) + len(run.data)
		for data := run.data; len(data) > 0; {
			n := bytes.Index(data, zeros[:])
			if n < 0 {
				n = len(data)
			}
			literals = append(literals, data[:n]...)
			pending += n
			data = data[n:]
			if len(data) > 0 {
				k := len(zeros)
				for k < len(data) && data[k] == 0 {
					k++
				}
				flush(k)
				data = data[k:]
			}
		}
		if len(index) > limit {
			return nil
		}
	}
	flush(0)
	// Leave room for the new section headers and function. Keep small wins on
	// the ordinary active-segment path.
	if len(index) == 0 || len(index) > limit || len(index)+len(literals)+4096 >= int(end-offset) {
		return nil
	}

	var parts []io.Reader
	var cursor int64
	copyTo := func(pos int64) {
		parts = append(parts, io.NewSectionReader(source, cursor, pos-cursor))
		cursor = pos
	}
	put := func(data []byte) { parts = append(parts, bytes.NewReader(data)) }
	vector := func(id byte, v wasmVector, entry []byte) {
		copyTo(v.offset)
		count := binary.AppendUvarint(nil, uint64(v.count)+1)
		put(binary.AppendUvarint([]byte{id}, uint64(v.end-v.body)+uint64(len(count)+len(entry))))
		put(count)
		cursor = v.body
		copyTo(v.end)
		put(entry)
	}
	vector(1, layout.types, []byte{0x60, 0, 0}) // () -> ()
	vector(3, layout.functions, binary.AppendUvarint(nil, uint64(layout.types.count)))
	copyTo(layout.startAt)
	start := binary.AppendUvarint(nil, uint64(layout.imports+layout.functions.count))
	put([]byte{8, byte(len(start))})
	put(start)
	copyTo(layout.code.offset)
	put([]byte{12, 1, 2}) // DataCount must precede Code.
	body := wasmInitBody(scratch, len(index))
	vector(10, layout.code, append(binary.AppendUvarint(nil, uint64(len(body))), body...))
	copyTo(offset)
	header := wasmI32Const([]byte{2, 0}, scratch)
	header = binary.AppendUvarint(append(header, 0x0b), uint64(len(index)))
	passive := binary.AppendUvarint([]byte{1}, uint64(len(literals)))
	put(binary.AppendUvarint([]byte{11}, uint64(len(header)+len(index)+len(passive)+len(literals))))
	put(header)
	put(index)
	put(passive)
	put(literals)
	cursor = end
	copyTo(size)
	return io.MultiReader(parts...)
}

// i32.const has a signed LEB128 operand, including for positive addresses.
func wasmI32Const(dst []byte, n int) []byte {
	dst = binary.AppendUvarint(append(dst, 0x41), uint64(n))
	if dst[len(dst)-1]&0x40 != 0 {
		dst[len(dst)-1] |= 0x80
		dst = append(dst, 0)
	}
	return dst
}

func wasmInitBody(scratch, size int) []byte {
	// Four i32 locals: index address, destination, literal offset, count.
	b := wasmI32Const([]byte{1, 4, 0x7f}, scratch)
	b = append(b,
		0x21, 0, 0x03, 0x40, // local.set 0, loop
		0x20, 1, 0x20, 2, 0x20, 0, 0x2d, 0, 0, 0x22, 3, // dst, src, count = load8_u(index)
		0xfc, 8, 1, 0, // memory.init 1
		0x20, 2, 0x20, 3, 0x6a, 0x21, 2, // src += count
		0x20, 1, 0x20, 3, 0x6a, 0x20, 0, 0x2d, 0, 1, 0x6a, 0x21, 1, // dst += count + load8_u(index+1)
		0x20, 0, 0x41, 2, 0x6a, 0x22, 0, // index += 2
	)
	b = wasmI32Const(b, scratch+size)
	b = append(b, 0x49, 0x0d, 0, 0x0b, 0xfc, 9, 1) // br_if index < end, end, data.drop 1
	b = wasmI32Const(b, scratch)
	b = wasmI32Const(append(b, 0x41, 0), size)
	return append(b, 0xfc, 11, 0, 0x0b) // memory.fill, end
}
