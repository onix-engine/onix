package rigby2d

import (
	"math"
	"slices"
)

type animationKey struct {
	clip *animation
	skin string
}

// AnimationBounds samples the base animation with the current skin, independent
// of overlays and transitions. It does not change playback or emit events.
func (p *Player) AnimationBounds() (minX, minY, maxX, maxY float32, valid bool) {
	e := p.Track(0)
	if e == nil {
		return p.Bounds()
	}
	k := animationKey{e.anim, p.skin}
	b, ok := p.boundsCache[k]
	if !ok {
		b = p.sampleBounds(e)
		if p.boundsCache == nil {
			p.boundsCache = make(map[animationKey]bounds)
		}
		p.boundsCache[k] = b
	}
	return b.x0, b.y0, b.x1, b.y1, b.valid
}

func (p *Player) sampleBounds(e *TrackEntry) bounds {
	// Include exact attachment changes, even if they fall between sample times.
	times := []float64{0, e.anim.duration}
	for _, t := range e.anim.timelines {
		for i := range t.keys {
			times = append(times, t.keys[i].time)
		}
	}
	slices.Sort(times)
	times = slices.Compact(times)
	sampler := NewPlayer(p.resource)
	sampler.skin = p.skin
	track := &TrackEntry{anim: e.anim, Speed: 1, Alpha: 1}
	sampler.tracks = []*TrackEntry{track}
	var box bounds
	sample := func(t float64) {
		dt := t - track.time
		track.time = t
		sampler.pose(dt)
		sampler.VisitGeometry(func(g Geometry) {
			for _, v := range g.Vertices {
				box.include(float32(v.X), float32(v.Y))
			}
		})
	}
	step := math.Max(1.0/60, e.anim.duration/3600)
	frame := 1
	for _, t := range times {
		for float64(frame)*step < t {
			sample(float64(frame) * step)
			frame++
		}
		sample(t)
		if float64(frame)*step == t {
			frame++
		}
	}
	return box
}
