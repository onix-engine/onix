package scene

import (
	"testing"

	"github.com/onix-engine/onix/mgl32"
)

func TestSpriteLayerSingleMatrixInvalidation(t *testing.T) {
	a := SpriteLayers2D{Layers: make([]SpriteLayer2D, 2)}
	a.InvalidateMatrices()
	a.LayerMatrix(0)
	a.LayerMatrix(1)
	a.Layers[1].Transform = SpriteLayerTransform2D{X: 7, Y: -9, Z: 2, ScaleX: 2, ScaleY: -3}
	a.InvalidateMatrix(1)
	if a.matrixDirty[0] || !a.matrixDirty[1] {
		t.Fatalf("dirty %v", a.matrixDirty)
	}
	want := mgl32.Translate3D(7, -9, 2).Mul4(mgl32.Scale3D(2, -3, 1))
	if got := a.LayerMatrix(1); got != want {
		t.Fatalf("layer transform %v, want %v", got, want)
	}
}
