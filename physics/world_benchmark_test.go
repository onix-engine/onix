package physics

import "testing"

func benchmarkWorld2D(count int, sensors bool) *World {
	world := NewWorld()
	world.Gravity = Vector{}
	world.Reserve(count, count)
	for index := range count {
		def := NewBodyDef(BodyDynamic)
		def.Position = V(float64(index%32)*3, float64(index/32)*3)
		body := world.CreateBody(def)
		collider := NewColliderDef(Circle{Radius: 1})
		if sensors {
			collider.Shape.Radius = 2
			collider.Sensor = true
		}
		world.AddCollider(body, collider)
	}
	for range 4 {
		world.Step(1.0 / 60)
	}
	return world
}

func BenchmarkWorld2DStep(b *testing.B) {
	for _, test := range []struct {
		name    string
		count   int
		sensors bool
	}{{"Separated256", 256, false}, {"Separated1024", 1024, false}, {"Sensors256", 256, true}} {
		b.Run(test.name, func(b *testing.B) {
			world := benchmarkWorld2D(test.count, test.sensors)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				world.Step(1.0 / 60)
			}
		})
	}
}

func BenchmarkWorld2DBroadphase(b *testing.B) {
	world := benchmarkWorld2D(256, true)
	world.CellSize = 1
	world.buildBroadphase()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		world.buildBroadphase()
	}
}

func BenchmarkWorldReserve(b *testing.B) {
	b.Run("2D", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			NewWorld().Reserve(1024, 1024)
		}
	})
	b.Run("3D", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			NewWorld3D().Reserve(1024, 1024)
		}
	})
}

func BenchmarkWorld3DStep(b *testing.B) {
	b.Run("Spheres", func(b *testing.B) {
		benchmarkSupportedBodies3D(b, Sphere{Radius: 1})
	})
	b.Run("Boxes", func(b *testing.B) {
		benchmarkSupportedBodies3D(b, NewBox3D(2, 2, 2))
	})
}

func benchmarkSupportedBodies3D[S Shape3D](b *testing.B, shape S) {
	world := NewWorld3D()
	world.Reserve(65, 65)
	floor := NewBodyDef3D(BodyStatic)
	floor.Position = V3(0, -1, 0)
	world.AddCollider(world.CreateBody(floor), NewColliderDef(NewBox3D(32, 2, 32)))
	for i := range 64 {
		def := NewBodyDef3D(BodyDynamic)
		def.Position = V3(float64(i%8)*3-10, 1, float64(i/8)*3-10)
		world.AddCollider(world.CreateBody(def), NewColliderDef(shape))
	}
	for range 10 {
		world.Step(1.0 / 60)
	}
	b.ReportAllocs()
	for b.Loop() {
		world.Step(1.0 / 60)
	}
	if len(world.Events()) != 64 {
		b.Fatal("lost contact with the floor")
	}
}
