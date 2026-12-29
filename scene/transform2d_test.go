package scene

import (
	"math"
	"testing"

	"github.com/onix-engine/onix/mgl32"
)

func TestTransformPositiveRotationIsCounterClockwise(t *testing.T) {
	transform := NewTransform()
	transform.Rotation = mgl32.QuatRotate(float32(math.Pi/2), mgl32.Vec3{0, 0, 1})
	point := transform.LocalMatrix().Mul4x1(mgl32.Vec4{1, 0, 0, 1})

	if !near32(point.X(), 0) || !near32(point.Y(), 1) {
		t.Fatalf("rotated point = (%v, %v), want (0, 1)", point.X(), point.Y())
	}
}

func TestTransformInterpolate(t *testing.T) {
	var from Transform
	to := TransformFromXYZ(10, -4, 2)
	to.Scale = mgl32.Vec3{3, 5, 1}
	to.Rotation = mgl32.QuatRotate(3*math.Pi/2, mgl32.Vec3{0, 0, 1})
	mid := from.Interpolate(to, .5)
	if mid.Translation != (mgl32.Vec3{5, -2, 1}) || mid.Scale != (mgl32.Vec3{2, 3, 1}) {
		t.Fatalf("midpoint = %+v", mid)
	}
	x := mid.Rotation.Rotate(mgl32.Vec3{1, 0, 0})
	if !near32(x.X(), math.Sqrt2/2) || !near32(x.Y(), -math.Sqrt2/2) {
		t.Fatalf("expected a 45 degree clockwise turn, got %v", x)
	}
	if from.Interpolate(to, -.1) != from || from.Interpolate(to, 1.1) != to {
		t.Fatal("interpolation extrapolated beyond the snapshots")
	}
}
