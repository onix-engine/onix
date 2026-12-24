package main

import (
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
)

type button struct {
	clip       string
	key        input.KeyCode
	x, y, w, h float32
}

const (
	skinButton  = 3
	bonesButton = 4
	pauseButton = 5
)

var buttons = [...]button{
	{"hover", input.KeyNum1, 307, 642, 146, 52},
	{"wave", input.KeyNum2, 467, 642, 146, 52},
	{"boost", input.KeyNum3, 627, 642, 146, 52},
	{"", input.KeyS, 758, 25, 108, 48},
	{"", input.KeyB, 878, 25, 108, 48},
	{"", input.KeySpace, 998, 25, 48, 48},
}

func (b button) contains(x, y float32) bool {
	return x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h
}

// The controls sheet has two rows at 2x resolution, plus bone and joint markers.
func uv(x, y, w, h float32) [6]float32 {
	return [6]float32{w / 912, 0, x / 912, 0, h / 120, y / 120}
}

func (d *demo) drawOverlay(c *graphics.Canvas2D) {
	c.BindTexture(d.ui)
	if d.bones {
		d.drawBones(c)
	}
	clip := d.player.Track(0).Name()
	for i, b := range buttons {
		active := b.clip == clip
		switch i {
		case skinButton:
			active = d.player.Skin() == "nova"
		case bonesButton:
			active = d.bones
		case pauseButton:
			active = d.paused
		}
		row := float32(2)
		if active {
			row += 60
		}
		c.DrawTintedAffine([6]float32{b.w, 0, b.x, 0, b.h, b.y}, uv(float32(i*152+3), row, b.w, b.h), graphics.White, 1, [4][4]float32{})
	}
}

// Each marker is a point in a bone's local Y-up coordinates. The parent
// indices describe just the visible chains, excluding the shadow and effects.
var joints = [...]struct {
	bone   string
	parent int
	y      float64
}{
	{"body", -1, 0},
	{"head", 0, 0},
	{"antenna", 1, 64},
	{"earL", 1, 74}, {"earR", 1, 74},
	{"armL", 0, 0}, {"elbowL", 5, 0}, {"handL", 6, -24},
	{"armR", 0, 0}, {"elbowR", 8, 0}, {"handR", 9, -24},
	{"podL", 0, -38}, {"podR", 0, -38}, {"jet", 0, -32},
}

func (d *demo) drawBones(c *graphics.Canvas2D) {
	var points [len(joints)][2]float32
	for i, j := range joints {
		m, _ := d.player.BoneWorld(j.bone)
		x, y := m.Apply(0, j.y)
		to := [2]float32{originX + float32(x), originY - float32(y)}
		points[i] = to
		if j.parent < 0 {
			continue
		}
		from := points[j.parent]
		dx, dy := to[0]-from[0], to[1]-from[1]
		// Map the horizontal bone marker onto the segment between joints.
		model := [6]float32{dx, -dy * .16, from[0] + dy*.08, dy, dx * .16, from[1] - dx*.08}
		c.DrawTintedAffine(model, uv(848, 25, 60, 10), graphics.White, 1, [4][4]float32{})
	}
	for _, p := range points {
		c.DrawTintedAffine([6]float32{16, 0, p[0] - 8, 0, 16, p[1] - 8}, uv(856, 82, 16, 16), graphics.White, 1, [4][4]float32{})
	}
}
