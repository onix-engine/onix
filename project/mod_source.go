//go:build !onix_release

package project

import (
	"io/fs"

	"github.com/onix-engine/onix/resource"
)

func openModuleAuthoringProject() (*CompiledProject, fs.FS, error) {
	source := resource.OpenDirectory(".")
	compiled, err := CompileProject(source, ".")
	return compiled, source, err
}
