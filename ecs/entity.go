package ecs

import "math"

// Entity is a generation-checked handle local to its originating World.
type Entity uint64

// PickingID returns the non-zero entity slot encoded into GPU picking targets.
// The value remains stable for the lifetime of the entity and can be resolved
// without maintaining a per-frame map.
func (e Entity) PickingID() uint32 {
	return uint32(e)
}

const invalidEntityIndex = math.MaxUint32

func makeEntity(index, generation uint32) Entity {
	return Entity(uint64(generation)<<32 | uint64(index+1))
}

// Index decodes the zero-based metadata slot. It does not validate liveness.
func (e Entity) Index() (uint32, bool) {
	low := uint32(e)
	if low == 0 {
		return 0, false
	}
	return low - 1, true
}

func (e Entity) generation() uint32 {
	return uint32(uint64(e) >> 32)
}
