package module

import (
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/scene"
)

type RenderOutputHandle = scene.RenderOutputHandle

// SetVisual borrows a handle and retains a separate lease for this slot. A
// reply value is borrowed only until its callback returns. Empty clears it.
func (s Slot) SetVisual(handle RenderOutputHandle) error {
	if !s.context.Alive() {
		return ErrDisposed
	}
	if !s.context.scene.running() {
		return ErrUnavailable
	}
	state := &s.context.slots[s.index]
	if state.value.Type != project.VisualValue {
		return ErrType
	}
	if !state.observerCapacity(s.context.runtime) {
		return ErrQueueFull
	}
	var lease RenderOutputHandle
	var err error
	if !handle.Empty() {
		lease, err = handle.Retain()
		if err != nil {
			return err
		}
	}
	output := s.context.runtime.world.GetMut[scene.RenderOutput2D](state.entity)
	if output == nil {
		_ = lease.Release()
		return ErrUnavailable
	}
	previous := output.Handle
	output.Handle = lease
	state.revision++
	state.notify(s.context)
	if s.context.runtime.options.Wake != nil {
		s.context.runtime.options.Wake()
	}
	return previous.Release()
}

// Visual is a borrowed view of the slot's lease, not ownership of that lease.
func (s Slot) Visual() (RenderOutputHandle, bool) {
	if !s.context.Alive() || s.context.slots[s.index].value.Type != project.VisualValue {
		return RenderOutputHandle{}, false
	}
	output, ok := s.context.runtime.world.Get[scene.RenderOutput2D](s.context.slots[s.index].entity)
	return output.Handle, ok
}
