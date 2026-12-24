//go:build ignore

// Pack mesh fragments in meshVariant order followed by their shared vertex shader.
package main

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"os"
)

func main() {
	pack("gles", "", ".compact.vert")
	pack("vulkan", ".spv", ".vert")
	pack("directx", ".cso", ".vert")
}

func pack(backend, suffix, vertex string) {
	var header []byte
	var compressed bytes.Buffer
	writer, err := flate.NewWriter(&compressed, flate.BestCompression)
	check(err)
	for _, stage := range []string{".frag", "_unlit.frag", "_depth.frag", "_basic.frag", vertex} {
		code, err := os.ReadFile("shaders/" + backend + "_mesh" + stage + suffix)
		check(err)
		header = binary.LittleEndian.AppendUint32(header, uint32(len(code)))
		_, err = writer.Write(code)
		check(err)
	}
	check(writer.Close())
	check(os.WriteFile("shaders/"+backend+"_mesh.flate", append(header, compressed.Bytes()...), 0644))
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
