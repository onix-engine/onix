package physics

import "math"

// Keep integration proportional to the number of dynamic and kinematic
// bodies. Swapping the last index into a removed slot keeps edits O(1).
type movingBodies struct {
	indices []uint32
	slots   []uint32 // one-based position in indices, zero for static or removed bodies
}

func (m *movingBodies) reserve(count int) {
	if count > 0 && m.indices == nil && m.slots == nil {
		// Share the initial allocation, but allow either list to grow independently.
		storage := make([]uint32, 2*count)
		m.indices, m.slots = storage[:0:count], storage[count:count]
		return
	}
	m.indices = growCapacity(m.indices, count)
	m.slots = growCapacity(m.slots, count)
}

func (m *movingBodies) set(index uint32, kind BodyType) {
	if int(index) >= len(m.slots) {
		if kind == BodyStatic {
			return
		}
		m.slots = growCapacity(m.slots, int(index)+1)[:index+1]
	}
	slot := m.slots[index]
	if kind != BodyStatic {
		if slot == 0 {
			m.indices = append(m.indices, index)
			m.slots[index] = uint32(len(m.indices))
		}
	} else if slot != 0 {
		last := m.indices[len(m.indices)-1]
		m.indices[slot-1], m.slots[last] = last, slot
		m.indices = m.indices[:len(m.indices)-1]
		m.slots[index] = 0
	}
}

func dampingFactor(damping, delta float64) float64 {
	if damping <= 0 || damping >= 1 {
		return 1
	}
	return math.Pow(damping, delta)
}
