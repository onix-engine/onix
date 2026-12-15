package project

import (
	"errors"
	"io/fs"

	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/typedbin"
	"github.com/onix-engine/onix/resource"
)

const CompiledProjectFile = "resources/modules.bin"

// MarshalCompiledProject encodes resolved indices, typed slot defaults and
// behavior entries for every registered scene.
func MarshalCompiledProject(compiled *CompiledProject) ([]byte, error) {
	if compiled == nil {
		return nil, errors.New("compiled project is nil")
	}
	return typedbin.Marshal(*compiled)
}

var compiledProjectMaps = []typedbin.MapDecoder{
	typedbin.Map[ValueType, ValueSchema],
	typedbin.Map[string, ValueType],
}

// ReadCompiledProject loads the compiled project from resources/modules.bin.
func ReadCompiledProject(source fs.FS) (*CompiledProject, error) {
	blob, err := openProjectBlob(source, CompiledProjectFile)
	if err != nil {
		return nil, errutil.Wrap("load compiled project: ", err)
	}
	defer blob.Close()
	data, err := blob.Bytes()
	if err != nil {
		return nil, errutil.Wrap("load compiled project: ", err)
	}
	compiled, err := typedbin.UnmarshalResource[CompiledProject](data, compiledProjectMaps...)
	if err != nil {
		return nil, errutil.Wrap(CompiledProjectFile+": ", err)
	}
	if uint64(compiled.Entry) >= uint64(len(compiled.Scenes)) || compiled.Scenes[compiled.Entry].ID != compiled.Spec.Entry {
		return nil, errors.New(CompiledProjectFile + ": invalid entry index")
	}
	return &compiled, nil
}

// OpenModuleProject uses the mounted package source in published applications.
// Authoring builds without a package mount read the current project directory.
func OpenModuleProject() (*CompiledProject, fs.FS, error) {
	if source, ok := resource.Default(); ok {
		compiled, err := ReadCompiledProject(source)
		return compiled, source, err
	}
	return openModuleAuthoringProject()
}
