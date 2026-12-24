package ecs

import (
	"reflect"

	"github.com/onix-engine/onix/internal/reuse"
)

type Scratch[T any] struct {
	Values      []T
	previousLen int
}

// ReleaseUnused clears references in the portion used by the previous frame
// that was not overwritten in the current frame.
func (s *Scratch[T]) ReleaseUnused() {
	if s == nil || s.previousLen <= len(s.Values) {
		return
	}
	clear(s.Values[len(s.Values):min(s.previousLen, cap(s.Values))])
	s.previousLen = len(s.Values)
}

// Reserve truncates the buffer to empty and grows it to hold want values.
// Growth is geometric so a slowly rising entity count does not reallocate each frame.
func (s *Scratch[T]) Reserve(want int) []T {
	if cap(s.Values) < want {
		s.Values = make([]T, 0, max(want, cap(s.Values)*2))
	}
	return s.Values[:0]
}

// Distinct key types keep persistent values, slices and maps independent even
// when they share tags and their element types contain pointers.
type valueCacheKey[Tag, T any] struct{}
type sliceCacheKey[Tag, T any] struct{}
type mapCacheKey[Tag any, K comparable, V any] struct{}

type sliceScratch[T any] struct {
	scratch   Scratch[T]
	retention reuse.Retention
	used      bool
}

func (s *sliceScratch[T]) MaintainCache() {
	values := &s.scratch
	if s.used {
		values.ReleaseUnused()
	} else {
		clear(values.Values[:min(cap(values.Values), max(len(values.Values), values.previousLen))])
		values.Values = values.Values[:0]
	}
	values.Values = s.retention.Trim(values.Values, 64)
	values.previousLen = len(values.Values)
	s.used = false
}

type mapScratch[K comparable, V any] struct {
	values    map[K]V
	retention reuse.Retention
	capacity  int
	used      bool
	idle      uint8
}

func (s *mapScratch[K, V]) MaintainCache() {
	if !s.used {
		clear(s.values)
		if s.idle < reuse.RetentionFrames {
			s.idle++
		}
		if s.idle == reuse.RetentionFrames {
			s.values, s.capacity, s.retention = nil, 0, reuse.Retention{}
			return
		}
	} else {
		s.idle = 0
	}
	s.capacity = max(s.capacity, len(s.values))
	if target := s.retention.TrimCapacity(s.capacity, len(s.values), 64); target != 0 {
		if target < 0 {
			s.values, s.capacity = nil, 0
		} else {
			values := make(map[K]V, target)
			for key, value := range s.values {
				values[key] = value
			}
			s.values, s.capacity = values, target
		}
	}
	s.used = false
}

func (world *World) FrameValue[Tag, T any]() *T {
	requireWorld(world)
	return cachedValue[Tag, T](world.frameScratch)
}

func cachedValue[Tag, T any](values map[reflect.Type]any) *T {
	key := reflect.TypeFor[valueCacheKey[Tag, T]]()
	if value, ok := values[key]; ok {
		return value.(*T)
	}
	value := new(T)
	values[key] = value
	return value
}

// Keep the map insertion and write barrier shared across scratch buffers.
//
//go:noinline
func (world *World) storeScratch(key reflect.Type, value any) {
	world.frameScratch[key] = value
}

// FrameScratch borrows reusable storage until the next call with the same
// types or World.Maintain. Maintenance clears idle references and trims peaks.
func (world *World) FrameScratch[Tag, T any]() *Scratch[T] {
	requireWorld(world)
	key := reflect.TypeFor[sliceCacheKey[Tag, T]]()
	if value, ok := world.frameScratch[key]; ok {
		owner := value.(*sliceScratch[T])
		scratch := &owner.scratch
		if owner.used {
			owner.retention.Record(len(scratch.Values))
		}
		scratch.previousLen = max(scratch.previousLen, len(scratch.Values))
		scratch.Values = scratch.Values[:0]
		owner.used = true
		return scratch
	}
	owner := &sliceScratch[T]{used: true}
	world.storeScratch(key, owner)
	return &owner.scratch
}

// FrameScratchMap returns a per-frame map that is cleared on every call. Maps
// are borrowed until the next call or World.Maintain. Maintenance releases
// idle references and sustained historical peaks without allocating every frame.
func (world *World) FrameScratchMap[Tag any, K comparable, V any]() map[K]V {
	requireWorld(world)
	key := reflect.TypeFor[mapCacheKey[Tag, K, V]]()
	if value, ok := world.frameScratch[key]; ok {
		scratch := value.(*mapScratch[K, V])
		if scratch.used {
			scratch.capacity = max(scratch.capacity, len(scratch.values))
			scratch.retention.Record(len(scratch.values))
		}
		clear(scratch.values)
		if scratch.values == nil {
			scratch.values = make(map[K]V)
		}
		scratch.used = true
		return scratch.values
	}
	scratch := &mapScratch[K, V]{values: make(map[K]V), used: true}
	world.storeScratch(key, scratch)
	return scratch.values
}
