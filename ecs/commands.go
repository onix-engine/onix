package ecs

import (
	"reflect"
	"slices"
	"strconv"

	"github.com/onix-engine/onix/internal/errutil"
)

type commandKind uint8

const (
	commandApply commandKind = iota
	commandDespawn
	commandSpawn
	commandSpawnPrepared
)

type commandStream interface {
	apply(*World, Entity, int) error
	truncate(int) bool
}

type commandValue interface {
	apply(*World, Entity) error
}

type insertCommand[T any] struct{ value T }

func (v insertCommand[T]) apply(world *World, entity Entity) error {
	return world.Insert(entity, v.value)
}

// Removals require only a type. Resolve it at execution time so a preceding
// queued insert can register a previously unknown component.
type removeCommand[T any] struct{}

func (removeCommand[T]) apply(world *World, entity Entity) error {
	world.Discard(entity, Type[T]())
	return nil
}

type valueCommandStream[T commandValue] struct {
	values []T
	id     uint32
}

func (s *valueCommandStream[T]) apply(world *World, entity Entity, index int) error {
	if isMarker[T]() {
		var value T
		return value.apply(world, entity)
	}
	return s.values[index].apply(world, entity)
}

func (commands *Commands) queueCommandValue[T commandValue](entity Entity, value T) {
	if commands == nil {
		panic("ecs: commands is nil")
	}
	stream := commands.commandStreamFor[T]()
	index := len(stream.values)
	if !isMarker[T]() {
		stream.values = append(stream.values, value)
	}
	commands.queueApply(entity, stream.id, index, !isMarker[T]() && index == 0)
}

// Share both queue growth paths across command types. Only a stream's first
// payload activates it for cleanup. Marker commands have no payload.
//
//go:noinline
func (c *Commands) queueApply(entity Entity, id uint32, index int, activate bool) {
	if activate {
		c.activeStreams = append(c.activeStreams, id)
	}
	c.queue = append(c.queue, queuedCommand{kind: commandApply, entity: entity, data: id, valueIndex: index})
}

// truncate reports whether rollback removed the stream's first payload.
func (s *valueCommandStream[T]) truncate(length int) bool {
	clear(s.values[length:])
	s.values = s.values[:length]
	return !isMarker[T]() && length == 0
}

type queuedCommand struct {
	entity     Entity
	valueIndex int
	// data is a stream ID, or the component count for commandSpawn. Keeping
	// references in the shared stream list makes the queue pointer-free.
	data        uint32
	kind        commandKind
	hasBuilders bool // commandSpawn
}

type queuedSpawns struct {
	entries  []preparedBundleEntry
	bindings []*bundleBinding
}

type Commands struct {
	world         *World
	queue         []queuedCommand
	spawns        queuedSpawns
	streams       map[reflect.Type]commandStream
	streamList    []commandStream
	activeStreams []uint32 // streams with queued values; capacity is reused
	flushing      bool
}

func (c *Commands) checkpoint() int {
	if c == nil {
		panic("ecs: commands is nil")
	}
	return len(c.queue)
}

// Reserve grows command queue storage without changing its contents. It
// avoids queue backing-array growth when a system knows its command burst.
func (c *Commands) Reserve(capacity int) {
	if c == nil {
		panic("ecs: commands is nil")
	}
	if capacity > cap(c.queue) {
		c.queue = slices.Grow(c.queue, capacity-len(c.queue))
	}
}

func (c *Commands) discardFrom(index int) {
	if c == nil {
		panic("ecs: commands is nil")
	}
	if index < 0 || index > len(c.queue) {
		panic("ecs: invalid command checkpoint")
	}
	// Unwind only the discarded suffix. Each payload index records its
	// stream length before the append. Streams deactivate in reverse order.
	for i := len(c.queue) - 1; i >= index; i-- {
		queued := c.queue[i]
		switch queued.kind {
		case commandApply:
			if c.streamList[queued.data].truncate(queued.valueIndex) {
				c.activeStreams = c.activeStreams[:len(c.activeStreams)-1]
			}
		case commandSpawn:
			c.world.cancelReserved(queued.entity)
			clear(c.spawns.entries[queued.valueIndex:])
			c.spawns.entries = c.spawns.entries[:queued.valueIndex]
		case commandSpawnPrepared:
			c.world.cancelReserved(queued.entity)
			c.spawns.bindings[queued.valueIndex] = nil
			c.spawns.bindings = c.spawns.bindings[:queued.valueIndex]
		}
	}
	clear(c.queue[index:])
	c.queue = c.queue[:index]
}

func (w *World) Commands() *Commands {
	requireWorld(w)
	return &w.commands
}

func (commands *Commands) Insert[T any](entity Entity, value T) {
	commands.queueCommandValue(entity, insertCommand[T]{value: value})
}

func (commands *Commands) Remove[T any](entity Entity) {
	commands.queueCommandValue(entity, removeCommand[T]{})
}

func (commands *Commands) Despawn(entity Entity) {
	if commands == nil {
		panic("ecs: commands is nil")
	}
	commands.queue = append(commands.queue, queuedCommand{kind: commandDespawn, entity: entity})
}

func (commands *Commands) Spawn(bundle Bundle) Entity {
	if commands == nil {
		panic("ecs: commands is nil")
	}
	if commands.world == nil {
		panic("ecs: commands is not attached to a world")
	}
	start := len(commands.spawns.entries)
	defer func() {
		if value := recover(); value != nil {
			clear(commands.spawns.entries[start:])
			commands.spawns.entries = commands.spawns.entries[:start]
			panic(value)
		}
	}()
	count := len(bundle.entries)
	if uint64(count) > uint64(^uint32(0)) {
		panic("ecs: command spawn component capacity exhausted")
	}
	commands.spawns.entries = slices.Grow(commands.spawns.entries, count)[:start+count]
	hasBuilders := commands.world.prepareBundle(bundle, commands.spawns.entries[start:])
	entity := commands.world.reserveEntity()
	commands.queue = append(commands.queue, queuedCommand{
		kind:        commandSpawn,
		entity:      entity,
		valueIndex:  start,
		data:        uint32(count),
		hasBuilders: hasBuilders,
	})
	return entity
}

// SpawnPrepared reserves an entity and queues a reference to its bundle binding.
func (commands *Commands) SpawnPrepared(bundle PreparedBundle) Entity {
	if commands == nil {
		panic("ecs: commands is nil")
	}
	if commands.world == nil {
		panic("ecs: commands is not attached to a world")
	}
	binding := bundle.forWorld(commands.world)
	entity := commands.world.reserveEntity()
	index := len(commands.spawns.bindings)
	commands.spawns.bindings = append(commands.spawns.bindings, binding)
	commands.queue = append(commands.queue, queuedCommand{
		kind:       commandSpawnPrepared,
		entity:     entity,
		valueIndex: index,
	})
	return entity
}

func (commands *Commands) commandStreamFor[T commandValue]() *valueCommandStream[T] {
	typ := reflect.TypeFor[T]()
	if stream, ok := commands.streams[typ]; ok {
		return stream.(*valueCommandStream[T])
	}
	stream := new(valueCommandStream[T])
	stream.id = commands.registerStream(typ, stream)
	return stream
}

// Keep registry growth and map insertion out of every typed lookup.
//
//go:noinline
func (c *Commands) registerStream(typ reflect.Type, stream commandStream) uint32 {
	if c.streams == nil {
		c.streams = make(map[reflect.Type]commandStream)
	}
	if uint64(len(c.streamList)) > uint64(^uint32(0)) {
		panic("ecs: command stream capacity exhausted")
	}
	id := uint32(len(c.streamList))
	c.streamList = append(c.streamList, stream)
	c.streams[typ] = stream
	return id
}

func (c queuedCommand) apply(world *World) error {
	switch c.kind {
	case commandApply:
		return world.commands.streamList[c.data].apply(world, c.entity, c.valueIndex)
	case commandDespawn:
		world.Despawn(c.entity)
		return nil
	case commandSpawn:
		entries := world.commands.spawns.entries[c.valueIndex : c.valueIndex+int(c.data)]
		world.spawnReserved(c.entity, entries, c.hasBuilders, nil)
		return nil
	case commandSpawnPrepared:
		world.commands.spawns.bindings[c.valueIndex].spawnReserved(c.entity)
		return nil
	default:
		panic("ecs: unknown command kind")
	}
}

// FlushCommands applies commands in FIFO order, including commands appended
// by builders and cleanup hooks. On error or panic the unprocessed tail is
// discarded and its reservations are released. Applied changes remain visible.
func (w *World) FlushCommands() error {
	requireWorld(w)
	w.assertStructuralMutationAllowed()
	c := &w.commands
	if c.flushing {
		panic("ecs: recursive command flush")
	}
	if len(c.queue) == 0 {
		return nil
	}
	c.flushing = true
	next := 0
	defer func() {
		c.flushing = false
		for _, pending := range c.queue[next:] {
			if pending.kind == commandSpawn || pending.kind == commandSpawnPrepared {
				w.cancelReserved(pending.entity)
			}
		}
		clear(c.queue)
		c.queue = c.queue[:0]
		c.resetStorage()
	}()
	// Callbacks may grow the queue and relocate its backing array.
	for ; next < len(c.queue); next++ {
		if err := c.queue[next].apply(w); err != nil {
			return errutil.Wrap("ecs: apply command "+strconv.Itoa(next)+": ", err)
		}
	}
	return nil
}

func (c *Commands) resetStorage() {
	for _, id := range c.activeStreams {
		c.streamList[id].truncate(0)
	}
	c.activeStreams = c.activeStreams[:0]
	clear(c.spawns.entries)
	c.spawns.entries = c.spawns.entries[:0]
	clear(c.spawns.bindings)
	c.spawns.bindings = c.spawns.bindings[:0]
}
