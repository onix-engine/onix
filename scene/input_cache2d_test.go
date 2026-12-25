package scene

import (
	"math"
	"testing"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/mgl32"
)

func TestInputPickCacheRefresh(t *testing.T) {
	world := ecs.NewWorld()
	camera := spawnInputCameraForTest(t, world, 200, 100)
	parents := world.NewSpawner1[Activity]()
	parent := parents.Spawn(Activity{Active: true})
	spawner := world.NewSpawner4[InputTarget2D, UIGlobalTransform, Visibility, Parent]()
	entity := spawner.Spawn(InputTarget2D{Width: 20, Height: 20}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, Parent{Entity: parent})
	cache := world.ScopeValue[inputPickCache2D, inputPickCache2D]()
	if !cache.refresh(world, 0, 0) || len(cache.targets) != 1 {
		t.Fatal("initial pick snapshot missing")
	}
	generation := cache.generation
	if cache.refresh(world, entity, camera) || cache.generation != generation || cache.lookup.camera == nil {
		t.Fatal("capture lookup rebuilt unchanged geometry or missed the target")
	}
	// Access to unrelated state does not require another geometry snapshot.
	states := world.NewSpawner1[InputState2D]()
	states.Spawn(InputState2D{})
	if cache.refresh(world, entity, camera) {
		t.Fatal("unrelated component invalidated geometry")
	}
	if allocations := testing.AllocsPerRun(20, func() { cache.refresh(world, entity, camera) }); allocations != 0 {
		t.Fatalf("stable picking allocated %v times", allocations)
	}
	// All changes occur without advancing the ECS tick.
	world.GetMut[UIGlobalTransform](entity).Matrix[12] = 50
	if !cache.refresh(world, entity, camera) || inputTargetContains2D(&cache.targets[0], 0, 0) || !inputTargetContains2D(&cache.targets[0], 50, 0) {
		t.Fatal("same-tick target movement did not refresh geometry")
	}
	world.GetMut[GlobalTransform](camera).Matrix[12] = 100
	if !cache.refresh(world, entity, camera) || cache.cameras[0].Transform.Matrix[12] != 100 {
		t.Fatal("same-tick camera movement did not refresh geometry")
	}
	world.GetMut[Activity](parent).Active = false
	if !cache.refresh(world, entity, camera) || len(cache.targets) != 0 || cache.lookup.camera != nil {
		t.Fatal("inactive parent retained an input target")
	}
	world.GetMut[Activity](parent).Active = true
	if !cache.refresh(world, entity, camera) || len(cache.targets) != 1 {
		t.Fatal("reactivated parent did not restore its input target")
	}
	world.Remove[InputTarget2D](entity)
	if !cache.refresh(world, entity, camera) || len(cache.targets) != 0 {
		t.Fatal("removed target retained")
	}
	world.Despawn(entity)
	replacement := spawner.Spawn(InputTarget2D{Width: 40, Height: 40}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true}, Parent{Entity: parent})
	if !cache.refresh(world, replacement, camera) || len(cache.targets) != 1 || cache.targets[0].entity != replacement || cache.targets[0].width != 40 {
		t.Fatal("entity replacement retained stale geometry")
	}
}

func TestInputPickCacheScopes(t *testing.T) {
	world := ecs.NewWorld()
	camera := spawnInputCameraForTest(t, world, 200, 100)
	spawner := world.NewSpawner3[InputTarget2D, UIGlobalTransform, Visibility]()
	first := spawner.Spawn(InputTarget2D{Width: 20, Height: 20}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true})
	second := spawner.Spawn(InputTarget2D{Width: 40, Height: 40}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true})
	var scopes [2]ecs.QueryScope
	scopes[0].Reset([]ecs.Entity{camera, first})
	scopes[1].Reset([]ecs.Entity{camera, second})
	var caches [2]*inputPickCache2D
	for i := range scopes {
		world.SetQueryScope(&scopes[i])
		caches[i] = world.ScopeValue[inputPickCache2D, inputPickCache2D]()
		caches[i].refresh(world, 0, 0)
		if len(caches[i].targets) != 1 {
			t.Fatal("scope included another scope's target")
		}
	}
	world.SetQueryScope(&scopes[0])
	if caches[0] == caches[1] || caches[0].refresh(world, 0, 0) || caches[0].targets[0].entity != first {
		t.Fatal("switching scopes discarded the original snapshot")
	}
	scopes[0].Reset([]ecs.Entity{camera, second})
	if !caches[0].refresh(world, 0, 0) || caches[0].targets[0].entity != second {
		t.Fatal("scope reset retained old targets")
	}
}

func TestInputPickCacheSpriteBounds(t *testing.T) {
	world := ecs.NewWorld()
	spawnInputCameraForTest(t, world, 200, 100)
	spawn := world.NewSpawner3[InputTarget2D, UIGlobalTransform, Visibility]()
	button := spawn.Spawn(InputTarget2D{Width: 30, Height: 15}, UIGlobalTransform{Matrix: mgl32.Ident4()}, Visibility{Visible: true})
	cache := world.ScopeValue[inputPickCache2D, inputPickCache2D]()
	check := func(width float32, changed bool) {
		t.Helper()
		if cache.refresh(world, 0, 0) != changed {
			t.Fatalf("expected cache change=%v at width %g", changed, width)
		}
		if width == 0 && len(cache.targets) != 0 || width > 0 && (len(cache.targets) != 1 || cache.targets[0].width != width) {
			t.Fatalf("expected width %g, targets=%v", width, cache.targets)
		}
	}
	check(30, true)
	if err := world.Insert(button, Sprite2D{Width: 50, Height: 20, Alpha: 1}); err != nil {
		t.Fatal(err)
	}
	check(30, false)
	world.GetMut[Sprite2D](button).Alpha = .5
	check(30, false)
	world.GetMut[InputTarget2D](button).Height = 0
	check(50, true)
	world.GetMut[Sprite2D](button).Width = 60
	check(60, true)
	world.Remove[Sprite2D](button)
	check(0, true)
	if err := world.Insert(button, SpriteLayers2D{Layers: []SpriteLayer2D{{Visible: true, Sprite: Sprite2D{Width: 70, Height: 40, Alpha: 1}}}}); err != nil {
		t.Fatal(err)
	}
	check(70, true)
	world.GetMut[InputTarget2D](button).Height = 15
	check(30, true)
	world.GetMut[SpriteLayers2D](button).Layers[0].Visible = false
	check(30, false)
	if n := testing.AllocsPerRun(100, func() {
		world.GetMut[InputTarget2D](button).Width++
		cache.refresh(world, 0, 0)
	}); n != 0 {
		t.Fatalf("warm target collection allocated %g times", n)
	}
}

func TestPreparedInputGeometryMatchesInversePicking(t *testing.T) {
	skew := mgl32.Ident4()
	skew[4], skew[1] = .6, -.3
	projective := mgl32.Ident4()
	projective[3], projective[7] = .001, -.002
	for _, matrix := range []mgl32.Mat4{
		mgl32.Ident4(), mgl32.HomogRotate3DZ(.7), skew,
		mgl32.Scale3D(-2, .5, 1), mgl32.Scale3D(0, 1, 1),
		mgl32.HomogRotate3DX(.7), projective,
	} {
		for _, ui := range []bool{false, true} {
			for _, anchor := range []Anchor{AnchorTopLeft, AnchorCenter, AnchorBottomRight} {
				target := inputPickTarget2D{width: 23, height: 17, anchor: anchor, ui: ui}
				matrix := mgl32.Translate3D(13.5, -11.25, 0).Mul4(matrix)
				target.prepare(matrix)
				model := quadBaseTransform(matrix, anchor, target.width, target.height, ui).Mul4(mgl32.Scale3D(target.width, target.height, 1))
				for _, clipped := range []bool{false, true} {
					target.clip = clipRect2D{valid: clipped, minX: -10, minY: -10, maxX: 20, maxY: 20}
					check := func(x, y float32) {
						t.Helper()
						want := false
						if !(clipped && (x < -10 || x > 20 || y < -10 || y > 20)) && math.Abs(float64(model.Det())) > 1e-8 {
							local := model.Inv().Mul4x1(mgl32.Vec4{x, y, 0, 1})
							if local.W() != 0 {
								local = local.Mul(1 / local.W())
								want = local.X() >= 0 && local.X() <= 1 && local.Y() >= 0 && local.Y() <= 1
							}
						}
						if got := inputTargetContains2D(&target, x, y); got != want {
							t.Fatalf("pick at %g,%g = %v, want %v; ui=%v, anchor=%v, matrix=%v", x, y, got, want, ui, anchor, matrix)
						}
					}
					for x := float32(-60); x <= 60; x += 2.5 {
						for y := float32(-60); y <= 60; y += 2.5 {
							check(x, y)
						}
					}
					// Corners and their neighboring floats exercise rejection bounds.
					for _, corner := range []mgl32.Vec4{{0, 0, 0, 1}, {1, 0, 0, 1}, {0, 1, 0, 1}, {1, 1, 0, 1}} {
						point := model.Mul4x1(corner)
						if point.W() != 0 {
							x, y := point.X()/point.W(), point.Y()/point.W()
							check(x, y)
							check(math.Nextafter32(x, float32(math.Inf(-1))), y)
							check(math.Nextafter32(x, float32(math.Inf(1))), y)
						}
					}
				}
			}
		}
	}
}
