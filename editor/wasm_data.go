package editor

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"io"
	"math"
	"slices"
)

type wasmDataPacking uint8

const (
	wasmDataOriginal wasmDataPacking = iota
	wasmDataActive
	wasmDataWithStart
)

// packedWebWASM streams the Go executable with repacked data initializers. The
// linker can exhaust its segment budget early and emit large zero-filled runs
// at the end. Only the data section needs to be resident during compression.
func packedWebWASM(source io.ReaderAt, size int64, packing wasmDataPacking) (io.Reader, error) {
	original := io.NewSectionReader(source, 0, size)
	var header [8]byte
	if _, err := source.ReadAt(header[:], 0); err != nil || string(header[:]) != "\x00asm\x01\x00\x00\x00" {
		return original, nil
	}
	var memoryBytes uint64
	var layout wasmInitLayout
	for pos := int64(len(header)); pos < size; {
		n, err := source.ReadAt(header[:6], pos)
		if err != nil && err != io.EOF {
			return nil, err
		}
		if n < 2 {
			return original, nil
		}
		length, used := binary.Uvarint(header[1:n])
		body := pos + 1 + int64(used)
		if used <= 0 || length > min(uint64(math.MaxInt), uint64(math.MaxUint32)) || length > uint64(size-body) {
			return original, nil
		}
		end := body + int64(length)
		switch header[0] {
		case 1:
			layout.types = readWASMVector(source, pos, body, end)
		case 3:
			layout.functions = readWASMVector(source, pos, body, end)
		case 9:
			layout.startAt = pos
		case 10:
			if layout.startAt == 0 {
				layout.startAt = pos
			}
			layout.code = readWASMVector(source, pos, body, end)
		case 8, 12: // Preserve existing start functions and observable data indices.
			return original, nil
		case 2, 5, 11: // Imports, memory, data.
			payload := make([]byte, length)
			if _, err := source.ReadAt(payload, body); err != nil {
				return nil, err
			}
			switch header[0] {
			case 2:
				var ok bool
				layout.imports, ok = wasmFunctionImports(payload)
				if !ok {
					return original, nil
				}
			case 5:
				// Go defines one unshared wasm32 memory with a minimum page count.
				if len(payload) < 3 || payload[0] != 1 || payload[1] != 0 {
					return original, nil
				}
				pages, n := binary.Uvarint(payload[2:])
				if n != len(payload)-2 || pages > 65536 {
					return original, nil
				}
				memoryBytes = pages << 16
			case 11:
				runs, count := wasmDataRuns(payload, memoryBytes)
				if runs == nil {
					return original, nil
				}
				if packing == wasmDataWithStart {
					if packed := layout.pack(source, size, pos, end, memoryBytes, runs); packed != nil {
						return packed, nil
					}
				}
				packed := packActiveWASMData(payload, runs, count)
				if packed == nil {
					return original, nil
				}
				prefix := binary.AppendUvarint([]byte{11}, uint64(len(packed)))
				return io.MultiReader(io.NewSectionReader(source, 0, pos), bytes.NewReader(prefix), bytes.NewReader(packed), io.NewSectionReader(source, end, size-end)), nil
			}
		}
		pos = end
	}
	return original, nil
}

type wasmBytes []byte

func (p *wasmBytes) u32() (uint32, bool) {
	value, n := binary.Uvarint(*p)
	if n <= 0 || n > 5 || value > math.MaxUint32 {
		return 0, false
	}
	*p = (*p)[n:]
	return uint32(value), true
}

func (p *wasmBytes) blob() ([]byte, bool) {
	n, ok := p.u32()
	if !ok || uint64(n) > uint64(len(*p)) {
		return nil, false
	}
	value := (*p)[:n]
	*p = (*p)[n:]
	return value, true
}

// Go uses active initializers for memory zero, with a nonnegative signed
// LEB128 i32.const followed by end. Other offset expressions are left alone.
func (p *wasmBytes) dataOffset() (uint32, bool) {
	code := *p
	if len(code) < 4 || code[0] != 0 || code[1] != 0x41 {
		return 0, false
	}
	value, n := binary.Uvarint(code[2:])
	end := 2 + n
	if n <= 0 || n > 5 || end >= len(code) || code[end] != 0x0b {
		return 0, false
	}
	if value > math.MaxInt32 || code[end-1]&0x40 != 0 {
		return 0, false
	}
	*p = code[end+1:]
	return uint32(value), true
}

func wasmFunctionImports(p wasmBytes) (uint32, bool) {
	count, ok := p.u32()
	if !ok {
		return 0, false
	}
	for range count {
		_, moduleOK := p.blob()
		_, nameOK := p.blob()
		if !moduleOK || !nameOK || len(p) == 0 || p[0] != 0 {
			return 0, false
		}
		p = p[1:]
		if _, ok := p.u32(); !ok {
			return 0, false
		}
	}
	return count, len(p) == 0
}

type wasmDataRun struct {
	data   []byte
	offset uint32
}

func wasmDataRuns(payload []byte, memoryBytes uint64) ([]wasmDataRun, uint32) {
	p := wasmBytes(payload)
	count, ok := p.u32()
	// Each supported segment requires at least five bytes.
	if !ok || uint64(count) > uint64(len(p)/5) || memoryBytes == 0 {
		return nil, 0
	}
	runs := make([]wasmDataRun, 0, count)
	for range count {
		offset, ok := p.dataOffset()
		if !ok {
			return nil, 0
		}
		data, ok := p.blob()
		if !ok || uint64(offset)+uint64(len(data)) > memoryBytes {
			return nil, 0
		}
		if len(data) != 0 {
			runs = append(runs, wasmDataRun{data, offset})
		}
	}
	if len(p) != 0 {
		return nil, 0
	}
	slices.SortFunc(runs, func(a, b wasmDataRun) int { return cmp.Compare(a.offset, b.offset) })

	var previousEnd uint64
	for _, run := range runs {
		if uint64(run.offset) < previousEnd {
			return nil, 0
		}
		previousEnd = uint64(run.offset) + uint64(len(run.data))
	}
	return runs, count
}

func packActiveWASMData(payload []byte, runs []wasmDataRun, count uint32) []byte {
	// Short gaps compress well with Brotli. Omit longer zero runs, which a
	// freshly allocated memory already contains.
	const joinGap = 16
	var zeros [32]byte
	var pending wasmDataRun
	var segments uint64
	encoded := make([]byte, binary.MaxVarintLen32, len(payload)+binary.MaxVarintLen32)
	flush := func() {
		if len(pending.data) == 0 {
			return
		}
		segments++
		encoded = wasmI32Const(append(encoded, 0), int(pending.offset))
		encoded = append(encoded, 0x0b)
		encoded = binary.AppendUvarint(encoded, uint64(len(pending.data)))
		encoded = append(encoded, pending.data...)
		pending.data = pending.data[:0]
	}

	for _, run := range runs {
		address := uint64(run.offset)
		for data := run.data; len(data) != 0; {
			n := bytes.Index(data, zeros[:])
			if n < 0 {
				n = len(data)
			}
			if n != 0 {
				gap := address - (uint64(pending.offset) + uint64(len(pending.data)))
				if len(pending.data) == 0 || gap > joinGap {
					flush()
					if address > math.MaxInt32 {
						return nil
					}
					pending.offset = uint32(address)
				} else {
					pending.data = append(pending.data, zeros[:gap]...)
				}
				pending.data = append(pending.data, data[:n]...)
			}
			end := n
			for end < len(data) && data[end] == 0 {
				end++
			}
			data = data[end:]
			address += uint64(end)
		}
	}
	flush()
	var prefix [binary.MaxVarintLen32]byte
	if segments > uint64(count) {
		return nil
	}
	n := binary.PutUvarint(prefix[:], segments)
	result := encoded[len(prefix)-n:]
	// Brotli compresses zero padding better than repeated offset expressions.
	// Allow up to one wasm32 offset per eliminated initializer, capped at
	// 1% of the data section. Never expand a section with no fewer segments.
	saved := int(count) - int(segments)
	if growth := len(result) - len(payload); growth > min(len(payload)/100, 4*saved) || growth == 0 && saved == 0 {
		return nil
	}
	copy(result, prefix[:n])
	return result
}
