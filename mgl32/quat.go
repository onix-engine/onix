// Derived from go-gl/mathgl v1.2.0. See LICENSE for copyright and license terms.

package mgl32

import "math"

type Quat struct {
	W float32
	V Vec3
}

func QuatIdent() Quat {
	return Quat{W: 1}
}

// QuatRotate takes an angle in radians and a unit axis.
func QuatRotate(angle float32, axis Vec3) Quat {
	sn, cs := math.Sincos(float64(angle / 2))
	s, c := float32(sn), float32(cs)

	return Quat{c, axis.Mul(s)}
}

func (q Quat) X() float32 {
	return q.V[0]
}

func (q Quat) Y() float32 {
	return q.V[1]
}

func (q Quat) Z() float32 {
	return q.V[2]
}

func (q1 Quat) Add(q2 Quat) Quat {
	return Quat{q1.W + q2.W, q1.V.Add(q2.V)}
}

func (q1 Quat) Sub(q2 Quat) Quat {
	return Quat{q1.W - q2.W, q1.V.Sub(q2.V)}
}

func (q1 Quat) Mul(q2 Quat) Quat {
	return Quat{q1.W*q2.W - q1.V.Dot(q2.V), q1.V.Cross(q2.V).Add(q2.V.Mul(q1.W)).Add(q1.V.Mul(q2.W))}
}

func (q1 Quat) Scale(c float32) Quat {
	return Quat{q1.W * c, q1.V.Mul(c)}
}

func (q1 Quat) Conjugate() Quat {
	return Quat{q1.W, q1.V.Mul(-1)}
}

func (q1 Quat) Len() float32 {
	return float32(math.Sqrt(float64(q1.W*q1.W + q1.V[0]*q1.V[0] + q1.V[1]*q1.V[1] + q1.V[2]*q1.V[2])))
}

func (q1 Quat) Normalize() Quat {
	length := q1.Len()

	if floatEqualThreshold(1, length, epsilon) {
		return q1
	}
	if length == 0 {
		return QuatIdent()
	}
	if length > math.MaxFloat32 {
		length = math.MaxFloat32
	}

	return Quat{q1.W / length, q1.V.Mul(1 / length)}
}

func (q1 Quat) Rotate(v Vec3) Vec3 {
	cross := q1.V.Cross(v)
	// v + 2q_w * (q_v x v) + 2q_v x (q_v x v)
	return v.Add(cross.Mul(2 * q1.W)).Add(q1.V.Mul(2).Cross(cross))
}

func (q1 Quat) Mat4() Mat4 {
	w, x, y, z := q1.W, q1.V[0], q1.V[1], q1.V[2]
	return Mat4{
		1 - 2*y*y - 2*z*z, 2*x*y + 2*w*z, 2*x*z - 2*w*y, 0,
		2*x*y - 2*w*z, 1 - 2*x*x - 2*z*z, 2*y*z + 2*w*x, 0,
		2*x*z + 2*w*y, 2*y*z - 2*w*x, 1 - 2*x*x - 2*y*y, 0,
		0, 0, 0, 1,
	}
}

func (q1 Quat) Dot(q2 Quat) float32 {
	return q1.W*q2.W + q1.V[0]*q2.V[0] + q1.V[1]*q2.V[1] + q1.V[2]*q2.V[2]
}

// QuatSlerp interpolates along the shorter arc between the two rotations.
func QuatSlerp(q1, q2 Quat, amount float32) Quat {
	q1, q2 = q1.Normalize(), q2.Normalize()
	dot := q1.Dot(q2)

	// Make sure we take the shortest path in case dot product is negative.
	if dot < 0.0 {
		q2 = q2.Scale(-1)
		dot = -dot
	}

	// Nearly parallel rotations have an unstable interpolation axis.
	if dot > 0.9995 {
		return q1.Add(q2.Sub(q1).Scale(amount)).Normalize()
	}

	theta := float32(math.Acos(float64(dot))) * amount
	sn, cs := math.Sincos(float64(theta))
	s, c := float32(sn), float32(cs)
	rel := q2.Sub(q1.Scale(dot)).Normalize()

	return q1.Scale(c).Add(rel.Scale(s))
}

// Mat4ToQuat converts a pure rotation matrix into a quaternion.
func Mat4ToQuat(m Mat4) Quat {
	if tr := m[0] + m[5] + m[10]; tr > 0 {
		s := float32(0.5 / math.Sqrt(float64(tr+1.0)))
		return Quat{
			0.25 / s,
			Vec3{
				(m[6] - m[9]) * s,
				(m[8] - m[2]) * s,
				(m[1] - m[4]) * s,
			},
		}
	}

	if (m[0] > m[5]) && (m[0] > m[10]) {
		s := float32(2.0 * math.Sqrt(float64(1.0+m[0]-m[5]-m[10])))
		return Quat{
			(m[6] - m[9]) / s,
			Vec3{
				0.25 * s,
				(m[4] + m[1]) / s,
				(m[8] + m[2]) / s,
			},
		}
	}

	if m[5] > m[10] {
		s := float32(2.0 * math.Sqrt(float64(1.0+m[5]-m[0]-m[10])))
		return Quat{
			(m[8] - m[2]) / s,
			Vec3{
				(m[4] + m[1]) / s,
				0.25 * s,
				(m[9] + m[6]) / s,
			},
		}
	}

	s := float32(2.0 * math.Sqrt(float64(1.0+m[10]-m[0]-m[5])))
	return Quat{
		(m[1] - m[4]) / s,
		Vec3{
			(m[8] + m[2]) / s,
			(m[9] + m[6]) / s,
			0.25 * s,
		},
	}
}
