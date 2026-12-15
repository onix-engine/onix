package project

import (
	"errors"
	iofs "io/fs"
	"strings"

	"github.com/onix-engine/onix/resource"
)

type projectBlobSource interface {
	OpenBlob(string) (*resource.Blob, error)
}

func openProjectBlob(source iofs.FS, name string) (*resource.Blob, error) {
	if source == nil {
		return nil, errors.New("project resource source is nil")
	}
	if !iofs.ValidPath(name) || strings.ContainsRune(name, '\\') {
		return nil, &iofs.PathError{Op: "open", Path: name, Err: iofs.ErrInvalid}
	}
	if provider, ok := source.(projectBlobSource); ok {
		return provider.OpenBlob(name)
	}
	data, err := iofs.ReadFile(source, name)
	if err != nil {
		return nil, err
	}
	return resource.NewMemoryBlob(name, data), nil
}

func readProjectFile(source iofs.FS, name string) ([]byte, error) {
	if source == nil {
		return nil, errors.New("project resource source is nil")
	}
	if !iofs.ValidPath(name) || strings.ContainsRune(name, '\\') {
		return nil, &iofs.PathError{Op: "read", Path: name, Err: iofs.ErrInvalid}
	}
	return iofs.ReadFile(source, name)
}
