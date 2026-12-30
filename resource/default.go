package resource

import (
	"errors"
	"io/fs"
	"sync"
)

var openDefault func() error

// RegisterDefaultLoader is called once by the generated package initializer.
// Defer catalog verification and required package I/O until the host is visible.
func RegisterDefaultLoader(load func() error) {
	openDefault = sync.OnceValue(load)
}

// OpenDefault mounts the generated project once, sharing the result across callers.
func OpenDefault() error {
	if openDefault != nil {
		return openDefault()
	}
	return nil
}

var defaultSource struct {
	source fs.FS
	sync.RWMutex
}

// SetDefault mounts a project root. All names are relative to that root.
func SetDefault(source fs.FS) error {
	if source == nil {
		return errors.New("resource: default source is nil")
	}
	defaultSource.Lock()
	defaultSource.source = source
	defaultSource.Unlock()
	return nil
}

func Default() (fs.FS, bool) {
	defaultSource.RLock()
	source := defaultSource.source
	defaultSource.RUnlock()
	return source, source != nil
}

func PreloadDefaultPackage(name string) error {
	manager, ok := DefaultManager()
	if !ok {
		return errors.New("resource: default source is not a package manager")
	}
	return manager.Preload(name)
}

func LoadDefaultPackage(name string) error {
	manager, ok := DefaultManager()
	if !ok {
		return errors.New("resource: default source is not a package manager")
	}
	return manager.Load(name)
}

func MountDefaultPackage(name string, data []byte) error {
	manager, ok := DefaultManager()
	if !ok {
		return errors.New("resource: default source is not a package manager")
	}
	return manager.MountBytes(name, data)
}

func DefaultManager() (*Manager, bool) {
	defaultSource.RLock()
	manager, _ := defaultSource.source.(*Manager)
	defaultSource.RUnlock()
	return manager, manager != nil
}
