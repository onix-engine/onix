package reuse

import (
	"reflect"
	"unsafe"
)

// ResizeSlice replaces an addressable slice with an exact-size allocation.
// Grow, MakeSlice and Copy use the actual element type, including its GC bitmap.
// The typed pointer in the header preserves the write barrier on replacement.
func ResizeSlice(dst reflect.Value, length, capacity int) unsafe.Pointer {
	type sliceHeader struct {
		data unsafe.Pointer
		len  int
		cap  int
	}
	if dst.Kind() != reflect.Slice || !dst.CanSet() || length < 0 || length > capacity {
		panic("reuse: invalid slice resize")
	}
	header := (*sliceHeader)(unsafe.Pointer(dst.UnsafeAddr()))
	switch {
	case capacity == 0:
		// Keep empty resource slices distinct from nil slices.
		header.data = unsafe.Pointer(unsafe.SliceData([]byte{}))
	case header.data == nil:
		// Grow the destination directly to avoid allocating a temporary header.
		dst.Grow(capacity)
	default:
		next := reflect.MakeSlice(dst.Type(), capacity, capacity)
		reflect.Copy(next, dst)
		header.data = unsafe.Pointer(next.Index(0).UnsafeAddr())
	}
	header.len, header.cap = length, capacity
	return header.data
}
