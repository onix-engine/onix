package editor

import (
	"bytes"
	"encoding/binary"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"testing"
)

func TestPackWASMDataPaddingBudget(t *testing.T) {
	// The second initializer has a two-byte offset and a six-byte header.
	// Joining a ten-byte gap costs four extra bytes.
	for _, tc := range []struct {
		size, gap int
		join      bool
	}{
		{512, 10, true},
		{512, 11, false}, // exceeds four bytes per saved initializer
		{256, 10, false}, // exceeds one percent of the data section
	} {
		run := func(offset int, data []byte) []byte {
			b := binary.AppendUvarint([]byte{0, 0x41}, uint64(offset))
			b = binary.AppendUvarint(append(b, 0x0b), uint64(len(data)))
			return append(b, data...)
		}
		first := bytes.Repeat([]byte{'x'}, tc.size)
		second := []byte{'y'}
		data := slices.Concat([]byte{2}, run(0, first), run(tc.size+tc.gap, second))
		var want []byte
		if tc.join {
			want = append([]byte{1}, run(0, slices.Concat(first, make([]byte, tc.gap), second))...)
		}
		runs, count := wasmDataRuns(data, 65536)
		if got := packActiveWASMData(data, runs, count); !bytes.Equal(got, want) {
			t.Errorf("size %d gap %d got %d bytes, want %d", tc.size, tc.gap, len(got), len(want))
		}
	}
}

func TestPackedWebWASM(t *testing.T) {
	section := func(id byte, payload []byte) []byte {
		return append(binary.AppendUvarint([]byte{id}, uint64(len(payload))), payload...)
	}
	wasm := []byte("\x00asm\x01\x00\x00\x00")
	memory := section(5, []byte{1, 0, 1})
	custom := section(0, []byte{1, 'x', 1, 2})
	// Out-of-order initializers, a signed LEB offset, and a 64-byte zero run.
	wide := slices.Concat([]byte{0, 0x41, 0xc9, 0, 0x0b, 66, 'E'}, make([]byte, 64), []byte{'F'})
	data := slices.Concat([]byte{3, 0, 0x41, 0xc7, 0, 0x0b, 1, 'D', 0, 0x41, 0xc0, 0, 0x0b, 5, 'A', 0, 0, 0, 'B'}, wide)
	packed := []byte{2, 0, 0x41, 0xc0, 0, 0x0b, 10, 'A', 0, 0, 0, 'B', 0, 0, 'D', 0, 'E',
		0, 0x41, 0x8a, 1, 0x0b, 1, 'F'}
	check := func(t *testing.T, module, want []byte) {
		t.Helper()
		reader, err := packedWebWASM(bytes.NewReader(module), int64(len(module)), wasmDataWithStart)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(reader)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("packed module %x, want %x (err %v)", got, want, err)
		}
	}
	functionImport := section(2, []byte{1, 1, 'm', 1, 'f', 0, 0})
	prefix := slices.Concat(wasm, functionImport, memory)
	check(t, slices.Concat(prefix, section(11, data), custom), slices.Concat(prefix, section(11, packed), custom))

	// Some modules can observe a gap's old contents, initializer order or data
	// indices. They must keep their complete original encoding.
	overlap := slices.Clone(data)
	overlap[3] = 0xc1
	negative := slices.Clone(data)
	negative[3], negative[4] = 0xc7, 0x7f
	passive := slices.Concat([]byte{1, 1, 66, 'E'}, make([]byte, 64), []byte{'F'})
	for name, module := range map[string][]byte{
		"imported memory": slices.Concat(wasm, section(2, []byte{1, 1, 'm', 1, 'M', 2, 0, 1}), memory, section(11, data)),
		"data count":      slices.Concat(prefix, section(12, []byte{3}), section(11, data)),
		"passive":         slices.Concat(prefix, section(11, passive)),
		"overlap":         slices.Concat(prefix, section(11, overlap)),
		"negative offset": slices.Concat(prefix, section(11, negative)),
		"out of bounds":   slices.Concat(prefix, section(11, []byte{1, 0, 0x41, 0x80, 0x80, 4, 0x0b, 1, 42})),
		"more segments":   slices.Concat(prefix, section(11, slices.Concat([]byte{1}, wide))),
		"already packed":  slices.Concat(prefix, section(11, packed)),
	} {
		t.Run(name, func(t *testing.T) { check(t, module, module) })
	}
}

func TestPackedWebWASMStartMemory(t *testing.T) {
	section := func(id byte, payload []byte) []byte {
		return append(binary.AppendUvarint([]byte{id}, uint64(len(payload))), payload...)
	}
	// A function import makes the start index differ from the code count.
	prefix := slices.Concat([]byte("\x00asm\x01\x00\x00\x00"),
		section(1, []byte{1, 0x60, 0, 0}),
		section(2, []byte{1, 1, 'm', 1, 'f', 0, 0}),
		section(3, []byte{1, 0}), section(5, []byte{1, 0, 8}),
		section(7, []byte{1, 3, 'm', 'e', 'm', 2, 0}))
	code := slices.Concat(section(9, []byte{0}), section(10, []byte{1, 2, 0, 0x0b}))
	run := func(offset int, values []byte) []byte {
		header := append(wasmI32Const([]byte{0}, offset), 0x0b)
		return append(binary.AppendUvarint(header, uint64(len(values))), values...)
	}
	values := slices.Concat(bytes.Repeat([]byte{'x'}, 513), make([]byte, 300<<10), []byte("end"))
	data := section(11, slices.Concat([]byte{2}, run(1001, values), run(480, bytes.Repeat([]byte{'a'}, 512))))
	original := slices.Concat(prefix, code, data, section(0, []byte{1, 'x', 42}))
	pack := func(module []byte, packing wasmDataPacking) []byte {
		t.Helper()
		reader, err := packedWebWASM(bytes.NewReader(module), int64(len(module)), packing)
		if err != nil {
			t.Fatal(err)
		}
		result, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	active := pack(original, wasmDataActive)
	if len(active) >= len(original)/10 || !bytes.HasPrefix(active, slices.Concat(prefix, code, []byte{11})) {
		t.Fatal("expected smaller active segments with unchanged code and no start function")
	}
	packed := pack(original, wasmDataWithStart)
	if len(packed) >= len(original)/10 || !bytes.Equal(pack(packed, wasmDataWithStart), packed) {
		t.Fatal("large initializer was not packed exactly once")
	}
	withStart := slices.Concat(prefix, section(8, []byte{1}), code, data)
	if !bytes.Equal(pack(withStart, wasmDataWithStart), withStart) {
		t.Fatal("rewrote a module with a start function")
	}
	full := slices.Concat(prefix, code, section(11, append([]byte{1}, run(8<<16-len(values), values)...)))
	if !bytes.Equal(pack(full, wasmDataWithStart), full) {
		t.Fatal("used scratch space past the memory limit")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is required to compare instantiated WebAssembly memories")
	}
	cmd := exec.Command(node, "-e", `
        const bytes = require("fs").readFileSync(0)
        function memory(bytes) {
            const module = new WebAssembly.Module(bytes)
            const instance = new WebAssembly.Instance(module, {m:{f(){throw Error("wrong start index")}}})
            return Buffer.from(instance.exports.mem.buffer)
        }
        const n = Number(process.argv[1])
        const end = n + Number(process.argv[2])
        const original = memory(bytes.subarray(0,n))
        if (!original.equals(memory(bytes.subarray(n,end)))) throw Error("active segments changed initial memory")
        if (!original.equals(memory(bytes.subarray(end)))) throw Error("start changed initial memory")
    `, strconv.Itoa(len(original)), strconv.Itoa(len(active)))
	cmd.Stdin = io.MultiReader(bytes.NewReader(original), bytes.NewReader(active), bytes.NewReader(packed))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("instantiate packed module: %v\n%s", err, out)
	}
}
