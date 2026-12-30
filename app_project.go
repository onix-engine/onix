package onix

import (
	"io/fs"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/resource"
)

// OpenModuleProject uses the mounted package source in published applications.
// Authoring builds without a package mount read the current project directory.
func OpenModuleProject() (*project.CompiledProject, fs.FS, error) {
	if err := resource.OpenDefault(); err != nil {
		return nil, nil, err
	}
	if source, ok := resource.Default(); ok {
		compiled, err := project.ReadCompiledProject(source)
		return compiled, source, err
	}
	return openModuleAuthoringProject()
}
