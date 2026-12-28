package project

import (
	"github.com/onix-engine/onix/scene"
)

type SpriteTrailSpec struct {
	Lifetime    float32 `json:"lifetime,omitempty"`
	Interval    float32 `json:"interval,omitempty"`
	MinDistance float32 `json:"minDistance,omitempty"`
	AlphaStart  float32 `json:"alphaStart,omitempty"`
	AlphaEnd    float32 `json:"alphaEnd,omitempty"`
	MaxSamples  int     `json:"maxSamples,omitempty"`
}

func (s SpriteTrailSpec) component() scene.SpriteTrail2D {
	trail := scene.NewSpriteTrail2D()
	if s.Lifetime > 0 {
		trail.Lifetime = s.Lifetime
	}
	if s.Interval > 0 {
		trail.Interval = s.Interval
	}
	if s.MinDistance > 0 {
		trail.MinDistance = s.MinDistance
	}
	if s.AlphaStart > 0 {
		trail.AlphaStart = s.AlphaStart
	}
	trail.AlphaEnd = s.AlphaEnd
	if s.MaxSamples > 0 {
		trail.MaxSamples = s.MaxSamples
		trail.Reserve(s.MaxSamples)
	}
	return trail
}
