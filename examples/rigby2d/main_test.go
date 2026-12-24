package main

import (
	"testing"

	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/rigby2d"
)

func TestDemo(t *testing.T) {
	var d demo
	t.Cleanup(d.dispose)
	if err := d.load(); err != nil {
		t.Fatal(err)
	}
	s := input.NewState()
	frame := func(dt float32) {
		t.Helper()
		if err := d.update(s, dt); err != nil {
			t.Fatal(err)
		}
		s.EndFrame()
	}
	p := d.player
	for _, j := range joints {
		if _, ok := p.BoneWorld(j.bone); !ok {
			t.Fatalf("missing overlay bone %q", j.bone)
		}
	}
	blink := p.Track(1)
	if p.Track(0).Name() != "wave" || blink.Name() != "blink" {
		t.Fatal("expected wave with independent blink")
	}
	rest, _ := p.BoneWorld("handR")
	frame(.6)
	raised, _ := p.BoneWorld("handR")
	if raised.Y <= rest.Y {
		t.Fatal("wave did not raise the right hand")
	}
	frame(1.9)
	if e := p.Track(0); e.Name() != "hover" || !e.Looping() || p.Track(1) != blink || blink.Time() != 2.5 {
		t.Fatal("wave should return to hover without restarting blink")
	}

	s.PressKey(input.KeySpace)
	frame(1)
	if !d.paused || blink.Time() != 2.5 {
		t.Fatal("pause advanced the animation")
	}
	s.PressKey(input.KeyPeriod)
	frame(1)
	if blink.Time() != float32(2.5+1.0/60) {
		t.Fatal("expected a single step of 1/60 s")
	}
	s.PressMouse(input.MouseLeft, 800, 48)
	frame(0)
	s.ReleaseMouse(input.MouseLeft, 800, 48)
	s.PressKey(input.KeyB)
	frame(0)
	if !d.paused || !d.bones || p.Skin() != "nova" {
		t.Fatal("skin and bone controls should work while paused")
	}
	var head string
	p.VisitGeometry(func(g rigby2d.Geometry) {
		if g.Slot == "head" && g.Texture == d.parts && len(g.Indices) > 0 {
			head = g.Image
		}
	})
	if head != "nova_head" {
		t.Fatalf("unexpected head texture region %q", head)
	}
	s.PressMouse(input.MouseLeft, 700, 668)
	frame(.75)
	body, _ := p.BoneWorld("body")
	if d.paused || p.Track(0).Name() != "boost" || body.Y <= 0 {
		t.Fatal("boost should resume playback and lift the body")
	}
	frame(1.75)
	if p.Track(0).Name() != "hover" || p.Track(1) != blink {
		t.Fatal("boost should return to hover and preserve blink")
	}
}
