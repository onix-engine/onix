//go:build wechat

package onix

import (
	"testing"
	"time"
)

func TestWeChatFrameJitter(t *testing.T) {
	for _, rate := range []int{60, 120} {
		p := newRatePacer(60, 1)
		for i := range rate * 5 {
			offset := time.Duration(i) * time.Second / time.Duration(rate)
			jitter := [...]int{0, -2, 1, -1, 2}[i%5]
			now := time.Unix(0, int64(offset.Round(time.Millisecond)+time.Duration(jitter)*time.Millisecond))
			steps, _ := p.steps(now)
			if (steps == 1) != (i%(rate/60) == 0) {
				t.Fatalf("%d Hz callback %d rendered %d times", rate, i, steps)
			}
		}
	}
}

func TestWeChatCatchUpSpansFrames(t *testing.T) {
	app := NewApp()
	app.SetTargetTPS(60)
	app.ensureECSResources()
	now := time.Unix(0, 0)
	if err := app.runMainFrame(now); err != nil {
		t.Fatal(err)
	}
	tick := app.fixedTime.Timestep
	now = now.Add(12 * tick)
	for i, want := range []uint64{4, 8, 12, 15} {
		if err := app.runMainFrame(now); err != nil {
			t.Fatal(err)
		}
		if app.fixedTime.Frame != want {
			t.Fatalf("frame %d: got %d ticks, want %d", i, app.fixedTime.Frame, want)
		}
		now = now.Add(tick)
	}
	if app.fixedTime.Overstep != 0 {
		t.Fatalf("remaining time: %v", app.fixedTime.Overstep)
	}
}
