package ecs

import (
	"iter"
	"reflect"

	"github.com/onix-engine/onix/internal/reuse"
)

type messageStore interface {
	advance()
}

type messageBuffer[T any] struct {
	older     []T
	newer     []T
	retention [2]reuse.Retention
	count     uint64
}

func (b *messageBuffer[T]) write(message T) {
	b.newer = append(b.newer, message)
	b.count++
}

// The two frames contain consecutive sequence numbers ending at count.
func (b *messageBuffer[T]) frameStarts() (older, newer uint64) {
	newer = b.count - uint64(len(b.newer))
	return newer - uint64(len(b.older)), newer
}

func (b *messageBuffer[T]) readInto(cursor *uint64, out []T) []T {
	olderStart, newerStart := b.frameStarts()
	start := max(*cursor, olderStart)
	if start >= b.count {
		*cursor = b.count
		return out[:0]
	}
	needed := b.count - start
	if uint64(cap(out)) < needed {
		out = make([]T, 0, needed)
	} else {
		out = out[:0]
	}
	if start < newerStart {
		offset := start - olderStart
		out = append(out, b.older[offset:]...)
		start = newerStart
	}
	if start < b.count {
		offset := start - newerStart
		out = append(out, b.newer[offset:]...)
	}
	*cursor = b.count
	return out
}

func (b *messageBuffer[T]) advance() {
	recycled := recycleMessages(b.older, &b.retention[0])
	b.older = b.newer
	b.newer = recycled
	b.retention[0], b.retention[1] = b.retention[1], b.retention[0]
}

func recycleMessages[T any](values []T, retention *reuse.Retention) []T {
	retention.Record(len(values))
	clear(values)
	return retention.Trim(values[:0], 64)
}

// MessageReader tracks consumption of one message type within one world.
// Its zero value starts at the oldest retained message. Consumers use separate
// readers; copying a reader copies its current position.
type MessageReader[T any] struct {
	cursor uint64
}

// ReadInto copies unread messages into dst and advances the reader.
// Pass nil for a fresh slice or reuse the returned slice on subsequent reads.
func (r *MessageReader[T]) ReadInto(world *World, dst []T) []T {
	if r == nil {
		panic("ecs: message reader is nil")
	}
	requireWorld(world)
	if b := world.messageBufferFor[T](); b != nil {
		return b.readInto(&r.cursor, dst)
	}
	r.cursor = 0
	return dst[:0]
}

// All visits unread messages without copying them. The reader consumes each
// message before yielding it, so break, return, and panic retain the remaining
// messages. Pointers are borrowed only for the current iteration body; do not
// advance message buffers during iteration. Use a separate reader per consumer.
func (r *MessageReader[T]) All(world *World) iter.Seq[*T] {
	// Keep iteration here so Go can inline direct consumers into this closure.
	return func(yield func(*T) bool) {
		if r == nil {
			panic("ecs: message reader is nil")
		}
		requireWorld(world)
		b := world.messageBufferFor[T]()
		if b == nil {
			r.cursor = 0
			return
		}
		cursor := &r.cursor
		olderStart, newerStart := b.frameStarts()
		start := max(*cursor, olderStart)
		if start < newerStart {
			offset := start - olderStart
			for index := int(offset); index < len(b.older); index++ {
				*cursor = olderStart + uint64(index) + 1
				if !yield(&b.older[index]) {
					return
				}
			}
			start = newerStart
		}
		if start < b.count {
			offset := start - newerStart
			for index := int(offset); index < len(b.newer); index++ {
				*cursor = newerStart + uint64(index) + 1
				if !yield(&b.newer[index]) {
					return
				}
			}
		}
		*cursor = b.count
	}
}

// Discard skips all currently retained messages for this reader in constant
// time. Other readers and messages written later are unaffected.
func (r *MessageReader[T]) Discard(world *World) {
	if r == nil {
		panic("ecs: message reader is nil")
	}
	requireWorld(world)
	if b := world.messageBufferFor[T](); b != nil {
		r.cursor = b.count
	} else {
		r.cursor = 0
	}
}

func (world *World) WriteMessage[T any](message T) {
	requireWorld(world)
	world.mutationVersion++
	b := world.messageBufferFor[T]()
	if b == nil {
		b = new(messageBuffer[T])
		storeTyped[messageStore](&world.messages, reflect.TypeFor[T](), b)
	}
	b.write(message)
}

func (world *World) AdvanceMessages() {
	requireWorld(world)
	for _, messages := range world.messages {
		messages.advance()
	}
}

type messageScratchKey[Tag, T any] struct{}

type messageScratch[T any] struct {
	older     []T
	scratch   Scratch[T]
	retention [2]reuse.Retention
}

func (s *messageScratch[T]) advance() {
	recycled := recycleMessages(s.older, &s.retention[0])
	s.older = s.scratch.Values
	s.scratch.Values = recycled
	s.retention[0], s.retention[1] = s.retention[1], s.retention[0]
}

// MessageScratch provides two-buffer storage for data borrowed by messages.
// Append to Values; AdvanceMessages retains it for the next message frame and
// recycles the older buffer. Tags isolate arenas even when T is identical.
// Do not overwrite borrowed values before two calls to AdvanceMessages.
func (world *World) MessageScratch[Tag, T any]() *Scratch[T] {
	requireWorld(world)
	key := reflect.TypeFor[messageScratchKey[Tag, T]]()
	if value, ok := world.messages[key]; ok {
		return &value.(*messageScratch[T]).scratch
	}
	value := &messageScratch[T]{}
	storeTyped[messageStore](&world.messages, key, value)
	return &value.scratch
}

func (world *World) messageBufferFor[T any]() *messageBuffer[T] {
	typ := reflect.TypeFor[T]()
	if store, ok := world.messages[typ]; ok {
		return store.(*messageBuffer[T])
	}
	return nil
}
