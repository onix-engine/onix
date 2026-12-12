//go:build onix_release

package project

import (
	"errors"
	iofs "io/fs"
	pathpkg "path"

	"github.com/onix-engine/onix/internal/typedbin"
)

func decodeModelResource(_ iofs.FS, path string, data []byte) (compiledModelResource, error) {
	if !typedbin.IsEncoded(data) {
		return compiledModelResource{}, errors.New("decode " + pathpkg.Base(path) + ": release builds require preprocessed ONIXBIN2 model resources")
	}
	return typedbin.UnmarshalResource[compiledModelResource](data)
}
