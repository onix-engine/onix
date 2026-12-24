//go:build !js

package render

import (
	"compress/flate"
	"encoding/binary"
	"io"
	"strings"
	"sync"
)

//go:generate go run ./internal/shadergen/pack.go

const (
	meshVertexIndex = meshVariantCount
	meshShaderCount = meshVertexIndex + 1
)

// Each packed backend embeds one DEFLATE stream so variants share a dictionary.
// Keep the stream out of package initializers so 2D-only builds can omit it.
type meshShaderPack[T string | []byte] struct {
	shaders [meshShaderCount]T
	once    sync.Once
}

func (p *meshShaderPack[T]) load(packed string) *[meshShaderCount]T {
	p.once.Do(func() {
		r := flate.NewReader(strings.NewReader(packed[4*meshShaderCount:]))
		defer r.Close()
		for i := range p.shaders {
			size := binary.LittleEndian.Uint32([]byte(packed[4*i : 4*i+4]))
			code := make([]byte, size)
			if _, err := io.ReadFull(r, code); err != nil {
				panic(err) // Corrupt built-in shader pack.
			}
			p.shaders[i] = T(code)
		}
	})
	return &p.shaders
}
