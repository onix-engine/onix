package ecs

// ComponentAccess provides explicit per-component change tracking. Query accesses
// expire after iteration; binding accesses expire after structural mutation.
type ComponentAccess[T any] struct {
	value *T
	state *columnState
	// Pack the two uint32 values into one register when passing query rows.
	rowTick uint64
}

// Direct access has no iteration tick. Mut obtains one only on a write.
func (column *typedColumn[T]) access(row uint32) ComponentAccess[T] {
	if column == nil {
		return ComponentAccess[T]{}
	}
	return ComponentAccess[T]{value: &column.values[row], state: &column.state, rowTick: uint64(row)}
}

func (a ComponentAccess[T]) Get() T {
	return *a.value
}

// Ref returns a read-only component reference without marking it changed.
func (a ComponentAccess[T]) Ref() *T {
	return a.value
}

func (a ComponentAccess[T]) Mut() *T {
	a.state.markChanged(int(uint32(a.rowTick)), Tick(a.rowTick>>32))
	return a.value
}

// CommitComponent writes only when the value differs. Query accesses use their
// query tick; bindings obtain a mutation tick only when a value actually changes.
func CommitComponent[T comparable](access ComponentAccess[T], value T) bool {
	if access.value == nil || *access.value == value {
		return false
	}
	*access.Mut() = value
	return true
}
