package ecs

import "testing"

type benchmarkPosition struct {
	X float32
	Y float32
}

type benchmarkVelocity struct {
	X float32
	Y float32
}

func BenchmarkQuery2TenThousand(b *testing.B) {
	world := NewWorld()
	for i := 0; i < 10_000; i++ {
		bundle := NewBundle(2)
		bundle.Put(benchmarkPosition{})
		bundle.Put(benchmarkVelocity{X: 1, Y: 1})
		world.Spawn(bundle)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, access := range world.Query2[benchmarkPosition, benchmarkVelocity]().All {
			position := access.A.Mut()
			velocity := access.B.Mut()

			position.X += velocity.X
			position.Y += velocity.Y
		}
	}
}

func BenchmarkRead2TenThousand(b *testing.B) {
	world := NewWorld()
	for i := 0; i < 10_000; i++ {
		bundle := NewBundle(2)
		bundle.Put(benchmarkPosition{X: float32(i)})
		bundle.Put(benchmarkVelocity{X: 1, Y: 1})
		world.Spawn(bundle)
	}
	var total float32
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, access := range world.Query2[benchmarkPosition, benchmarkVelocity]().All {
			position := access.A.Get()
			velocity := access.B.Get()

			total += position.X + velocity.X
		}
	}
	benchmarkTotal = total
}

func BenchmarkQueryAccess2TenThousand(b *testing.B) {
	world := NewWorld()
	spawner := world.NewSpawner2[benchmarkPosition, benchmarkVelocity]()
	for range 10_000 {
		spawner.Spawn(benchmarkPosition{}, benchmarkVelocity{X: 1, Y: 1})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, access := range world.Query2[benchmarkPosition, benchmarkVelocity]().All {
			position := access.A
			velocity := access.B

			position.Mut().X += velocity.Ref().X
		}
	}
}

var benchmarkTotal float32

func BenchmarkQueryEntityIDs(b *testing.B) {
	world := NewWorld()
	spawner := world.NewSpawner2[benchmarkPosition, benchmarkVelocity]()
	spawner.Reserve(10_000)
	var want Entity
	for range 10_000 {
		want += spawner.Spawn(benchmarkPosition{}, benchmarkVelocity{})
	}
	typed := world.Query2[benchmarkPosition, benchmarkVelocity]()
	ids := world.QueryEntities(Type[benchmarkPosition](), With[benchmarkVelocity]())
	for range ids.All {
	}
	b.Run("Query2", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var sum Entity
			for entity := range typed.All {
				sum += entity
			}
			if sum != want {
				b.Fatal("typed query missed entities")
			}
		}
	})
	b.Run("QueryEntities", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var sum Entity
			for entity := range ids.All {
				sum += entity
			}
			if sum != want {
				b.Fatal("entity query missed entities")
			}
		}
	})
}

func BenchmarkSpawnBundle2OneThousand(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		world := NewWorld()
		for range 1000 {
			bundle := NewBundle(2)
			bundle.Put(benchmarkPosition{})
			bundle.Put(benchmarkVelocity{X: 1, Y: 1})
			world.Spawn(bundle)
		}
	}
}

func BenchmarkSpawner2OneThousand(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		world := NewWorld()
		spawner := world.NewSpawner2[benchmarkPosition, benchmarkVelocity]()
		for range 1000 {
			spawner.Spawn(benchmarkPosition{}, benchmarkVelocity{X: 1, Y: 1})
		}
	}
}

// Compare register-sized components with large values containing pointers.
// Reuse entity slots and both tables to isolate copying from storage growth.
func BenchmarkComponentTransfer(b *testing.B) {
	type large struct {
		owner *int
		data  [127]uint64
	}
	b.Run("Small", func(b *testing.B) { benchmarkComponentTransfer(b, benchmarkPosition{X: 1}) })
	b.Run("Large", func(b *testing.B) { benchmarkComponentTransfer(b, large{owner: new(int)}) })
}

func benchmarkComponentTransfer[T any](b *testing.B, value T) {
	world := NewWorld()
	spawn := world.NewSpawner1[T]()
	entity := spawn.Spawn(value)
	b.Run("SpawnDespawn", func(b *testing.B) {
		world.Despawn(spawn.Spawn(value))
		b.ReportAllocs()
		for b.Loop() {
			world.Despawn(spawn.Spawn(value))
		}
	})
	b.Run("Migrate", func(b *testing.B) {
		move := func() {
			if err := world.Insert(entity, true); err != nil {
				b.Fatal(err)
			}
			world.Discard(entity, Type[bool]())
		}
		move()
		b.ReportAllocs()
		for b.Loop() {
			move()
		}
	})
}

func BenchmarkMessageReaderReadIntoOneHundred(b *testing.B) {
	world := NewWorld()
	var reader MessageReader[int]
	b.ReportAllocs()
	for range b.N {
		for message := range 100 {
			world.WriteMessage(message)
		}
		benchmarkTotal += float32(len(reader.ReadInto(world, nil)))
		world.AdvanceMessages()
	}
}

func BenchmarkMessageReaderAllOneHundred(b *testing.B) {
	world := NewWorld()
	var reader MessageReader[int]
	b.ReportAllocs()
	for range b.N {
		for message := range 100 {
			world.WriteMessage(message)
		}
		for message := range reader.All(world) {
			benchmarkTotal += float32(*message)
		}
		world.AdvanceMessages()
	}
}

func BenchmarkGetMutTenThousand(b *testing.B) {
	world := NewWorld()
	entities := make([]Entity, 10_000)
	for i := range entities {
		bundle := NewBundle(1)
		bundle.Put(benchmarkPosition{})
		entities[i] = world.Spawn(bundle)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, entity := range entities {
			position := world.GetMut[benchmarkPosition](entity)
			position.X++
		}
	}
}
