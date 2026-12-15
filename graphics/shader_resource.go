package graphics

import (
	"errors"
	"sync/atomic"

	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/render"
)

var shaderBatchCounter atomic.Uint64

type shaderResource[R render.ShaderResource, D render.Driver] struct {
	ops         *shaderResourceOps[R, D]
	residencies render.DeviceValues[render.Handle[R]]
	descriptor  render.ShaderDescriptor
	batchKey    uint64
	disposed    bool
}

type shaderResourceOps[R render.ShaderResource, D render.Driver] struct {
	create      func(D, render.ShaderDescriptor) (render.Handle[R], error)
	destroy     func(D, render.Handle[R]) error
	kind        string
	unsupported string
	disposed    string
}

func newShaderResource[R render.ShaderResource, D render.Driver](descriptor render.ShaderDescriptor, ops *shaderResourceOps[R, D]) (*shaderResource[R, D], error) {
	if err := descriptor.Validate(); err != nil {
		return nil, err
	}
	return &shaderResource[R, D]{descriptor: descriptor, batchKey: shaderBatchCounter.Add(1), ops: ops}, nil
}

func (s *shaderResource[R, D]) Descriptor() render.ShaderDescriptor {
	if s == nil {
		return render.ShaderDescriptor{}
	}
	return s.descriptor
}

func (s *shaderResource[R, D]) BatchKey() uint64 {
	if s == nil {
		return 0
	}
	return s.batchKey
}

func (s *shaderResource[R, D]) RenderHandleFor(device *render.Device) (render.Handle[R], error) {
	if s == nil || s.ops == nil {
		return render.Handle[R]{}, ErrUploadUnavailable
	}
	if s.disposed {
		return render.Handle[R]{}, errors.New(s.ops.disposed)
	}
	return residentHandle(device, &s.residencies, s.upload)
}

func (s *shaderResource[R, D]) upload(driver render.Driver) (render.Handle[R], error) {
	backend, ok := driver.(D)
	if !ok {
		return render.Handle[R]{}, errors.New(s.ops.unsupported)
	}
	handle, err := s.ops.create(backend, s.descriptor)
	if err != nil {
		return render.Handle[R]{}, errutil.Wrap("graphics: upload "+s.ops.kind+" shader: ", err)
	}
	return handle, nil
}

func (s *shaderResource[R, D]) Dispose() error {
	if s == nil || s.disposed || s.ops == nil {
		return nil
	}
	ops := s.ops
	if err := s.residencies.Release(func(device *render.Device, handle render.Handle[R]) error {
		return ops.destroy(device.Driver().(D), handle)
	}); err != nil {
		return err
	}
	s.descriptor = render.ShaderDescriptor{}
	s.disposed = true
	return nil
}
