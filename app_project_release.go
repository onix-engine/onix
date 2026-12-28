//go:build onix_release

package onix

import (
	"errors"
	"io/fs"

	"github.com/onix-engine/onix/project"
)

func openModuleAuthoringProject() (*project.CompiledProject, fs.FS, error) {
	return nil, nil, errors.New("release module projects require a mounted binary resource package")
}
