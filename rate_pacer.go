package onix

import (
	"time"

	"github.com/onix-engine/onix/window"
)

const ratePacerTolerance = time.Millisecond

const (
	DefaultTargetFPS        = window.DefaultTargetFPS
	DefaultTargetTPS        = 60
	DefaultMaxRendersPerRun = 1
)

// tickClock tracks the difference between wall time and executed ticks. A
// negative balance means the nearest tick ran slightly ahead of its deadline.
type tickClock struct {
	balance         time.Duration
	interval        time.Duration
	samples         int
	framesSinceTick int
}

func (c *tickClock) steps(delta, step time.Duration, force bool) int {
	if step <= 0 {
		return 0
	}
	const catchUpTicks = 5
	limit := max(catchUpTicks*step, catchUpTicks*time.Second/60)
	delta = max(0, delta)
	c.balance += min(delta, limit-c.balance)
	count := max(0, int((c.balance+step/2)/step))

	// Reject stalls and zero-duration callbacks from the interval estimate.
	if delta > 0 && delta <= limit {
		count = c.smooth(delta, step, count)
	}
	if count == 0 && force {
		// The first layout and a resized viewport must be updated before
		// drawing. Account for the forced tick without creating time debt.
		c.balance = 0
		count = 1
	} else {
		c.balance -= time.Duration(count) * step
	}
	if count == 0 {
		c.framesSinceTick++
	} else {
		c.framesSinceTick = 0
	}
	return count
}

// Smooth common display ratios while keeping drift within one tick.
func (c *tickClock) smooth(delta, step time.Duration, count int) int {
	c.samples = min(8, c.samples+1)
	c.interval += (delta - c.interval) / time.Duration(c.samples)
	if c.samples < 3 || (delta-c.interval).Abs() >= c.interval/2 {
		return count
	}
	// A frame normally spans a whole number of ticks, e.g. 30 Hz at 60 TPS.
	ticks := (c.interval + step/2) / step
	if ticks > 0 && (c.interval-ticks*step).Abs() < step/16 && (c.balance-ticks*step).Abs() < step {
		return int(ticks)
	}
	// A tick normally spans two to four frames, e.g. 120 Hz at 60 TPS.
	frames := (step + c.interval/2) / c.interval
	if frames < 2 || frames > 4 || (step-frames*c.interval).Abs() >= step/16 {
		return count
	}
	ticks = 0
	if c.framesSinceTick+1 >= int(frames) {
		ticks = 1
	}
	if (c.balance - ticks*step).Abs() < step/2+c.interval/2 {
		return int(ticks)
	}
	return count
}

type ratePacer struct {
	next       time.Time
	targetRate int
	interval   time.Duration
	maxSteps   int
	started    bool
}

func newRatePacer(targetRate int, maxSteps int) ratePacer {
	pacer := ratePacer{maxSteps: maxSteps}
	pacer.setTargetRate(targetRate)
	return pacer
}

func (p *ratePacer) setTargetRate(rate int) {
	if rate < 0 {
		rate = 0
	}
	p.targetRate = rate
	p.started = false
	p.next = time.Time{}
	if rate == 0 {
		p.interval = 0
		return
	}
	p.interval = time.Second / time.Duration(rate)
}

func (p *ratePacer) steps(now time.Time) (int, bool) {
	if p == nil || p.interval <= 0 {
		return 1, false
	}
	if p.maxSteps <= 0 {
		p.maxSteps = 1
	}
	if !p.started {
		p.started = true
		p.next = now.Add(p.interval)
		return 1, true
	}
	tolerance := min(p.interval/16, ratePacerTolerance)
	if wechatFrameLoop {
		// Accept ordinary RAF jitter without also accepting the intervening
		// callbacks on a 120 Hz display.
		tolerance = min(p.interval/4, 4*time.Millisecond)
	}
	deadline := now.Add(tolerance)
	if deadline.Before(p.next) {
		return 0, false
	}
	steps := 0
	for !p.next.After(deadline) && steps < p.maxSteps {
		steps++
		p.next = p.next.Add(p.interval)
	}
	if steps == p.maxSteps && !p.next.After(now) {
		p.next = now.Add(p.interval)
	}
	return steps, false
}
