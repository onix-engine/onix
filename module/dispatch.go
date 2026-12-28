package module

import (
	"slices"

	"github.com/onix-engine/onix/internal/minheap"
)

// Each scene preparation has its own clock, queues and pending requests.
// Request and delivery identities remain unique across both workspaces.
type dispatchState struct {
	preparing   *Scene
	queues      [2][]envelope
	changes     []*stateChange
	readyStates minheap.Heap[uint64]
	requestTable
	switchResults int // Engine notifications in the current write queue.
	tick          uint64
	write         uint8
}

func (d *dispatchState) init(capacity int) {
	d.pendingFirst, d.pendingLast = -1, -1
	if d.queues[0] == nil {
		for i := range d.queues {
			d.queues[i] = make([]envelope, 0, capacity)
		}
	}
}

func (r *Runtime) beginPreparation(target *Scene) {
	r.dispatchState = &r.prepareWorkspace
	r.dispatchState.init(r.options.EventCapacity)
	r.preparing = target
	r.tick = r.foreground.tick
}

func (r *Runtime) endPreparation() {
	r.clearDispatch()
	r.preparing = nil
	r.dispatchState = &r.foreground
	r.scopeDirty = true
	r.SyncScopes()
}

// Failed startup hooks can leave both queues and requests outstanding.
func (r *Runtime) clearDispatch() {
	r.clearPending()
	r.clearChanges()
	r.write = 0
	r.switchResults = 0
	for i, queue := range r.queues {
		r.resetBuffer(r.buffer() + uint8(i))
		for j := range queue {
			if cb := queue[j].callback; cb != nil {
				cb.queued = false
			}
			queue[j] = envelope{}
		}
		r.queues[i] = queue[:0]
	}
}

// A runtime has one foreground scene. Its ordinary messages and requests
// cannot cross an activation. Only engine switch results for live scenes may
// survive, even if another switch happens before the next Dispatch.
func (r *Runtime) discardActivation() {
	r.clearPending()
	r.clearChanges()
	if r.Queued() == 0 {
		return
	}
	read, buffer := r.write, r.buffer()
	r.write ^= 1
	for _, e := range r.queues[read] {
		if e.kind == switchEvent && e.target.Alive() {
			s := e.store.(*store[SceneSwitchResult])
			r.storePayload(s, s.values[buffer][e.value], e)
		} else if e.callback != nil {
			e.callback.queued = false
		}
	}
	r.switchResults = r.Queued()
	clear(r.queues[read])
	r.queues[read] = r.queues[read][:0]
	r.resetBuffer(buffer)
}

// Each registered type appears at most once per bank. Reserve on registration
// so enqueue needs no allocation for bookkeeping, even on its first use.
func reserveUsedBuffers[T any](buffers *[4][]T, count int) {
	for i := range buffers {
		buffers[i] = slices.Grow(buffers[i], count-len(buffers[i]))
	}
}

// Foreground and scene preparation use separate payload banks.
func (r *dispatchState) buffer() uint8 {
	if r.preparing != nil {
		return r.write + 2
	}
	return r.write
}

func (r *Runtime) resetBuffer(buffer uint8) {
	for _, storage := range r.usedStores[buffer] {
		storage.reset(buffer)
	}
	clear(r.usedStores[buffer])
	r.usedStores[buffer] = r.usedStores[buffer][:0]
	for _, slots := range r.usedSlots[buffer] {
		slots.reset(buffer)
	}
	clear(r.usedSlots[buffer])
	r.usedSlots[buffer] = r.usedSlots[buffer][:0]
}

func (r *Runtime) eventSpace() int {
	return r.options.EventCapacity - (r.Queued() - r.switchResults)
}

func (r *Runtime) hasQueueSpace() bool {
	return !r.closed && r.eventSpace() > 0
}

// Dispatch freezes exactly one batch per logic tick. Replies/actions emitted by
// callbacks are in the other buffer and cannot recurse into this batch.
func (r *Runtime) Dispatch() error {
	if err := r.checkStep(); err != nil {
		return err
	}
	return r.dispatchBatch()
}

func (r *Runtime) dispatchBatch() error {
	r.busy = true
	r.tick++
	read := r.write
	buffer := r.buffer()
	r.write ^= 1
	r.switchResults = 0
	var result error
	for _, e := range r.queues[read] {
		if e.callback != nil {
			e.callback.queued = false
			if e.source.running() && (e.kind == slotChangeEvent || e.source.enabled) {
				result = joinError(result, e.callback.handle(e.source, e.buffer, e.value))
			}
			continue
		}
		if e.kind == slotEvent {
			if !e.target.running() {
				continue
			}
			err := ErrReadOnly
			if e.target.definition.Slots[e.slotIndex].Writable {
				slot := Slot{context: e.target, index: e.slotIndex}
				err = slot.Set(e.slotBuffer.values[e.buffer][e.value])
			}
			result = joinError(result, err)
			continue
		}
		if e.kind == replyEvent {
			p := r.lookupPending(e.pending, e.id)
			if p == nil || p.failure != nil || !p.source.running() {
				continue
			}
			var failure error
			if p.revision.stale() {
				failure = ErrStaleRevision
			}
			r.releasePending(e.pending)
			result = joinError(result, e.deliver(failure))
			continue
		}
		if !e.source.acceptsEvent(e.kind) {
			continue
		}
		if e.kind == requestEvent {
			p := r.lookupPending(e.pending, e.id)
			if p == nil || p.failure != nil || r.tick >= p.deadline || p.target != e.target {
				continue
			}
		}
		if e.target.acceptsEvent(e.kind) {
			result = joinError(result, e.deliver(nil))
		}
	}
	clear(r.queues[read])
	r.queues[read] = r.queues[read][:0]
	r.resetBuffer(buffer)
	result = joinError(result, r.expireRequests())
	r.busy = false
	return joinError(result, r.flushStructural())
}

// Queued includes engine switch results, which have their own capacity.
func (r *Runtime) Queued() int { return len(r.queues[r.write]) }
