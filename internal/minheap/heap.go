// Package minheap supplies a reusable priority queue for ordered values.
package minheap

import "cmp"

// Heap keeps the smallest value available without rescanning the queue.
// Its backing slice is reserved by the caller and reused for every push/pop.
type Heap[T cmp.Ordered] []T

func (heap Heap[T]) Init() {
	for index := len(heap)/2 - 1; index >= 0; index-- {
		heap.siftDown(index)
	}
}

func (heap *Heap[T]) Push(value T) {
	*heap = append(*heap, value)
	index := len(*heap) - 1
	for index > 0 {
		parent := (index - 1) / 2
		if !cmp.Less(value, (*heap)[parent]) {
			break
		}
		(*heap)[index] = (*heap)[parent]
		index = parent
	}
	(*heap)[index] = value
}

func (heap *Heap[T]) Pop() T {
	value := (*heap)[0]
	last := len(*heap) - 1
	(*heap)[0] = (*heap)[last]
	var zero T
	(*heap)[last] = zero
	*heap = (*heap)[:last]
	if last > 0 {
		heap.siftDown(0)
	}
	return value
}

func (heap Heap[T]) siftDown(index int) {
	value := heap[index]
	for child := index*2 + 1; child < len(heap); child = index*2 + 1 {
		if child+1 < len(heap) && cmp.Less(heap[child+1], heap[child]) {
			child++
		}
		if !cmp.Less(heap[child], value) {
			break
		}
		heap[index] = heap[child]
		index = child
	}
	heap[index] = value
}
