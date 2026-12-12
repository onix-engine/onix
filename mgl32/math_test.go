package mgl32

import "testing"

func TestColumnMajorTransforms(t *testing.T) {
	point := Vec4{1, 2, 3, 1}
	transform := Translate3D(3, 4, 5).Mul4(Scale3D(2, 3, 4))
	result := transform.Mul4x1(point)
	if result != (Vec4{5, 10, 17, 1}) {
		t.Fatalf("transformed point: %v", result)
	}
	if got := transform.Inv().Mul4x1(result); got.Sub(point).Len() > 1e-5 {
		t.Fatalf("inverse transform: %v", got)
	}
	if got := Scale3D(0, 1, 1).Inv(); got != (Mat4{}) {
		t.Fatalf("singular inverse: %v", got)
	}
}

func TestQuaternionInterpolation(t *testing.T) {
	axis := Vec3{0, 0, 1}
	end := QuatRotate(DegToRad(90), axis)
	half := QuatSlerp(QuatIdent(), end.Scale(-1), 0.5)
	want := Vec3{0.70710677, 0.70710677, 0}
	if got := half.Rotate(Vec3{1, 0, 0}); !got.ApproxEqualThreshold(want, 1e-5) {
		t.Fatalf("shortest rotation: %v", got)
	}
	if got := Mat4ToQuat(half.Mat4()).Rotate(Vec3{1, 0, 0}); !got.ApproxEqualThreshold(want, 1e-5) {
		t.Fatalf("rotation from matrix: %v", got)
	}
	if (Quat{}).Normalize() != QuatIdent() {
		t.Fatal("zero quaternion must normalize to identity")
	}
}

func TestTransformAllocations(t *testing.T) {
	var result Vec4
	allocs := testing.AllocsPerRun(100, func() {
		rotation := QuatRotate(0.5, Vec3{0, 1, 0})
		transform := Translate3D(1, 2, 3).Mul4(rotation.Mat4())
		result = transform.Inv().Mul4x1(Vec4{1, 2, 3, 1})
	})
	if allocs != 0 || result[3] != 1 {
		t.Fatalf("transform allocated %g times, result %v", allocs, result)
	}
}
