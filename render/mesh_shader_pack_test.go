//go:build !js && !android && !ios && !openharmony

package render

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func readShader(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("shaders/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPackedMeshShaders(t *testing.T) {
	for _, backend := range []struct{ name, suffix, vertex string }{
		{"gles", "", ".compact.vert"},
		{"vulkan", ".spv", ".vert"}, {"directx", ".cso", ".vert"},
	} {
		t.Run(backend.name, func(t *testing.T) {
			packed := string(readShader(t, backend.name+"_mesh.flate"))
			var code meshShaderPack[[]byte]
			var sources meshShaderPack[string]
			for variant, stage := range [meshShaderCount]string{
				meshVariantFull: ".frag", meshVariantUnlit: "_unlit.frag", meshVariantDepth: "_depth.frag",
				meshVariantBasic: "_basic.frag", meshVertexIndex: backend.vertex,
			} {
				name := backend.name + "_mesh" + stage + backend.suffix
				want := readShader(t, name)
				if !bytes.Equal(code.load(packed)[variant], want) || sources.load(packed)[variant] != string(want) {
					t.Fatalf("%s differs from the embedded pack, run go generate ./render", name)
				}
			}
			if n := testing.AllocsPerRun(100, func() {
				code.load(packed)
				sources.load(packed)
			}); n != 0 {
				t.Fatalf("cached shader lookup allocated %g times", n)
			}
		})
	}
}

func check2DExecutable(t *testing.T, surface string, shape []byte, shaders3D ...[]byte) {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "main.go")
	app := `package main
import "github.com/onix-engine/onix/render"
func main() {
	driver, err := render.New` + CompiledBackend.String() + `Driver(render.NativeSurface{Kind: render.NativeSurface` + surface + `, Window: 1, Width: 1, Height: 1})
	if err != nil { panic(err) }
	defer driver.Destroy()
	if err := driver.DrawShapes(render.ShapeBatch{}); err != nil { panic(err) }
}`
	if err := os.WriteFile(source, []byte(app), 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "app")
	cmd := exec.Command("go", "build", "-tags", CompiledBackend.BuildTag()+",onix_release", "-ldflags=-s -w", "-o", binary, source)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build 2D app: %v\n%s", err, output)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, shape) {
		t.Fatal("2D app is missing the shape shader")
	}
	for _, shader := range shaders3D {
		if bytes.Contains(data, shader) {
			t.Fatalf("2D app retained a %d-byte 3D shader", len(shader))
		}
	}
}
