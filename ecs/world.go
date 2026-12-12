package ecs

import (
	"cmp"
	"errors"
	"reflect"
	"slices"
	"strconv"

	"github.com/onix-engine/onix/internal/smallsort"
)

type entityMeta struct {
	generation  uint32
	archetypeID uint32
	row         uint32
}

// No table can contain more rows than the world has entity slots. MaxUint32
// is therefore an unused row index. Inactive slots reuse archetypeID as a tag.
const (
	freeSlotTag uint32 = iota
	reservedSlotTag
)

func (m *entityMeta) reservedFor(entity Entity) bool {
	return m.row == invalidEntityIndex && m.archetypeID == reservedSlotTag && m.generation == entity.generation()
}

type World struct {
	queryPlans              map[uint64]*queryPlan
	scopes                  *QueryScope
	queryScope              *QueryScope
	entityChanges           *[entityChangeCapacity]Entity
	simpleQueryPlans        map[simpleQueryKey]*queryPlan
	directSystemContexts    map[string]*SystemContext
	componentTypes          map[reflect.Type]componentID
	frameScratch            map[reflect.Type]any
	messages                map[reflect.Type]messageStore
	resources               map[reflect.Type]any
	archetypesByHash        map[uint64]*archetype
	commands                Commands
	queryMasks              querySpec
	free                    []uint32
	storageCandidates       []*archetype
	occupiedArchetypes      []uint64
	entities                []entityMeta
	archetypes              []*archetype
	componentInfos          []componentInfo
	entityCount             int
	maintenance             uint64
	activeQueryIterators    int
	activeComponentCleanups int
	structureVersion        uint64
	entityVersion           uint64
	mutationVersion         uint64
	changeTick              Tick
	activeChangeTick        Tick
}

func (w *World) MutationVersion() uint64 {
	requireWorld(w)
	return w.mutationVersion
}

// StructureVersion changes when entities are spawned, despawned or moved.
func (w *World) StructureVersion() uint64 {
	requireWorld(w)
	return w.structureVersion
}

// EntityVersion changes only when a live entity is spawned or despawned.
// Adding or removing components does not change entity membership.
func (w *World) EntityVersion() uint64 {
	requireWorld(w)
	return w.entityVersion
}

const entityChangeCapacity = 128

// EntityChangesSince returns the handles affected by recent membership changes.
// A handle may appear more than once. Read its current state with IsAlive.
// The first call enables recording for subsequent changes. A false result
// means callers must refresh from the live entity list.
func (w *World) EntityChangesSince(version uint64, dst []Entity) ([]Entity, bool) {
	requireWorld(w)
	if w.entityChanges == nil {
		w.entityChanges = new([entityChangeCapacity]Entity)
		return dst, version == w.entityVersion
	}
	if w.entityVersion-version > entityChangeCapacity {
		return dst, false
	}
	for version != w.entityVersion {
		version++
		if entity := w.entityChanges[version%entityChangeCapacity]; entity != 0 {
			dst = append(dst, entity)
		} else {
			return dst, false
		}
	}
	return dst, true
}

func (w *World) recordEntityChange(entity Entity) {
	w.entityVersion++
	if w.entityChanges != nil {
		w.entityChanges[w.entityVersion%entityChangeCapacity] = entity
	}
}

// ChangeTick returns the current change-tracking clock without advancing it.
func (w *World) ChangeTick() Tick {
	requireWorld(w)
	return w.changeTick
}

// EntitySlots reports the metadata slots used by live, free and reserved
// entities. Indexed external caches can grow to this size and check handles.
func (w *World) EntitySlots() int {
	requireWorld(w)
	return len(w.entities)
}

func NewWorld() *World {
	world := &World{
		componentTypes:   map[reflect.Type]componentID{},
		archetypesByHash: map[uint64]*archetype{},
		queryPlans:       map[uint64]*queryPlan{},
		simpleQueryPlans: map[simpleQueryKey]*queryPlan{},
		resources:        map[reflect.Type]any{},
		messages:         map[reflect.Type]messageStore{},
		frameScratch:     map[reflect.Type]any{},
	}
	world.archetypeFor(nil)
	world.commands.world = world
	return world
}

func requireWorld(world *World) {
	if world == nil {
		panic("ecs: world is nil")
	}
}

func (w *World) Spawn(bundle Bundle) Entity {
	if w == nil {
		panic("ecs: world is nil")
	}
	w.assertStructuralMutationAllowed()

	var inline [8]preparedBundleEntry
	var entries []preparedBundleEntry
	if len(bundle.entries) > len(inline) {
		storage := spawnEntryPool.get(len(bundle.entries))
		defer spawnEntryPool.put(storage)
		entries = *storage
	} else {
		entries = inline[:len(bundle.entries)]
	}
	hasBuilders := w.prepareBundle(bundle, entries)
	entity := w.reserveEntity()
	w.spawnReserved(entity, entries, hasBuilders, nil)
	return entity
}

// PrepareBundle resolves and sorts a bundle for this world. Reuse the result
// with SpawnPrepared when the same component shape is spawned repeatedly.
func (w *World) PrepareBundle(bundle Bundle) PreparedBundle {
	requireWorld(w)
	plan := &bundlePlan{world: w, entries: make([]preparedBundleEntry, len(bundle.entries))}
	plan.hasBuilders = w.prepareBundle(bundle, plan.entries)
	return PreparedBundle{plan: plan}
}

// SpawnPrepared spawns a previously prepared bundle without rebuilding its
// component entry list. The prepared bundle must belong to this world.
func (w *World) SpawnPrepared(bundle PreparedBundle) Entity {
	requireWorld(w)
	w.assertStructuralMutationAllowed()
	plan := bundle.forWorld(w)
	entity := w.reserveEntity()
	plan.spawnReserved(entity)
	return entity
}

// Fill the caller's entry slice and report whether spawning invokes any builders.
func (w *World) prepareBundle(bundle Bundle, entries []preparedBundleEntry) (hasBuilders bool) {
	for index, entry := range bundle.entries {
		entries[index] = preparedBundleEntry{id: entry.componentID(w), entry: entry}
		if !hasBuilders {
			_, hasBuilders = entry.(entityBundleEntry)
		}
	}
	// Keep short bundles on the inline insertion path.
	if len(entries) <= 32 {
		smallsort.InsertionSortFunc(entries, comparePreparedBundleEntry)
	} else {
		smallsort.SortFunc(entries, comparePreparedBundleEntry)
	}
	for index := 1; index < len(entries); index++ {
		if entries[index-1].id == entries[index].id {
			panic("ecs: duplicate component " + w.componentInfos[entries[index].id].typ.String() + " in bundle")
		}
	}
	return hasBuilders
}

func comparePreparedBundleEntry(a, b preparedBundleEntry) int {
	return cmp.Compare(a.id, b.id)
}

func (p *bundlePlan) spawnReserved(entity Entity) {
	p.table = p.world.spawnReserved(entity, p.entries, p.hasBuilders, p.table)
}

func (w *World) spawnReserved(entity Entity, entries []preparedBundleEntry, hasBuilders bool, table *archetype) *archetype {
	tick := w.mutationTick()
	index, ok := entity.Index()
	if !ok || int(index) >= len(w.entities) {
		panic("ecs: reserved entity is invalid")
	}
	if !w.entities[index].reservedFor(entity) {
		panic("ecs: entity " + strconv.FormatUint(uint64(entity), 10) + " is not reserved")
	}
	var pooledValues *[]bundleValue
	committed := false
	defer func() {
		if pooledValues != nil {
			spawnValuePool.put(pooledValues)
		}
		if !committed {
			w.cancelReserved(entity)
		}
	}()
	var values []bundleValue
	if hasBuilders {
		var inline [8]bundleValue
		if len(entries) <= len(inline) {
			values = inline[:len(entries)]
		} else {
			pooledValues = spawnValuePool.get(len(entries))
			values = *pooledValues
		}
		for i, prepared := range entries {
			if builder, ok := prepared.entry.(entityBundleEntry); ok {
				values[i] = builder.materialize(entity)
			} else {
				values[i] = prepared.entry.(bundleValue)
			}
		}
		if !w.entities[index].reservedFor(entity) {
			panic("ecs: entity " + strconv.FormatUint(uint64(entity), 10) + " reservation changed while materializing bundle")
		}
	}

	// Builders can spawn recursively. Bind the table after they have run and
	// before appending any row so nested spawns retain their table order.
	if table == nil {
		table = w.archetypeForBundle(entries)
	}
	row := table.appendEntity(entity)
	for i, prepared := range entries {
		var value bundleValue
		if values != nil {
			value = values[i]
		} else {
			value = prepared.entry.(bundleValue)
		}
		column := table.columns[i]
		value.appendTo(column)
		column.appendNewTicks(tick)
	}
	w.commitSpawn(index, table, row)
	committed = true
	return table
}

// commitSpawn publishes a reserved entity as alive in its new table row.
func (w *World) commitSpawn(index uint32, archetype *archetype, row int) {
	meta := &w.entities[index]
	meta.archetypeID = archetype.id
	meta.row = uint32(row)
	if row == 0 {
		w.occupiedArchetypes[archetype.id/64] |= uint64(1) << (archetype.id % 64)
	}
	w.entityCount++
	w.recordEntityChange(archetype.entities[row])
	w.structureVersion++
	w.mutationVersion++
}

func (w *World) Despawn(entity Entity) bool {
	requireWorld(w)
	w.assertStructuralMutationAllowed()
	index, meta, ok := w.entityMeta(entity)
	if !ok {
		return false
	}
	archetype := w.archetypes[meta.archetypeID]
	w.removeArchetypeRow(archetype, int(meta.row))
	w.releaseEntity(index)
	w.entityCount--
	w.recordEntityChange(entity)
	w.structureVersion++
	w.mutationVersion++
	return true
}

func (w *World) IsAlive(entity Entity) bool {
	requireWorld(w)
	_, _, ok := w.entityMeta(entity)
	return ok
}

func (w *World) EntityCount() int {
	requireWorld(w)
	return w.entityCount
}

// ReserveEntities grows entity metadata storage without changing the live
// entity count. Use it before a known spawn burst to keep the burst allocation
// free; archetype columns can be reserved through SpawnerN.Reserve.
func (w *World) ReserveEntities(capacity int) {
	requireWorld(w)
	if capacity <= cap(w.entities) {
		return
	}
	w.entities = slices.Grow(w.entities, capacity-len(w.entities))
}

// EntityByPickingID resolves the current live entity occupying a GPU picking
// slot. A stale or background ID returns false.
func (w *World) EntityByPickingID(id uint32) (Entity, bool) {
	requireWorld(w)
	if id == 0 {
		return 0, false
	}
	index := id - 1
	if int(index) >= len(w.entities) {
		return 0, false
	}
	meta := &w.entities[index]
	if meta.row == invalidEntityIndex {
		return 0, false
	}
	return makeEntity(index, meta.generation), true
}

// Slot creates a cached lookup for an alive entity in this world. The slot
// does not keep the entity alive; EntityBySlot reports false after despawn or
// slot reuse. An invalid entity produces the zero slot.
func (w *World) Slot(entity Entity) EntitySlot {
	requireWorld(w)
	if _, _, ok := w.entityMeta(entity); !ok {
		return EntitySlot{}
	}
	return EntitySlot{world: w, entity: entity}
}

// EntityBySlot resolves a cached entity lookup without string or map
// allocation. Slots from another world and stale generations are rejected.
func (w *World) EntityBySlot(slot EntitySlot) (Entity, bool) {
	requireWorld(w)
	if slot.world != w {
		return 0, false
	}
	_, _, ok := w.entityMeta(slot.entity)
	if !ok {
		return 0, false
	}
	return slot.entity, true
}

func (world *World) Insert[T any](entity Entity, value T) error {
	index, meta, err := world.structuralEntity(entity)
	if err != nil {
		return err
	}
	id := world.registerComponent[T]()
	storage, row := world.insertColumn(entity, index, meta, id)
	column := storage.typed[T]()
	if row < 0 {
		column.appendValue(value)
	} else {
		column.values[row] = value
	}
	return nil
}

func (w *World) structuralEntity(entity Entity) (uint32, *entityMeta, error) {
	requireWorld(w)
	w.assertStructuralMutationAllowed()
	index, meta, ok := w.entityMeta(entity)
	if !ok {
		return 0, nil, errors.New("ecs: entity " + strconv.FormatUint(uint64(entity), 10) + " does not exist")
	}
	return index, meta, nil
}

// insertColumn returns the existing row, or migrates the entity and returns
// -1 so the caller appends the entity's value to the destination column.
func (world *World) insertColumn(entity Entity, index uint32, meta *entityMeta, id componentID) (*columnState, int) {
	tick := world.mutationTick()
	source, row := world.archetypes[meta.archetypeID], int(meta.row)
	if column := source.column(id); column != nil {
		column.markChanged(row, tick)
		return column, row
	}
	target := world.archetypeWithAdded(source, id)
	targetRow := target.appendEntity(entity)
	added := target.columnIndex(id)
	moveSharedRow(source, target, row, added)
	world.removeArchetypeEntity(source, row)
	world.commitMigration(index, target, targetRow)
	column := target.columns[added]
	column.appendNewTicks(tick)
	return column, -1
}

// commitMigration binds one metadata slot to its destination row and records
// the structural change.
func (w *World) commitMigration(index uint32, target *archetype, row int) {
	w.entities[index].archetypeID = target.id
	w.entities[index].row = uint32(row)
	if row == 0 {
		w.occupiedArchetypes[target.id/64] |= uint64(1) << (target.id % 64)
	}
	w.structureVersion++
}

// moveSharedRow transfers one row of every column both tables own. skip is the
// target *columnState that has no source counterpart (-1 for none). Both tables keep
// ids sorted, so a single merge walk pairs the columns without any lookup.
func moveSharedRow(source, target *archetype, row, skip int) {
	sourceIndex := 0
	for index, component := range target.ids {
		if index == skip {
			continue
		}
		for source.ids[sourceIndex] < component {
			sourceIndex++
		}
		source.columns[sourceIndex].moveTo(target.columns[index], row)
		sourceIndex++
	}
}

func (world *World) Remove[T any](entity Entity) (T, bool) {
	source, row, column := world.removalColumn(entity, reflect.TypeFor[T]())
	if source == nil {
		var zero T
		return zero, false
	}
	removed := source.columns[column].typed[T]().values[row]
	world.migrateRemoving(entity, source, row, column)
	return removed, true
}

// Discard removes a component and runs its cleanup hook. It returns false if
// the entity is stale or lacks the component. An unknown type is left unregistered.
func (world *World) Discard(entity Entity, component ComponentType) bool {
	source, row, column := world.removalColumn(entity, component.typ)
	if source == nil {
		return false
	}
	world.migrateRemoving(entity, source, row, column)
	return true
}

func (world *World) removalColumn(entity Entity, typ reflect.Type) (*archetype, int, int) {
	requireWorld(world)
	world.assertStructuralMutationAllowed()
	_, meta, ok := world.entityMeta(entity)
	if !ok {
		return nil, 0, 0
	}
	id, registered := world.componentTypes[typ]
	if registered {
		source := world.archetypes[meta.archetypeID]
		if column := source.columnIndex(id); column >= 0 {
			return source, int(meta.row), column
		}
	}
	return nil, 0, 0
}

func (world *World) migrateRemoving(entity Entity, source *archetype, row, removed int) {
	column := source.columns[removed]
	id := column.id
	if world.componentInfos[id].onRemove != nil {
		world.cleanupComponent(id, entity, column, row)
	}
	target := world.archetypeWithRemoved(source, id)
	targetRow := target.appendEntity(entity)
	moveSharedRow(source, target, row, -1)
	column.swapRemove(row)
	world.componentInfos[id].detached++
	world.removeArchetypeEntity(source, row)
	index, _ := entity.Index()
	world.commitMigration(index, target, targetRow)
}

func (world *World) Has[T any](entity Entity) bool {
	return world.hasComponent(entity, reflect.TypeFor[T]())
}

func (world *World) hasComponent(entity Entity, typ reflect.Type) bool {
	requireWorld(world)
	_, meta, ok := world.entityMeta(entity)
	if !ok {
		return false
	}
	id, registered := world.componentTypes[typ]
	return registered && world.archetypes[meta.archetypeID].has(id)
}

func (world *World) Get[T any](entity Entity) (value T, ok bool) {
	if value := world.GetRef[T](entity); value != nil {
		return *value, true
	}
	return
}

// GetRef returns a component reference without marking it changed.
// Callers must not mutate it or retain it across structural mutations.
func (world *World) GetRef[T any](entity Entity) *T {
	column, row := world.lookupComponent(entity, reflect.TypeFor[T]())
	if column == nil {
		return nil
	}
	return &column.typed[T]().values[row]
}

// componentRow locates one component row without marking it changed. A nil
// column reports that the entity is stale or its table lacks the component.
func (world *World) componentRow[T any](entity Entity) (*typedColumn[T], int) {
	column, row := world.lookupComponent(entity, reflect.TypeFor[T]())
	return column.typed[T](), row
}

func (world *World) lookupComponent(entity Entity, typ reflect.Type) (*columnState, int) {
	requireWorld(world)
	_, meta, ok := world.entityMeta(entity)
	if !ok {
		return nil, 0
	}
	id, registered := world.componentTypes[typ]
	if !registered {
		return nil, 0
	}
	return world.archetypes[meta.archetypeID].column(id), int(meta.row)
}

func (world *World) GetMut[T any](entity Entity) *T {
	column, row := world.lookupComponent(entity, reflect.TypeFor[T]())
	if column == nil {
		return nil
	}
	column.markChanged(row, 0)
	return &column.typed[T]().values[row]
}

// SetIfChanged updates an existing component only when its value differs.
// It returns false for equal values, missing components and stale entities.
// It does not insert components and may be used during query iteration.
func (world *World) SetIfChanged[T comparable](entity Entity, value T) bool {
	column, row := world.componentRow[T](entity)
	if column == nil || column.values[row] == value {
		return false
	}
	column.values[row] = value
	column.state.markChanged(row, 0)
	return true
}

// MustMut returns an existing component with write access. A missing component
// or stale entity is a structural error. Do not retain the pointer across
// structural mutations.
func (world *World) MustMut[T any](entity Entity) *T {
	value := world.GetMut[T](entity)
	if value == nil {
		panic("ecs: entity " + strconv.FormatUint(uint64(entity), 10) + " has no component " + reflect.TypeFor[T]().String())
	}
	return value
}

func (w *World) reserveEntity() Entity {
	if len(w.free) > 0 {
		last := len(w.free) - 1
		index := w.free[last]
		w.free = w.free[:last]
		w.entities[index].archetypeID = reservedSlotTag
		return makeEntity(index, w.entities[index].generation)
	}
	if uint64(len(w.entities)) >= uint64(invalidEntityIndex) {
		panic("ecs: entity capacity exhausted")
	}
	index := uint32(len(w.entities))
	w.entities = append(w.entities, entityMeta{generation: 1, archetypeID: reservedSlotTag, row: invalidEntityIndex})
	return makeEntity(index, 1)
}

func (w *World) cancelReserved(entity Entity) bool {
	index, ok := entity.Index()
	if !ok || int(index) >= len(w.entities) {
		return false
	}
	meta := &w.entities[index]
	if !meta.reservedFor(entity) {
		return false
	}
	w.releaseEntity(index)
	return true
}

func (w *World) releaseEntity(index uint32) {
	meta := &w.entities[index]
	meta.archetypeID = freeSlotTag
	meta.row = invalidEntityIndex
	meta.generation++
	if meta.generation == 0 {
		meta.generation = 1
	}
	w.free = append(w.free, index)
}

func (w *World) entityMeta(entity Entity) (uint32, *entityMeta, bool) {
	index, ok := entity.Index()
	if !ok || int(index) >= len(w.entities) {
		return 0, nil, false
	}
	meta := &w.entities[index]
	if meta.row == invalidEntityIndex || meta.generation != entity.generation() {
		return 0, nil, false
	}
	return index, meta, true
}

func (w *World) archetypeFor(ids []componentID) *archetype {
	return w.archetypeForIDs(ids, false)
}

func (w *World) archetypeForOwned(ids []componentID) *archetype {
	return w.archetypeForIDs(ids, true)
}

func (w *World) archetypeWithAdded(source *archetype, id componentID) *archetype {
	if targetID, ok := source.edge(id); ok {
		return w.archetypes[targetID]
	}
	target := w.archetypeForOwned(addComponentID(source.ids, id))
	source.edges = setArchetypeEdge(source.edges, id, target.id)
	target.edges = setArchetypeEdge(target.edges, id, source.id)
	return target
}

func (w *World) archetypeWithRemoved(source *archetype, id componentID) *archetype {
	if targetID, ok := source.edge(id); ok {
		return w.archetypes[targetID]
	}
	target := w.archetypeForOwned(removeComponentID(source.ids, id))
	source.edges = setArchetypeEdge(source.edges, id, target.id)
	target.edges = setArchetypeEdge(target.edges, id, source.id)
	return target
}

func setArchetypeEdge(edges *archetypeEdges, id componentID, target uint32) *archetypeEdges {
	if edges == nil {
		edges = new(archetypeEdges)
		*edges = make(archetypeEdges, 0, 4)
	}
	values := *edges
	index := 0
	for index < len(values) && values[index].component < id {
		index++
	}
	if index < len(values) && values[index].component == id {
		values[index].target = target
		return edges
	}
	values = append(values, archetypeEdge{})
	copy(values[index+1:], values[index:])
	values[index] = archetypeEdge{component: id, target: target}
	*edges = values
	return edges
}

func (w *World) archetypeForIDs(ids []componentID, takeOwnership bool) *archetype {
	hash := hashComponentIDs(ids)
	for candidate := w.archetypesByHash[hash]; candidate != nil; candidate = candidate.nextHash {
		if slices.Equal(candidate.ids, ids) {
			return candidate
		}
	}
	if !takeOwnership {
		ids = slices.Clone(ids)
	}
	return w.createArchetype(hash, ids)
}

func (w *World) archetypeForBundle(entries []preparedBundleEntry) *archetype {
	hash := uint64(0xcbf29ce484222325)
	for _, entry := range entries {
		hash = hashComponentID(hash, entry.id)
	}
	for candidate := w.archetypesByHash[hash]; candidate != nil; candidate = candidate.nextHash {
		if len(candidate.ids) != len(entries) {
			continue
		}
		matches := true
		for index, entry := range entries {
			if candidate.ids[index] != entry.id {
				matches = false
				break
			}
		}
		if matches {
			return candidate
		}
	}
	ids := make([]componentID, len(entries))
	for index, entry := range entries {
		ids[index] = entry.id
	}
	return w.createArchetype(hash, ids)
}

func (w *World) createArchetype(hash uint64, ids []componentID) *archetype {
	archetype := &archetype{id: uint32(len(w.archetypes)), ids: ids, nextHash: w.archetypesByHash[hash]}
	if len(ids) > 0 {
		archetype.mask = make(componentMask, int(ids[len(ids)-1])/64+1)
	}
	archetype.columns = make([]*columnState, len(ids))
	for index, id := range ids {
		info := &w.componentInfos[id]
		archetype.mask[int(id)/64] |= uint64(1) << (uint(id) % 64)
		column, storage := info.newColumn()
		column.storage, column.world, column.id = storage, w, id
		archetype.columns[index] = column
		archetype.hasCleanup = archetype.hasCleanup || info.onRemove != nil
	}
	w.archetypes = append(w.archetypes, archetype)
	if archetype.id%64 == 0 {
		w.occupiedArchetypes = append(w.occupiedArchetypes, 0)
	}
	w.archetypesByHash[hash] = archetype
	return archetype
}

func (w *World) removeArchetypeRow(archetype *archetype, row int) {
	entity := archetype.entities[row]
	if archetype.hasCleanup {
		for index, id := range archetype.ids {
			if w.componentInfos[id].onRemove != nil {
				w.cleanupComponent(id, entity, archetype.columns[index], row)
			}
		}
	}
	for _, storage := range archetype.columns {
		storage.swapRemove(row)
	}
	w.removeArchetypeEntity(archetype, row)
}

func (w *World) removeArchetypeEntity(archetype *archetype, row int) {
	last := len(archetype.entities) - 1
	if !archetype.retiring && (last == 0 || cap(archetype.entities) > 64 && last <= cap(archetype.entities)/4) {
		archetype.retiring = true
		w.storageCandidates = append(w.storageCandidates, archetype)
	}
	moved := archetype.entities[last]
	archetype.entities[row] = moved
	archetype.entities = archetype.entities[:last]
	archetype.rowVersion = w.structureVersion + 1
	if last == 0 {
		w.occupiedArchetypes[archetype.id/64] &^= uint64(1) << (archetype.id % 64)
	}
	if row != last {
		index, _ := moved.Index()
		w.entities[index].row = uint32(row)
	}
}

func (w *World) assertStructuralMutationAllowed() {
	if w.activeComponentCleanups != 0 {
		panic("ecs: structural mutation during component cleanup; use Commands")
	}
	if w.activeQueryIterators != 0 {
		panic("ecs: structural mutation during query iteration; use Commands")
	}
}

func (w *World) nextChangeTick() Tick {
	w.changeTick++
	if w.changeTick == 0 {
		w.changeTick = 1
	}
	return w.changeTick
}

func (w *World) mutationTick() Tick {
	if w.activeChangeTick != 0 {
		return w.activeChangeTick
	}
	return w.nextChangeTick()
}
