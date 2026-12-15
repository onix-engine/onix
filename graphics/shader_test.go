package graphics

import (
	"testing"

	"github.com/onix-engine/onix/render"
)

func TestMeshShaderCanBeCreatedBeforeRendererAndDisposed(t *testing.T) {
	shader, err := NewMeshShader(render.ShaderDescriptor{Fragment: []byte("fragment")})
	if err != nil {
		t.Fatalf("create deferred mesh shader: %v", err)
	}
	if gotHandle, uploadErr := shader.RenderHandleFor(nil); uploadErr != nil || gotHandle.Valid() {
		t.Fatal("deferred mesh shader unexpectedly has a GPU handle")
	}
	if err := shader.Dispose(); err != nil {
		t.Fatalf("dispose deferred mesh shader: %v", err)
	}
	descriptor := shader.Descriptor()
	if _, err := shader.RenderHandleFor(nil); err == nil || len(descriptor.Vertex) != 0 || len(descriptor.Fragment) != 0 {
		t.Fatal("disposed mesh shader remained uploadable")
	}
}

func TestMaterial2DShaderCanBeCreatedBeforeRendererAndDisposed(t *testing.T) {
	shader, err := NewMaterial2DShader(render.ShaderDescriptor{Fragment: []byte("fragment")})
	if err != nil {
		t.Fatalf("create deferred Material2D shader: %v", err)
	}
	if gotHandle, uploadErr := shader.RenderHandleFor(nil); uploadErr != nil || gotHandle.Valid() {
		t.Fatal("deferred Material2D shader unexpectedly has a GPU handle")
	}
	if err := shader.Dispose(); err != nil {
		t.Fatalf("dispose deferred Material2D shader: %v", err)
	}
	descriptor := shader.Descriptor()
	if _, err := shader.RenderHandleFor(nil); err == nil || len(descriptor.Vertex) != 0 || len(descriptor.Fragment) != 0 {
		t.Fatal("disposed Material2D shader remained uploadable")
	}
}
