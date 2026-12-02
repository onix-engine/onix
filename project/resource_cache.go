package project

import (
	"errors"
	iofs "io/fs"
	"sync"
	"sync/atomic"
)

type cacheStatistics struct {
	Hits     uint64
	Misses   uint64
	Resident uint64
}

type cacheEntryState uint8

const (
	cacheEntryEmpty cacheEntryState = iota
	cacheEntryLoading
	cacheEntryReady
	cacheEntryClosed
)

type cacheEntryStatus struct {
	err   error
	wait  chan struct{}
	mu    sync.Mutex
	state cacheEntryState
}

type cacheEntry[T any] struct {
	load    func() (T, error)
	dispose func(T) error
	value   T
	status  cacheEntryStatus
}

type resourceCache[K comparable, T any] struct {
	entries  map[K]*cacheEntry[T]
	counters cacheCounters
	mu       sync.RWMutex
	closed   bool
}

type cacheCounters struct {
	hits     atomic.Uint64
	misses   atomic.Uint64
	resident atomic.Uint64
}

func newResourceCache[K comparable, T any](capacity int) *resourceCache[K, T] {
	return &resourceCache[K, T]{entries: make(map[K]*cacheEntry[T], capacity)}
}

func (c *resourceCache[K, T]) register(key K, load func() (T, error), dispose func(T) error) error {
	if c == nil || load == nil {
		return iofs.ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return iofs.ErrClosed
	}
	if c.entries == nil {
		c.entries = make(map[K]*cacheEntry[T])
	}
	if _, exists := c.entries[key]; exists {
		return iofs.ErrExist
	}
	c.entries[key] = &cacheEntry[T]{load: load, dispose: dispose}
	return nil
}

func (c *resourceCache[K, T]) get(key K) (T, bool, error) {
	if c == nil {
		var zero T
		return zero, false, iofs.ErrClosed
	}
	c.mu.RLock()
	if c.closed {
		c.mu.RUnlock()
		var zero T
		return zero, false, iofs.ErrClosed
	}
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok {
		var zero T
		return zero, false, nil
	}
	value, err := entry.resolve(&c.counters)
	return value, true, err
}

func (c *resourceCache[K, T]) load(key K, load func() (T, error), dispose func(T) error) (T, error) {
	if c == nil || load == nil {
		var zero T
		return zero, iofs.ErrInvalid
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		var zero T
		return zero, iofs.ErrClosed
	}
	entry := c.entries[key]
	if entry == nil {
		if c.entries == nil {
			c.entries = make(map[K]*cacheEntry[T])
		}
		entry = &cacheEntry[T]{load: load, dispose: dispose}
		c.entries[key] = entry
	}
	c.mu.Unlock()
	return entry.resolve(&c.counters)
}

func (c *resourceCache[K, T]) len() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	length := len(c.entries)
	c.mu.RUnlock()
	return length
}

func (c *resourceCache[K, T]) statistics() cacheStatistics {
	if c == nil {
		return cacheStatistics{}
	}
	return cacheStatistics{Hits: c.counters.hits.Load(), Misses: c.counters.misses.Load(), Resident: c.counters.resident.Load()}
}

func (c *resourceCache[K, T]) disposeResources() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	entries := c.entries
	c.entries = nil
	c.mu.Unlock()

	var errs []error
	for _, entry := range entries {
		if err := entry.close(&c.counters); err != nil {
			errs = append(errs, err)
		}
	}
	return joinCacheErrors(errs...)
}

// Keep errors.Join's allocation and wrapping code shared by all cache types.
//
//go:noinline
func joinCacheErrors(errs ...error) error { return errors.Join(errs...) }

// lockIdle returns with the entry locked after any in-flight load finishes.
// A reader counts a hit once, even if it waits through successive retries.
func (s *cacheEntryStatus) lockIdle(hits *atomic.Uint64) {
	s.mu.Lock()
	if hits != nil && (s.state == cacheEntryReady || s.state == cacheEntryLoading) {
		hits.Add(1)
	}
	for s.state == cacheEntryLoading {
		wait := s.wait
		s.mu.Unlock()
		<-wait
		s.mu.Lock()
	}
}

func (e *cacheEntry[T]) resolve(counters *cacheCounters) (T, error) {
	s := &e.status
	s.lockIdle(&counters.hits)
	if s.state == cacheEntryReady {
		value, err := e.value, s.err
		s.mu.Unlock()
		return value, err
	}
	if s.state == cacheEntryEmpty {
		counters.misses.Add(1)
	}
	load := e.load
	if load == nil {
		var zero T
		s.mu.Unlock()
		return zero, iofs.ErrClosed
	}
	s.state, s.wait = cacheEntryLoading, make(chan struct{})
	s.mu.Unlock()

	value, err := load()
	s.mu.Lock()
	if s.finishLoad(err, counters) {
		e.value, e.load = value, nil
	}
	s.mu.Unlock()
	return value, err
}

// The loader holds the mutex until it has also published the typed value.
func (s *cacheEntryStatus) finishLoad(err error, counters *cacheCounters) bool {
	close(s.wait)
	s.wait = nil
	if retryableResourceError(err) {
		s.state = cacheEntryEmpty
		return false
	}
	s.state, s.err = cacheEntryReady, err
	if err == nil {
		counters.resident.Add(1)
	}
	return true
}

func (e *cacheEntry[T]) close(counters *cacheCounters) error {
	s := &e.status
	s.lockIdle(nil)
	loaded := s.state == cacheEntryReady && s.err == nil
	value, dispose := e.value, e.dispose
	var zero T
	e.value, e.load, e.dispose = zero, nil, nil
	s.state, s.err = cacheEntryClosed, nil
	s.mu.Unlock()
	if loaded {
		counters.resident.Add(^uint64(0))
		if dispose != nil {
			return dispose(value)
		}
	}
	return nil
}
