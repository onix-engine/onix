package project

import (
	"testing"
	"testing/fstest"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/scene"
)

func TestModuleShaderComponentAppliesToSprite(t *testing.T) {
	resources := newResources()
	resources.source = fstest.MapFS{"effect.frag": {Data: []byte("fragment")}}
	t.Cleanup(func() { _ = resources.Dispose() })
	components := ModComponents{
		Size: []float32{80, 40}, Sprite: &ModSpriteSpec{Texture: &TextureSpec{Color: "#123456"}},
		Trail:  &SpriteTrailSpec{MaxSamples: 16},
		Shader: &ShaderComponentSpec{Compiled: testCompiledFragment("effect.frag"), Custom: [4][4]float32{{.5}}},
	}
	bundle, err := resources.ModContent(components)
	if err != nil {
		t.Fatal(err)
	}
	sprite, ok := bundle.Value[scene.Sprite2D]()
	if !ok || sprite.Texture == nil || sprite.Width != 80 || sprite.Height != 40 {
		t.Fatal("shader component did not prepare the solid sprite for shader rendering")
	}
	shader, _ := bundle.Value[scene.Shader[graphics.Material2DShader]]()
	if shader.Program == nil || shader.Custom[0][0] != .5 {
		t.Fatal("shader program or uniforms were lost")
	}
	if _, ok := bundle.Value[scene.SpriteTrail2D](); !ok {
		t.Fatal("Trail was lost when Shader was present")
	}
}
