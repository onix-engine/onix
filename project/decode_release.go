//go:build onix_release

package project

import (
	"errors"
	pathpkg "path"
)

func decodeJSON[T any](_ []byte, path string) (T, error) {
	var target T
	return target, errors.New("decode " + pathpkg.Base(path) + ": release builds require preprocessed ONIXBIN2 resources")
}
