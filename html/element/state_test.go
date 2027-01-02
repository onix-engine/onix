package element

import (
	"strings"
	"testing"
)

func TestPasswordMaskCountsRunes(t *testing.T) {
	for _, n := range []int{0, 1, 64, 65} {
		value := strings.Repeat("界", n)
		if got := PasswordMask(value); got != strings.Repeat("•", n) {
			t.Fatalf("mask for %d runes was %q", n, got)
		}
	}
	if allocs := testing.AllocsPerRun(50, func() { PasswordMask("中文abc🔐") }); allocs != 0 {
		t.Fatalf("short mask allocated %g times", allocs)
	}
}
