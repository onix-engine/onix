package ecs

type patchBinding struct {
	world       *World
	transitions transitionCache
	writes      []patchWrite // sorted IDs with their caller argument positions
	removed     componentMask
}

type patchWrite struct {
	id    componentID
	index uint32
}

type patchTransition struct {
	source, target *archetype
	retained       []patchColumn
	removed        []*columnState
	writes         []patchColumn
}

type patchColumn struct {
	source, target *columnState
}

type patchRow struct {
	transition *patchTransition
	sourceRow  int
	tick       Tick
}

func newPatchBinding(world *World, writes []componentID, removed []ComponentType) *patchBinding {
	requireWorld(world)
	world.assertStructuralMutationAllowed()
	entries := make([]patchWrite, len(writes))
	for i, id := range writes {
		// Typed patches contain at most eight writes. Insert in ID order
		// while retaining the position of each caller argument.
		j := i
		for j > 0 && id < entries[j-1].id {
			entries[j] = entries[j-1]
			j--
		}
		if j > 0 && id == entries[j-1].id {
			panic("ecs: duplicate component " + world.componentInfos[id].typ.String() + " in patch")
		}
		entries[j] = patchWrite{id: id, index: uint32(i)}
	}
	mask := componentTypeMask(world, removed)
	for _, entry := range entries {
		mask = mask.without(entry.id)
	}
	return &patchBinding{world: world, writes: entries, removed: mask}
}

// Reserve prepares populated or preallocated source archetypes and reserves
// each destination for capacity entities. Unused shapes still need warming.
func (p *patchBinding) Reserve(capacity int) {
	p.require()
	p.world.assertStructuralMutationAllowed()
	if capacity <= 0 {
		return
	}
	for _, source := range p.world.archetypes {
		// A source with no allocated rows has never been populated or reserved.
		// Do not create speculative transitions and tables for unused shapes.
		if cap(source.entities) == 0 {
			continue
		}
		if target := p.transition(source).target; target != source {
			target.reserve(capacity)
		}
	}
}

func (p *patchBinding) require() {
	if p == nil || p.world == nil {
		panic("ecs: patch is not initialized")
	}
}

// Hooks must see the complete original row before any storage moves.
// A nil transition lets typed patches reject stale handles and removals skip them.
func (p *patchBinding) begin(entity Entity) patchRow {
	p.require()
	w := p.world
	_, meta, ok := w.structuralEntity(entity)
	if !ok {
		return patchRow{}
	}
	t := p.transition(w.archetypes[meta.archetypeID])
	row := int(meta.row)
	if t.source.hasCleanup {
		for _, column := range t.removed {
			w.cleanupComponent(column.id, entity, column, row)
		}
	}
	var tick Tick
	if len(t.writes) > 0 {
		tick = w.mutationTick()
	}
	return patchRow{transition: t, sourceRow: row, tick: tick}
}

func (row patchRow) writePatchColumn[T any](index int, value T) {
	t := row.transition
	entry := t.writes[index]
	target := entry.target.typed[T]()
	if t.source == t.target {
		target.values[row.sourceRow] = value
		target.state.markChanged(row.sourceRow, row.tick)
		return
	}
	if entry.source == nil {
		target.appendValue(&value, row.tick)
		return
	}
	added := entry.source.added[row.sourceRow]
	entry.source.removeRow(row.sourceRow)
	target.appendValue(&value, 0)
	entry.target.appendTicks(added, row.tick)
	entry.target.recordRows(2).values++
}

// finish reports whether the entity moved to another archetype.
func (p *patchBinding) finish(row patchRow) bool {
	t := row.transition
	if t == nil || t.source == t.target {
		return false
	}
	w := p.world
	for _, column := range t.retained {
		column.source.moveTo(column.target, row.sourceRow)
	}
	for _, column := range t.removed {
		column.swapRemove(row.sourceRow)
		w.componentInfos[column.id].detached++
	}
	w.moveEntity(t.source, t.target, row.sourceRow)
	return true
}

// A single source needs no map. Additional archetype IDs can be sparse.
type transitionCache struct {
	first *patchTransition
	rest  map[uint32]*patchTransition
}

func (p *patchBinding) transition(source *archetype) *patchTransition {
	cache := &p.transitions
	if cache.first != nil && cache.first.source == source {
		return cache.first
	}
	if t := cache.rest[source.id]; t != nil {
		return t
	}
	t := p.bindTransition(source)
	if cache.first == nil {
		cache.first = t
	} else {
		if cache.rest == nil {
			cache.rest = make(map[uint32]*patchTransition)
		}
		cache.rest[source.id] = t
	}
	return t
}

func (p *patchBinding) bindTransition(source *archetype) *patchTransition {
	t := &patchTransition{source: source, target: source}
	if len(p.writes) == 0 && !source.mask.intersects(p.removed) {
		return t
	}
	ids := make([]componentID, 0, len(source.ids)+len(p.writes))
	columns := make([]patchColumn, len(p.writes)+len(source.ids))
	t.writes = columns[:len(p.writes)]
	t.retained = columns[len(p.writes):len(p.writes)]
	writeIndex := 0
	for i, id := range source.ids {
		// Merge sorted IDs and classify each source column exactly once.
		for writeIndex < len(p.writes) && p.writes[writeIndex].id < id {
			ids = append(ids, p.writes[writeIndex].id)
			writeIndex++
		}
		column := source.columns[i]
		switch {
		case writeIndex < len(p.writes) && p.writes[writeIndex].id == id:
			t.writes[p.writes[writeIndex].index].source = column
			writeIndex++
		case p.removed.has(id):
			t.removed = append(t.removed, column)
			continue
		default:
			t.retained = append(t.retained, patchColumn{source: column})
		}
		ids = append(ids, id)
	}
	for _, write := range p.writes[writeIndex:] {
		ids = append(ids, write.id)
	}
	t.target = p.world.archetypeFor(ids, takeIDs)
	writeIndex = 0
	for i, id := range t.target.ids {
		if writeIndex < len(p.writes) && p.writes[writeIndex].id == id {
			t.writes[p.writes[writeIndex].index].target = t.target.columns[i]
			writeIndex++
		} else {
			t.retained[i-writeIndex].target = t.target.columns[i]
		}
	}
	return t
}

func (commands *Commands) queuePatch[T commandValue](entity Entity, binding *patchBinding, value T) {
	if commands == nil {
		panic("ecs: commands is nil")
	}
	binding.require()
	if commands.world != binding.world {
		panic("ecs: patch belongs to a different world")
	}
	commands.queueCommandValue(entity, value)
}
