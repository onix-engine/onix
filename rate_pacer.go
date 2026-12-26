package onix

import "time"

const ratePacerTolerance = time.Millisecond

const (
	DefaultTargetFPS        = 30
	DefaultTargetTPS        = 64
	DefaultMaxFrameDelta    = 250 * time.Millisecond
	DefaultMaxRendersPerRun = 1
)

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
