// Derived from go-gl/mathgl v1.2.0. See LICENSE for copyright and license terms.

package mgl32

import "math"

func Ortho(left, right, bottom, top, near, far float32) Mat4 {
	width, height, depth := right-left, top-bottom, far-near
	return Mat4{
		2 / width, 0, 0, 0,
		0, 2 / height, 0, 0,
		0, 0, -2 / depth, 0,
		-(right + left) / width, -(top + bottom) / height, -(far + near) / depth, 1,
	}
}

// Ortho2D is equivalent to Ortho with the near and far planes being -1 and 1,
// respectively.
func Ortho2D(left, right, bottom, top float32) Mat4 {
	return Ortho(left, right, bottom, top, -1, 1)
}

// Perspective takes a vertical field of view in radians.
func Perspective(fovy, aspect, near, far float32) Mat4 {
	depth := near - far
	f := float32(1 / math.Tan(float64(fovy)/2))
	return Mat4{
		f / aspect, 0, 0, 0,
		0, f, 0, 0,
		0, 0, (near + far) / depth, -1,
		0, 0, 2 * far * near / depth, 0,
	}
}

// LookAtV generates a transform matrix from world space into the specific eye
// space.
func LookAtV(eye, center, up Vec3) Mat4 {
	f := center.Sub(eye).Normalize()
	s := f.Cross(up).Normalize()
	u := s.Cross(f)

	rotation := Mat4{
		s[0], u[0], -f[0], 0,
		s[1], u[1], -f[1], 0,
		s[2], u[2], -f[2], 0,
		0, 0, 0, 1,
	}

	return rotation.Mul4(Translate3D(-eye[0], -eye[1], -eye[2]))
}
