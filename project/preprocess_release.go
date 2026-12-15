//go:build onix_release

package project

import (
	"errors"
	iofs "io/fs"
)

func PreprocessModuleAssets(iofs.FS, *PackageInputs, PreprocessOptions) ([]PreprocessedFile, error) {
	return nil, errors.New("module preprocessing is unavailable in release builds")
}

func PreprocessModShaders(iofs.FS, *CompiledMod, PreprocessOptions) ([]PreprocessedFile, error) {
	return nil, errors.New("shader preprocessing is unavailable in release builds")
}
