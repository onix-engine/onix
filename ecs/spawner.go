package ecs

type spawnTarget struct {
	world     *World
	archetype *archetype
}

func (p *spawnTarget) reserve(capacity int) {
	if p == nil || p.world == nil || p.archetype == nil || capacity <= 0 {
		return
	}
	p.world.assertStructuralMutationAllowed()
	p.world.ReserveEntities(capacity)
	p.archetype.reserve(capacity)
}

func newSpawnTarget(world *World, ids []componentID) spawnTarget {
	if world == nil {
		panic("ecs: world is nil")
	}
	world.assertStructuralMutationAllowed()
	if duplicate, ok := sortUniqueIDs(ids); !ok {
		panic("ecs: duplicate component " + world.componentInfos[duplicate].typ.String() + " in spawner")
	}
	return spawnTarget{world: world, archetype: world.archetypeFor(ids, copyIDs)}
}

func (p *spawnTarget) begin() (Entity, int, Tick) {
	if p == nil || p.world == nil || p.archetype == nil {
		panic("ecs: spawner is not initialized")
	}
	p.world.assertStructuralMutationAllowed()
	entity := p.world.reserveEntity()
	return entity, p.archetype.appendEntity(entity), p.world.mutationTick()
}

func (p *spawnTarget) finish(entity Entity, row int) {
	index, _ := entity.Index()
	p.world.commitSpawn(index, p.archetype, row)
}
