package editor

import (
	"io/fs"
	"path"

	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/render"
)

// Preview resources use native shaders without changing the original modules or source files.
// Viewport resource stores retain the result until the content revision changes.
type workspaceModResources struct {
	resources *project.Resources
	compiled  *project.CompiledMod
}

func openWorkspaceModResources(w *WorkspaceDocument, mod *project.CompiledMod, feature project.ResourceFeature) (workspaceModResources, error) {
	source := workspaceFS{w: w}
	private, err := fs.Sub(source, string(mod.ID))
	if err != nil {
		return workspaceModResources{}, err
	}
	compiled := *mod
	files, err := project.PreprocessModShaders(private, &compiled, project.PreprocessOptions{
		ShaderTarget: project.ShaderTargetForBackend(render.CompiledBackend), ShaderCompiler: NagaShaderCompiler{},
	})
	if err != nil {
		return workspaceModResources{}, err
	}
	if len(files) > 0 {
		source.overrides = make(map[DocumentID][]byte, len(files))
	}
	for _, file := range files {
		data := file.Data
		if file.Remove {
			data = nil
		}
		source.overrides[DocumentID(path.Join(string(mod.ID), file.Path))] = data
	}
	resources, err := project.OpenModResources(source, &compiled, feature)
	return workspaceModResources{resources: resources, compiled: &compiled}, err
}
