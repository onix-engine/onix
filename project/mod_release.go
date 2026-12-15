//go:build onix_release

package project

import (
	"errors"
	"io/fs"
)

func openModuleAuthoringProject() (*CompiledProject, fs.FS, error) {
	return nil, nil, errors.New("release module projects require a mounted binary resource package")
}
