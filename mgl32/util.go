// Derived from go-gl/mathgl v1.2.0. See LICENSE for copyright and license terms.

package mgl32

import "math"

// DegToRad converts degrees to radians
func DegToRad(angle float32) float32 {
	return angle * float32(math.Pi) / 180
}

const epsilon float32 = 1e-10

func abs(a float32) float32 {
	if a < 0 {
		return -a
	}
	return a
}

// Use an absolute tolerance near zero and relative error elsewhere.
func floatEqualThreshold(a, b, threshold float32) bool {
	if a == b {
		return true
	}
	const minNormal float32 = 0x1p-126
	diff := abs(a - b)
	if a*b == 0 || diff < minNormal {
		return diff < threshold*threshold
	}
	return diff/(abs(a)+abs(b)) < threshold
}
