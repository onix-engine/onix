// Derived from go-gl/mathgl v1.2.0. See LICENSE for copyright and license terms.

package mgl32

import "math"

func Translate2D(x, y float32) Mat3 {
	return Mat3{1, 0, 0, 0, 1, 0, x, y, 1}
}

func Translate3D(x, y, z float32) Mat4 {
	return Mat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, x, y, z, 1}
}

func HomogRotate2D(angle float32) Mat3 {
	sn, cs := math.Sincos(float64(angle))
	sin, cos := float32(sn), float32(cs)
	return Mat3{cos, sin, 0, -sin, cos, 0, 0, 0, 1}
}

func HomogRotate3DX(angle float32) Mat4 {
	sn, cs := math.Sincos(float64(angle))
	sin, cos := float32(sn), float32(cs)
	return Mat4{1, 0, 0, 0, 0, cos, sin, 0, 0, -sin, cos, 0, 0, 0, 0, 1}
}

func HomogRotate3DY(angle float32) Mat4 {
	sn, cs := math.Sincos(float64(angle))
	sin, cos := float32(sn), float32(cs)
	return Mat4{cos, 0, -sin, 0, 0, 1, 0, 0, sin, 0, cos, 0, 0, 0, 0, 1}
}

func HomogRotate3DZ(angle float32) Mat4 {
	sn, cs := math.Sincos(float64(angle))
	sin, cos := float32(sn), float32(cs)
	return Mat4{cos, sin, 0, 0, -sin, cos, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func Scale3D(scaleX, scaleY, scaleZ float32) Mat4 {
	return Mat4{scaleX, 0, 0, 0, 0, scaleY, 0, 0, 0, 0, scaleZ, 0, 0, 0, 0, 1}
}

func Scale2D(scaleX, scaleY float32) Mat3 {
	return Mat3{scaleX, 0, 0, 0, scaleY, 0, 0, 0, 1}
}
