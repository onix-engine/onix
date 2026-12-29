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

func TestWeChatFrameCapsCatchUp(t *testing.T) {
	app := NewApp()
	defer app.Destroy()
	app.ensureECSResources()
	now := time.Now()
	for i := range 3 {
		if err := app.runMainFrame(now.Add(time.Duration(i) * time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if app.fixedTime.Frame != 11 {
		t.Fatalf("expected one startup tick and two batches of five, got %d", app.fixedTime.Frame)
	}
}
