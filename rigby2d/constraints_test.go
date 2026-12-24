package rigby2d

import (
	_ "embed"
	"math"
	"testing"

	"github.com/onix-engine/onix/internal/sourcejson"
)

//go:embed resources/constraints.json
var constraintsJSON []byte

//go:embed resources/constraints.skel
var constraintsBinary []byte

//go:embed resources/sample-4.2.skel
var binary42 []byte

func TestBinary42(t *testing.T) {
	r, err := Load(binary42, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPlayer(r)
	if err = p.SetAnimation("walk", false); err != nil {
		t.Fatal(err)
	}
	p.Update(.375)
	// Evaluated with Rigby2D's JS core on its 4.2 test skeleton.
	m, _ := p.BoneWorld("upper")
	near(t, m.A, .7127791317480383)
	near(t, m.B, -.7013885580364942)
	seen := false
	p.VisitGeometry(func(g Geometry) {
		if g.Slot == "leg" {
			seen = true
			near(t, g.Vertices[1].X, 42.836564154268274)
			near(t, g.Vertices[1].Y, -65.34403451441085)
		}
	})
	if !seen {
		t.Fatal("missing leg mesh")
	}
}

func TestConstraintOrderAndClipping(t *testing.T) {
	cases := map[string][]byte{"binary": constraintsBinary}
	if sourcejson.Enabled {
		cases["json"] = constraintsJSON
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := Load(data, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			p := NewPlayer(r)
			if err = p.SetAnimation("slide", true); err != nil {
				t.Fatal(err)
			}
			p.Update(.5)
			lower, _ := p.BoneWorld("lower")
			x, y := lower.Apply(10, 0)
			near(t, x, 12.5)
			near(t, y, 10)
			follower, _ := p.BoneWorld("copy")
			near(t, follower.Y, 25)
			rail, _ := p.BoneWorld("rail")
			near(t, rail.X, 22.5)
			near(t, rail.Y, 2)
			dial, _ := p.BoneWorld("dial")
			near(t, dial.axis().angle(), 90*.625*.75)
			spring, _ := p.BoneWorld("spring")
			if spring.X <= 0 || spring.B >= 0 {
				t.Fatal("physics did not move bone", spring)
			}
			p.ResetPhysics()
			spring, _ = p.BoneWorld("spring")
			near(t, spring.X, 0)
			near(t, spring.B, 0)
			area := 0.
			p.VisitGeometry(func(g Geometry) {
				for j := 0; j < len(g.Indices); j += 3 {
					a, b, c := g.Vertices[g.Indices[j]], g.Vertices[g.Indices[j+1]], g.Vertices[g.Indices[j+2]]
					area += math.Abs((b.X-a.X)*(c.Y-a.Y)-(b.Y-a.Y)*(c.X-a.X)) * .5
				}
			})
			near(t, area, 12)
			if n := testing.AllocsPerRun(100, func() { p.Update(1.0 / 60); p.Bounds() }); n != 0 {
				t.Fatalf("warm constrained pose: %v allocations", n)
			}
		})
	}
}

func TestIKWithUnequalParentScales(t *testing.T) {
	r, err := Load(constraintsBinary, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, scale := range []float64{.8, 1.6, -2} {
		r.setup[r.bones["upper"]].v[sx] = scale
		p := NewPlayer(r)
		lower, _ := p.BoneWorld("lower")
		x, y := lower.Apply(10, 0)
		near(t, x, 10)
		near(t, y, 10)
	}
}
