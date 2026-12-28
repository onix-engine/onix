//go:build !onix_release

package onix

import (
	"io/fs"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/project/compiler"
	"github.com/onix-engine/onix/resource"
)

func openModuleAuthoringProject() (*project.CompiledProject, fs.FS, error) {
	source := resource.OpenDirectory(".")
	compiled, err := compiler.CompileProject(source, ".")
	return compiled, source, err
}
