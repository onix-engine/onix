//go:build !onix_release

package rigby2d

import (
	"bytes"
	_ "embed"
	"testing"
)

//go:embed resources/curve-3.8.json
var curveJSON []byte

//go:embed resources/curve-3.8.atlas
var curveAtlas []byte

func TestNormalizedCurveAndTrim(t *testing.T) {
	r, err := Load(curveJSON, curveAtlas, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPlayer(r)
	x0, y0, x1, y1, ok := p.Bounds()
	if !ok || x0 != -6 || x1 != 6 || y0 != -24 || y1 != -16 {
		t.Fatal(x0, y0, x1, y1, ok)
	}
	if err = p.SetAnimation("turn", false); err != nil {
		t.Fatal(err)
	}
	p.Update(.5)
	m, _ := p.BoneWorld("child")
	near(t, m.axis().angle(), 20)
	near(t, m.Y, 20)
	p.VisitGeometry(func(g Geometry) {
		near(t, g.Vertices[0].U, 8./64)
		near(t, g.Vertices[0].V, 16./64)
	})
}

func TestInvalidReferences(t *testing.T) {
	for _, pair := range [][2]string{
		{`"parent":"arm"`, `"parent":"missing"`},
		{`"triangles":[0,1,2]`, `"triangles":[0,1,6]`},
		{`"source":"cloth"`, `"source":"bad"`},
		{`"offset":4`, `"offset":100`},
		{`"offset":-1`, `"offset":-2`},
		{`"vertices":[1,0,`, `"vertices":[1,8,`},
	} {
		data := bytes.Replace(sampleJSON, []byte(pair[0]), []byte(pair[1]), 1)
		if _, err := Load(data, nil, nil); err == nil {
			t.Fatalf("accepted %s", pair[1])
		}
	}
}
