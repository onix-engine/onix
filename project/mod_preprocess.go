//go:build !onix_release

package project

import (
	"fmt"
	"io/fs"
	"path"
)

// PreprocessModuleAssets compiles native assets for the target package.
// Authoring manifests are never loaded here. Paths stay relative to each module
// until the resulting private files are placed in the project resource package.
func PreprocessModuleAssets(source fs.FS, pkg *PackageInputs, options PreprocessOptions) ([]PreprocessedFile, error) {
	total, completed := len(pkg.inputs), 0
	if total == 0 {
		return nil, nil
	}
	var result []PreprocessedFile
	for i := range pkg.Mods {
		mod := &pkg.Mods[i]
		inputs, ok := pkg.inputs[mod.ID]
		if !ok {
			continue
		}
		private, err := fs.Sub(source, string(mod.ID))
		if err != nil {
			return nil, err
		}
		if options.Progress != nil {
			options.Progress(string(mod.ID), "models", completed, total)
		}
		compiled, err := preprocessModelResources(private, inputs.models, options.TextureEncoder)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", mod.ID, err)
		}
		if options.Progress != nil {
			options.Progress(string(mod.ID), "collisions", completed, total)
		}
		collision, err := preprocessCollisionResources(private, inputs.models)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", mod.ID, err)
		}
		compiled = append(compiled, collision...)
		if options.Progress != nil {
			options.Progress(string(mod.ID), "spines", completed, total)
		}
		skeletons, err := preprocessSpines(private, inputs.spines)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", mod.ID, err)
		}
		compiled = append(compiled, skeletons...)
		if options.Progress != nil {
			options.Progress(string(mod.ID), "shaders", completed, total)
		}
		var shaderAssets modShaderPreprocessor
		for _, i := range inputs.shaders {
			shaderAssets.add(i, mod.Elements[i])
		}
		shaders, err := shaderAssets.compile(private, mod, options)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", mod.ID, err)
		}
		compiled = append(compiled, shaders...)
		completed++
		if options.Progress != nil {
			options.Progress(string(mod.ID), "ready", completed, total)
		}
		for _, f := range compiled {
			f.Path = path.Join(string(mod.ID), f.Path)
			if f.SourcePath != "" {
				f.SourcePath = path.Join(string(mod.ID), f.SourcePath)
			}
			result = append(result, f)
		}
	}
	return result, nil
}
