package scene

import (
	"testing"

	"github.com/onix-engine/onix/mgl32"
)

func TestRigby2DModelMatrixMatchesWorldAndUIDisplayYAxis(t *testing.T) {
	transform := mgl32.Translate3D(30, 40, 0)
	worldModel := mgl32.Scale3D(2, -2, 1).Mul4(Rigby2DModelMatrix(transform, false))
	uiModel := mgl32.Scale3D(2, 2, 1).Mul4(Rigby2DModelMatrix(transform, true))

	worldOrigin := worldModel.Mul4x1(mgl32.Vec4{0, 0, 0, 1})
	worldUp := worldModel.Mul4x1(mgl32.Vec4{0, -1, 0, 1})
	uiOrigin := uiModel.Mul4x1(mgl32.Vec4{0, 0, 0, 1})
	uiUp := uiModel.Mul4x1(mgl32.Vec4{0, -1, 0, 1})
	worldY := worldUp.Y() - worldOrigin.Y()
	uiY := uiUp.Y() - uiOrigin.Y()
	if worldY != -2 || uiY != worldY {
		t.Fatalf("Rigby2D screen Y direction differs: world=%v ui=%v", worldY, uiY)
	}
}
