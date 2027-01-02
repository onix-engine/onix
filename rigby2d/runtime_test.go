package rigby2d

import (
	_ "embed"
	"image"
	"math"
	"slices"
	"testing"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/rendertest"
	"github.com/onix-engine/onix/internal/sourcejson"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
)

//go:embed resources/sample.skel
var sampleBinary []byte

//go:embed resources/sample.json
var sampleJSON []byte

//go:embed resources/sample.atlas
var sampleAtlas []byte

func loadSample(t testing.TB, data []byte) *Resource {
	t.Helper()
	r, err := Load(data, sampleAtlas, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func near(t *testing.T, got, want float64) {
	t.Helper()
	if !finite(got) || math.Abs(got-want) > 1e-5 {
		t.Fatalf("got %.10g, want %.10g", got, want)
	}
}

func TestRigbyExport(t *testing.T) {
	cases := map[string][]byte{"binary": sampleBinary}
	if sourcejson.Enabled {
		cases["json"] = sampleJSON
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			r := loadSample(t, data)
			if !slices.Equal(r.Bones(), []string{"root", "arm", "hand"}) || !slices.Equal(r.Skins(), []string{"default", "gold"}) || !slices.Equal(r.Animations(), []string{"hide", "move", "rest"}) {
				t.Fatal("incorrect names")
			}
			p, other := NewPlayer(r), NewPlayer(r)
			if err := p.SetAnimation("move", false); err != nil {
				t.Fatal(err)
			}
			if err := p.SetSkin("gold"); err != nil {
				t.Fatal(err)
			}
			p.Update(.25)
			arm, _ := p.BoneWorld("arm")
			near(t, arm.A, 1)
			p.Update(.25)
			hand, ok := p.BoneTransform("hand")
			if !ok {
				t.Fatal("missing hand")
			}
			near(t, float64(hand.X), 11)
			near(t, float64(hand.Y), -7)
			near(t, float64(hand.Rotation), -math.Pi/2)
			var names []string
			p.VisitGeometry(func(g Geometry) {
				names = append(names, g.Image)
				switch g.Slot {
				case "patch":
					near(t, g.Vertices[1].X, 10.5)
					near(t, g.Vertices[1].Y, -2)
					near(t, g.Vertices[0].U, .5)
					near(t, float64(g.Light[1]), .5)
					near(t, float64(g.Dark[2]), .5)
				case "lamp":
					if !g.Page.PMA || g.Page.Name != "second.png" || g.Blend != render.MeshBlendAdditive {
						t.Fatal("atlas page or blend lost")
					}
					v := g.Vertices[0]
					near(t, v.X, 7)
					near(t, v.Y, 1)
					near(t, v.U, .2)
					near(t, v.V, .22)
				}
			})
			if !slices.Equal(names, []string{"gold", "bulb02"}) {
				t.Fatal(names)
			}
			names = names[:0]
			p.Update(.25)
			p.VisitGeometry(func(g Geometry) { names = append(names, g.Slot) })
			if !slices.Equal(names, []string{"lamp", "patch"}) {
				t.Fatal(names)
			}
			orig, _ := other.BoneWorld("hand")
			if orig.X != 15 || other.Skin() != "default" || other.Track(0) != nil {
				t.Fatal("players shared mutable pose")
			}
			if err := p.SetSkin("bad"); err == nil || p.Skin() != "gold" {
				t.Fatal("failed skin change modified player")
			}
			if err := p.SetAnimation("bad", true); err == nil || p.Track(0).Name() != "move" {
				t.Fatal("failed play modified player")
			}
			p.Update(1)
			if !p.AnimationComplete() || p.AnimationDuration() != 1 {
				t.Fatal("completion")
			}
			p.Stop()
			if p.Track(0) != nil {
				t.Fatal("track still playing")
			}
		})
	}
}

func TestLayerMixQueueAndEvents(t *testing.T) {
	p := NewPlayer(loadSample(t, sampleBinary))
	var seen []Notification
	p.OnEvent = func(n Notification) { seen = append(seen, n) }
	if err := p.SetAnimation("move", true); err != nil {
		t.Fatal(err)
	}
	p.Update(0)
	p.Update(0)
	p.Update(2.25)
	var kinds []EventKind
	for _, e := range seen {
		kinds = append(kinds, e.Kind)
	}
	if !slices.Equal(kinds, []EventKind{Start, KeyEvent, KeyEvent, Complete, KeyEvent, KeyEvent, Complete, KeyEvent}) {
		t.Fatal(kinds)
	}
	if seen[1].Event.Int != 7 || seen[1].Event.String != "default" || seen[2].Event.Int != 0 || seen[2].Event.String != "end" || seen[7].Event.Loop != 2 {
		t.Fatal(seen)
	}
	if _, err := p.Play(2, "rest", true, 0); err != nil {
		t.Fatal(err)
	}
	p.Track(2).Alpha = .5
	p.Update(0)
	m, _ := p.BoneWorld("arm")
	near(t, m.axis().angle(), 15)
	p.ClearTrack(2)
	if err := p.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Queue(0, "rest", false, .5, -1); err != nil {
		t.Fatal(err)
	}
	p.Update(.75)
	m, _ = p.BoneWorld("arm")
	near(t, m.axis().angle(), 82.5)
	if p.Track(0).Name() != "rest" || p.AnimationTime() != .25 {
		t.Fatal("queued animation lost overshoot")
	}
	p.Update(.25)
	m, _ = p.BoneWorld("arm")
	near(t, m.axis().angle(), 30)
	p.OnEvent = func(n Notification) {
		if n.Kind == Complete {
			p.Stop()
		}
	}
	p.Update(.5)
	if p.Track(0) != nil {
		t.Fatal("completion callback could not stop playback")
	}
}

func TestClipAreaAndUV(t *testing.T) {
	polygon := []point{{1, 1}, {1, 3}, {2, 3}, {2, 2}, {3, 2}, {3, 1}}
	quad := []Vertex{{0, 0, 0, 0}, {4, 0, 1, 0}, {4, -4, 1, 1}, {0, -4, 0, 1}}
	var clip clipper
	for _, inverse := range []bool{false, true} {
		clip.begin(polygon, inverse)
		v, idx := clip.apply(quad, quadIndices[:])
		area := 0.
		for i := 0; i < len(idx); i += 3 {
			a, b, c := v[idx[i]], v[idx[i+1]], v[idx[i+2]]
			area += math.Abs((b.X-a.X)*(c.Y-a.Y)-(c.X-a.X)*(b.Y-a.Y)) * .5
		}
		for _, q := range v {
			near(t, q.U, q.X/4)
			near(t, q.V, -q.Y/4)
		}
		if inverse {
			near(t, area, 13)
		} else {
			near(t, area, 3)
		}
	}
}

type textureDriver struct {
	render.Driver
	next uint32
}

func (d *textureDriver) CreateTexture(render.TextureDescriptor, []byte) (render.TextureHandle, error) {
	d.next++
	return render.NewHandle[render.TextureResource](d.next, 1), nil
}
func (*textureDriver) DestroyTexture(render.TextureHandle) error { return nil }
func (*textureDriver) Destroy()                                  {}

func TestSharedMeshBatch(t *testing.T) {
	d := &textureDriver{}
	device := rendertest.Activate(t, d)
	pages := make(map[string]*graphics.Texture)
	for _, name := range []string{"first.png", "second.png"} {
		tex := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, 100, 100)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault, PremultiplyAlpha: name == "second.png"})
		t.Cleanup(func() { _ = tex.Dispose() })
		pages[name] = tex
	}
	r, err := Load(sampleBinary, sampleAtlas, pages)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPlayer(r)
	unit := mgl32.Ident4()
	var batch render.MeshBatch3D
	if err = p.SetAnimation("move", true); err != nil {
		t.Fatal(err)
	}
	frame := func() {
		p.Update(.03125)
		_, _, _, _, _, err = p.MeshBatchInto(device, &batch, unit, unit)
		if err != nil {
			t.Fatal(err)
		}
	}
	frame()
	if len(batch.Draws) != 2 || len(batch.Instances) != 2 || len(batch.Vertices) != 7 || len(batch.Indices) != 9 || d.next != 2 {
		t.Fatal("invalid mesh batch")
	}
	if batch.Draws[1].Texture == batch.Draws[0].Texture || batch.Draws[1].BlendMode != render.MeshBlendAdditive || batch.Instances[1].Custom[0][3] != 1 {
		t.Fatal("page binding")
	}
	if n := testing.AllocsPerRun(100, frame); n != 0 {
		t.Fatalf("warm update and mesh batch: %v allocations", n)
	}
	if err = p.SetAnimation("hide", false); err != nil {
		t.Fatal(err)
	}
	p.Update(.5)
	frame()
	x0, _, _, _, valid, err := p.AppendMeshBatchInto(device, &batch, unit, mgl32.Translate3D(50, 30, 0))
	if !valid || err != nil || x0 != 0 || len(batch.Draws) != 1 || len(batch.Instances) != 1 || len(batch.Vertices) != 6 || batch.Vertices[3].Position[0] != 50 || batch.Indices[3] != 3 {
		t.Fatal("append failed", err)
	}
	for _, index := range batch.Indices {
		if int(index) >= len(batch.Vertices) {
			t.Fatal(index)
		}
	}
}

func TestRejectInvalidData(t *testing.T) {
	for i := range sampleBinary {
		if _, err := Load(sampleBinary[:i], nil, nil); err == nil {
			t.Fatalf("accepted truncated binary at byte %d", i)
		}
	}
	if _, err := Load(sampleBinary, []byte("bad.png\nsize: 10,20\nregion\nbounds: 1,2"), nil); err == nil {
		t.Fatal("accepted incomplete bounds")
	}
	if _, err := Load(sampleBinary, sampleAtlas, map[string]*graphics.Texture{}); err == nil {
		t.Fatal("missing textures")
	}
}

func FuzzLoad(f *testing.F) {
	f.Add(sampleBinary)
	f.Add(sampleJSON)
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := Load(data, nil, nil)
		if err != nil {
			return
		}
		p := NewPlayer(r)
		for _, name := range r.Animations() {
			_ = p.SetAnimation(name, true)
			p.Update(.125)
			p.Bounds()
		}
	})
}

func BenchmarkUpdateGeometry(b *testing.B) {
	p := NewPlayer(loadSample(b, sampleBinary))
	if err := p.SetAnimation("move", true); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		p.Update(1.0 / 60)
		p.VisitGeometry(func(Geometry) {})
	}
}
func TestRestoreTracks(t *testing.T) {
	r := loadSample(t, sampleBinary)
	p := NewPlayer(r)
	if _, err := p.Play(1, "move", true, 0); err != nil {
		t.Fatal(err)
	}
	q, err := p.Queue(1, "rest", false, .25, -1)
	if err != nil {
		t.Fatal(err)
	}
	q.Speed = .5
	p.Update(.5)
	snap := p.SnapshotTracks()
	other := NewPlayer(r)
	if err := other.RestoreTracks(snap); err != nil {
		t.Fatal(err)
	}
	snap[0].Queue[0].Name = "bad"
	if err := other.RestoreTracks(snap); err == nil {
		t.Fatal("accepted missing queued animation")
	}
	for range 12 {
		p.Update(.0625)
		other.Update(.0625)
		a, _ := p.BoneWorld("hand")
		b, _ := other.BoneWorld("hand")
		if a != b {
			t.Fatal(a, b)
		}
	}
	if e := other.Track(1); e.Name() != "rest" || e.Speed != .5 {
		t.Fatal("lost queue settings")
	}
}

type canvasDriver struct {
	textureDriver
	draws int
	model [16]float32
}

func (*canvasDriver) BeginFrame(render.Color) error    { return nil }
func (*canvasDriver) SetBlend(render.BlendState) error { return nil }
func (*canvasDriver) CreateMesh([]render.Vertex3D, []uint32) (render.MeshHandle, error) {
	return render.MeshHandle{}, nil
}
func (*canvasDriver) DestroyMesh(render.MeshHandle) error { return nil }
func (d *canvasDriver) DrawMeshes(batch render.MeshBatch3D) error {
	d.draws += len(batch.Draws)
	d.model = batch.Instances[0].Model
	return nil
}

func TestPageLoaderAndCanvas(t *testing.T) {
	d := &canvasDriver{}
	device := rendertest.Activate(t, d)
	calls := 0
	r, err := LoadWithTextures(sampleBinary, sampleAtlas, func(page Page) (*graphics.Texture, error) {
		calls++
		if page.Width != 100 || page.Height != 100 || page.PMA != (page.Name == "second.png") {
			t.Fatal(page)
		}
		tex := graphics.TextureFromImage(image.NewRGBA(image.Rect(0, 0, page.Width, page.Height)), graphics.TextureOptions{Usage: graphics.ResourceUsageDefault, PremultiplyAlpha: page.PMA})
		t.Cleanup(func() { _ = tex.Dispose() })
		return tex, nil
	})
	if err != nil || calls != 2 {
		t.Fatal(calls, err)
	}
	canvas := graphics.NewCanvas2D(device, 500, 500)
	canvas.SetViewMatrix(mgl32.Translate3D(1, 2, 0))
	p := NewPlayer(r)
	if err = p.Draw(canvas, mgl32.Translate3D(8, 9, 0)); err != nil {
		t.Fatal(err)
	}
	if err = canvas.FinishFrame(); err != nil {
		t.Fatal(err)
	}
	if d.draws != 2 || d.model != mgl32.Translate3D(9, 11, 0) {
		t.Fatal("canvas draw did not use current view")
	}
}

func TestBaseAnimationBoundsAndOverlayPlayback(t *testing.T) {
	p := NewPlayer(loadSample(t, sampleBinary))
	if p.Playing() {
		t.Fatal("setup pose should be idle")
	}
	if err := p.SetAnimation("move", false); err != nil {
		t.Fatal(err)
	}
	p.Update(.25)
	before, _ := p.BoneWorld("hand")
	p.OnEvent = func(Notification) { t.Fatal("sampling emitted events") }
	x0, y0, x1, y1, ok := p.AnimationBounds()
	after, _ := p.BoneWorld("hand")
	if !ok || before != after || p.AnimationTime() != .25 {
		t.Fatal("sampling changed the player")
	}
	p.OnEvent = nil
	for range 45 {
		p.Update(1. / 60)
		a, b, c, d, valid := p.Bounds()
		if valid && (a < x0-.001 || b < y0-.001 || c > x1+.001 || d > y1+.001) {
			t.Fatal("animation outside sampled bounds", a, b, c, d)
		}
	}
	if p.Playing() {
		t.Fatal("complete animation should be idle")
	}
	if _, err := p.Play(1, "rest", true, 0); err != nil {
		t.Fatal(err)
	}
	if !p.Playing() {
		t.Fatal("an overlay is still playing")
	}
	if n := testing.AllocsPerRun(100, func() { p.AnimationBounds() }); n != 0 {
		t.Fatalf("cached bounds allocated %g times", n)
	}
	p.Speed = 0
	if p.Playing() {
		t.Fatal("paused player should be idle")
	}
}

func TestCompileRegionSequenceNamesAndUVs(t *testing.T) {
	for _, tc := range []struct {
		want          []string
		start, digits int
	}{
		{[]string{"a-01", "a000", "a001"}, -1, 3},
		{[]string{"a99", "a100"}, 99, 2},
		{[]string{"a0", "a1"}, 0, 0},
	} {
		at := atlas{atlasData: atlasData{Pages: []Page{{Name: "page", Width: 64, Height: 16}}, Regions: make(map[string]region)}}
		for i, name := range tc.want {
			at.Regions[name] = region{X: float64(i * 16), W: 16, H: 16, OW: 16, OH: 16}
		}
		src := &attachmentFile{Path: "a", Sequence: &sequenceFile{Start: &tc.start, Digits: tc.digits, Count: len(tc.want)}}
		a := attachment{kind: "region"}
		if err := a.compileFrames(at, src); err != nil {
			t.Fatal(err)
		}
		for i, name := range tc.want {
			frame := &a.frames[i]
			if frame.name != name || len(frame.uv) != 4 || frame.uv[0].x != float64(i)/4 {
				t.Fatalf("frame %d has name %q and UVs %v", i, frame.name, frame.uv)
			}
		}
	}
}
