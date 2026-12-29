package onix

import (
	"testing"
	"time"
)

func TestNewRatePacerSetsTargetRate(t *testing.T) {
	pacer := newRatePacer(DefaultTargetFPS, DefaultMaxRendersPerRun)

	if pacer.targetRate != DefaultTargetFPS {
		t.Fatalf("expected default target rate %d, got %d", DefaultTargetFPS, pacer.targetRate)
	}
	if pacer.interval != 0 {
		t.Fatalf("unexpected default interval: %v", pacer.interval)
	}
}

func TestRatePacerAllowsUncappedMode(t *testing.T) {
	pacer := newRatePacer(DefaultTargetFPS, DefaultMaxRendersPerRun)
	pacer.setTargetRate(0)

	if pacer.interval != 0 {
		t.Fatalf("expected uncapped interval 0, got %v", pacer.interval)
	}
	steps, first := pacer.steps(time.Unix(0, 0))
	if steps != 1 || first {
		t.Fatalf("expected one uncapped step, got steps=%d first=%v", steps, first)
	}
}

func TestRatePacerSkipsAndCatchesUpSteps(t *testing.T) {
	pacer := newRatePacer(30, 2)
	start := time.Unix(0, 0)

	steps, first := pacer.steps(start)
	if steps != 1 || !first {
		t.Fatalf("expected first step, got steps=%d first=%v", steps, first)
	}

	steps, first = pacer.steps(start.Add(pacer.interval / 2))
	if steps != 0 || first {
		t.Fatalf("expected no step before interval, got steps=%d first=%v", steps, first)
	}

	steps, first = pacer.steps(start.Add(2 * pacer.interval))
	if steps != 2 || first {
		t.Fatalf("expected two catch-up steps, got steps=%d first=%v", steps, first)
	}
}

func TestRatePacerCapsCatchUpSteps(t *testing.T) {
	pacer := newRatePacer(30, 1)
	start := time.Unix(0, 0)
	pacer.steps(start)

	steps, _ := pacer.steps(start.Add(10 * pacer.interval))
	if steps != 1 {
		t.Fatalf("expected capped catch-up step, got %d", steps)
	}
}

func TestRatePacerAcceptsSubMillisecondFrameJitter(t *testing.T) {
	pacer := newRatePacer(60, 1)
	start := time.Unix(0, 0)
	pacer.steps(start)

	steps, _ := pacer.steps(start.Add(pacer.interval - 500*time.Microsecond))
	if steps != 1 {
		t.Fatalf("expected near-deadline frame to render, got %d steps", steps)
	}
}

func TestTickClockFollowsDisplayCadence(t *testing.T) {
	const step = time.Second / 60
	for _, fps := range []int{24, 30, 60, 90, 120, 144, 165, 240} {
		var clock tickClock
		var last time.Duration
		ticks := 0
		for frame := 1; frame <= fps*5; frame++ {
			now := time.Duration(frame) * time.Second / time.Duration(fps)
			count := clock.steps(now-last, step, false)
			last = now
			ticks += count
			if fps <= 60 && 60%fps == 0 && count != 60/fps {
				t.Fatalf("%d Hz frame %d scheduled %d ticks", fps, frame, count)
			}
			if fps > 60 && count > 1 {
				t.Fatalf("%d Hz frame %d scheduled %d ticks", fps, frame, count)
			}
			if drift := (now - time.Duration(ticks)*step).Abs(); drift > step {
				t.Fatalf("%d Hz frame %d drift=%v", fps, frame, drift)
			}
		}
		if ticks != 300 {
			t.Fatalf("%d Hz over 5 s ran %d ticks", fps, ticks)
		}
	}
}

func TestTickClockSmoothsJitter(t *testing.T) {
	const step = time.Second / 60
	for _, ratio := range []int{1, 2, 3, 4} {
		var clock tickClock
		var last time.Duration
		var previousTick int
		var ticks int
		for i := 1; i <= ratio*300; i++ {
			jitter := [...]int{0, -1, 1, -1, 1}[i%5]
			now := time.Duration(i)*step/time.Duration(ratio) + time.Duration(jitter)*time.Millisecond
			n := clock.steps(now-last, step, false)
			last = now
			ticks += n
			if n > 0 {
				if i > ratio*15 && (n != 1 || i-previousTick != ratio) {
					t.Fatalf("%d Hz frame %d ran %d ticks, previous tick on frame %d", ratio*60, i, n, previousTick)
				}
				previousTick = i
			}
		}
		if ticks != 300 {
			t.Fatalf("ratio %d ran %d ticks", ratio, ticks)
		}
	}
}

func TestTickClockCatchUpIsBounded(t *testing.T) {
	for _, test := range []struct{ tps, want int }{{20, 5}, {60, 5}, {120, 10}, {240, 20}} {
		var clock tickClock
		step := time.Second / time.Duration(test.tps)
		if n := clock.steps(time.Hour, step, false); n != test.want {
			t.Fatalf("%d TPS after a stall ran %d ticks, want %d", test.tps, n, test.want)
		}
		if n := clock.steps(0, step, false); n != 0 {
			t.Fatalf("carried backlog of %d ticks", n)
		}
		if n := clock.steps(step, step, false); n != 1 {
			t.Fatalf("failed to recover from stall, ticks=%d", n)
		}
	}
}
