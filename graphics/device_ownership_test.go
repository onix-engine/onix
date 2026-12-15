package graphics

import (
	"image"
	"testing"

	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

func TestResourcesKeepResidencyAndDisposeOnTheirDevices(t *testing.T) {
	firstDriver, secondDriver := &meshLifecycleDriver{}, &meshLifecycleDriver{}
	first, err := render.NewDevice(firstDriver)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Destroy()
	second, err := render.NewDevice(secondDriver)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Destroy()
	first.Activate()
	texture := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 2, 2)), TextureOptions{Usage: ResourceUsageDefault})
	mesh := CubeMesh(1)
	firstTexture, err := texture.RenderHandleFor(first)
	if err != nil {
		t.Fatal(err)
	}
	firstMesh, err := mesh.RenderHandleFor(first)
	if err != nil {
		t.Fatal(err)
	}
	second.Activate()
	texture.RenderHandleFor(second)
	mesh.RenderHandleFor(second)
	if allocations := testing.AllocsPerRun(100, func() {
		first.Activate()
		tex, texErr := texture.RenderHandleFor(first)
		m, meshErr := mesh.RenderHandleFor(first)
		if texErr != nil || meshErr != nil || tex != firstTexture || m != firstMesh {
			t.Fatal("first residency lost")
		}
		second.Activate()
		texture.RenderHandleFor(second)
		mesh.RenderHandleFor(second)
	}); allocations != 0 {
		t.Fatalf("device switch allocations=%v", allocations)
	}
	if firstDriver.next != 1 || secondDriver.next != 1 || firstDriver.created != 1 || secondDriver.created != 1 {
		t.Fatal("device switches reuploaded resources")
	}
	texture.UpdateRegions([]TextureRegionUpdate{{Width: 1, Height: 1, Pixels: []byte{1, 2, 3, 4}}})
	if firstDriver.updateCalls != 1 || secondDriver.updateCalls != 1 {
		t.Fatal("texture update did not reach both residencies")
	}
	if err := texture.Dispose(); err != nil {
		t.Fatal(err)
	}
	if err := mesh.Dispose(); err != nil {
		t.Fatal(err)
	}
	if firstDriver.destroyedTextures != 1 || secondDriver.destroyedTextures != 1 || firstDriver.destroyed != 1 || secondDriver.destroyed != 1 {
		t.Fatal("dispose lost an inactive device's handles")
	}
	second.Destroy()
	if first.Driver() != firstDriver {
		t.Fatal("second device destruction destroyed first device")
	}
}

func TestResourceHandlesComeFromTheRequestedDevice(t *testing.T) {
	firstDriver, secondDriver := &uploadTestDriver{}, &uploadTestDriver{}
	secondDriver.nextID, secondDriver.meshes, secondDriver.meshShaders = 10, 20, 30
	first, _ := render.NewDevice(firstDriver)
	second, _ := render.NewDevice(secondDriver)
	defer first.Destroy()
	defer second.Destroy()
	texture := CreateEmptyTexture(2, 2, render.TextureFormatRGBA8, TextureOptions{Usage: ResourceUsageDefault})
	mesh := CubeMesh(1)
	shader, err := NewMeshShader(render.ShaderDescriptor{Vertex: []byte("test")})
	if err != nil {
		t.Fatal(err)
	}
	defer texture.Dispose()
	defer mesh.Dispose()
	defer shader.Dispose()
	check := func(device *render.Device, textureID, meshID, shaderID uint32) {
		tex, texErr := texture.RenderHandleFor(device)
		geo, geoErr := mesh.RenderHandleFor(device)
		program, shaderErr := shader.RenderHandleFor(device)
		if texErr != nil || geoErr != nil || shaderErr != nil {
			t.Fatal(texErr, geoErr, shaderErr)
		}
		if tex.ID() != textureID || geo.ID() != meshID || program.ID() != shaderID {
			t.Fatal("resource handle from a different device")
		}
	}
	if n := testing.AllocsPerRun(100, func() {
		check(first, 1, 1, 1)
		check(second, 11, 21, 31)
		check(nil, 0, 0, 0)
	}); n != 0 {
		t.Fatalf("warm handle lookup allocated %g times", n)
	}
	first.Destroy()
	check(first, 0, 0, 0)
	check(second, 11, 21, 31)
}

func TestTextureUpdateUsesExistingResidenciesAndExplicitUpload(t *testing.T) {
	firstDriver, secondDriver := &textureTestDriver{}, &textureTestDriver{}
	first, err := render.NewDevice(firstDriver)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Destroy()
	second, err := render.NewDevice(secondDriver)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Destroy()
	first.Activate()
	texture := CreateEmptyTexture(8, 8, render.TextureFormatR8, TextureOptions{Usage: ResourceUsageDefault})
	defer texture.Dispose()
	texture.RenderHandleFor(first)
	second.Activate()
	texture.UpdateRegions([]TextureRegionUpdate{{X: 3, Y: 2, Width: 1, Height: 1, Pixels: []byte{173}}})
	if secondDriver.next != 0 {
		t.Fatal("region update implicitly uploaded to active device")
	}
	texture.RenderHandleFor(second)
	if firstDriver.updateCalls != 1 || secondDriver.updateCalls != 0 || secondDriver.next != 1 {
		t.Fatal("update lost an existing residency or redundantly patched the newly uploaded one")
	}
	if secondDriver.createdPixels[2*8+3] != 173 {
		t.Fatal("new residency lost the region update")
	}
	texture.RenderHandleFor(first)
	texture.UpdateRegions([]TextureRegionUpdate{{Width: 1, Height: 1, Pixels: []byte{231}}})
	if firstDriver.updateCalls != 2 || secondDriver.updateCalls != 1 {
		t.Fatal("update lost an existing residency after using a different device's handle")
	}
}

func TestCanvasUsesOwningDeviceAfterAnotherIsActivated(t *testing.T) {
	firstDriver, secondDriver := &canvasTestDriver{viewport: render.Rect{Width: 20, Height: 20}}, &canvasTestDriver{}
	first, _ := render.NewDevice(firstDriver)
	second, _ := render.NewDevice(secondDriver)
	defer first.Destroy()
	defer second.Destroy()
	first.Activate()
	canvas := NewCanvas2D(first, 20, 20)
	texture := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 1, 1)), TextureOptions{Usage: ResourceUsageDefault})
	shader, err := NewMaterial2DShader(render.ShaderDescriptor{Fragment: []byte("fragment")})
	if err != nil {
		t.Fatal(err)
	}
	second.Activate()
	canvas.BindMaterial2D(shader)
	canvas.BindTexture(texture)
	canvas.DrawTintedMatrices(mgl32.Ident4(), mgl32.Ident3(), White, 1, [4][4]float32{})
	if err := canvas.FinishFrame(); err != nil {
		t.Fatal(err)
	}
	if len(firstDriver.spriteBatches) != 1 || len(secondDriver.spriteBatches) != 0 || secondDriver.nextShaderID != 0 {
		t.Fatal("canvas submitted work to another device")
	}
	if err := shader.Dispose(); err != nil {
		t.Fatal(err)
	}
	if err := texture.Dispose(); err != nil {
		t.Fatal(err)
	}
}

func TestGPUOnlyAndExternalTexturesStayOnOwningDevice(t *testing.T) {
	firstDriver, secondDriver := &textureTestDriver{}, &textureTestDriver{}
	first, _ := render.NewDevice(firstDriver)
	second, _ := render.NewDevice(secondDriver)
	defer first.Destroy()
	defer second.Destroy()
	first.Activate()
	texture := TextureFromImage(image.NewRGBA(image.Rect(0, 0, 2, 2)), TextureOptions{Usage: ResourceUsageGPU})
	if gotHandle, uploadErr := texture.RenderHandleFor(first); uploadErr != nil || !gotHandle.Valid() {
		t.Fatal("initial texture upload failed")
	}
	external, err := CreateTextureFromExternal(first, render.ExternalTextureDescriptor{Kind: render.ExternalTextureD3D11, Handle: 1, Width: 2, Height: 2})
	if err != nil {
		t.Fatal(err)
	}
	second.Activate()
	tex, te := texture.RenderHandleFor(second)
	ext, ee := external.RenderHandleFor(second)
	if tex.Valid() || te == nil || ext.Valid() || ee == nil {
		t.Fatal("GPU-only texture used on foreign device")
	}
	texture.UpdateRegions([]TextureRegionUpdate{{Width: 1, Height: 1, Pixels: []byte{1, 2, 3, 4}}})
	if texture.pix != nil || secondDriver.next != 0 {
		t.Fatal("partial update manufactured a foreign texture")
	}
	if err := external.RefreshExternal(); err != nil {
		t.Fatal(err)
	}
	if firstDriver.externalRefreshes != 1 || secondDriver.externalRefreshes != 0 {
		t.Fatal("external refresh used active device")
	}
	first.Activate()
	if !texture.Valid() || !external.Valid() {
		t.Fatal("foreign device check invalidated owner's texture")
	}
	second.Destroy()
	if !texture.Valid() {
		t.Fatal("destroying other device invalidated texture")
	}
	if err := texture.Dispose(); err != nil {
		t.Fatal(err)
	}
	if err := external.Dispose(); err != nil {
		t.Fatal(err)
	}
	if firstDriver.destroyedTextures != 2 {
		t.Fatal("texture disposal lost owner")
	}
}
