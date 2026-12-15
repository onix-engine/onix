//go:build !onix_release

package project

import (
	"fmt"
	iofs "io/fs"
	pathpkg "path"
	"strings"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/strictjson"
	"github.com/onix-engine/onix/internal/typedbin"
	spineruntime "github.com/onix-engine/onix/spine"
)

func preprocessModelResources(source iofs.FS, models []ModelSpec, textureEncoder func([]byte, string, graphics.TextureOptions) ([]byte, error)) ([]PreprocessedFile, error) {
	compiled := make([]PreprocessedFile, 0, len(models))
	loaded := make(map[string][]ModelNode, len(models))
	var animations map[string][]ModelAnimationSource
	type textureEncodeKey struct {
		path    string
		mime    string
		options graphics.TextureOptions
	}
	encodedTextures := make(map[textureEncodeKey][]byte)
	for _, model := range models {
		var clips []ModelAnimationSource
		if model.AnimationPath != "" {
			path, err := NormalizeLocalResourcePath(model.AnimationPath)
			if err != nil {
				return nil, err
			}
			var ok bool
			clips, ok = animations[path]
			if !ok {
				var size int
				clips, size, err = readSourceJSON[[]ModelAnimationSource](source, path)
				if err != nil {
					return nil, err
				}
				file, err := preprocessManifest(path, clips, size)
				if err != nil {
					return nil, err
				}
				compiled = append(compiled, file)
				if animations == nil {
					animations = make(map[string][]ModelAnimationSource)
				}
				animations[path] = clips
			}
		}
		modelPath := strings.TrimSpace(model.Path)
		if modelPath == "" {
			continue
		}
		resolved, err := NormalizeLocalResourcePath(modelPath)
		if err != nil {
			return nil, fmt.Errorf("model %q path: %w", model.ID, err)
		}
		if nodes, exists := loaded[resolved]; exists {
			if model.AnimationPath != "" {
				if _, err := compileAnimationSources(clips, nodes); err != nil {
					return nil, fmt.Errorf("model %q animationPath: %w", model.ID, err)
				}
			}
			continue
		}
		data, err := readProjectFile(source, resolved)
		if err != nil {
			return nil, fmt.Errorf("read model resource %q: %w", modelPath, err)
		}
		resource, err := decodeModelResource(source, resolved, data)
		if err != nil {
			return nil, fmt.Errorf("model resource %q: %w", modelPath, err)
		}
		if model.AnimationPath != "" {
			if _, err = compileAnimationSources(clips, resource.Nodes); err != nil {
				return nil, fmt.Errorf("model %q animationPath: %w", model.ID, err)
			}
		}
		if err := resource.validate(); err != nil {
			return nil, fmt.Errorf("model resource %q: %w", modelPath, err)
		}
		if textureEncoder != nil {
			for materialIndex := range resource.Materials {
				material := &resource.Materials[materialIndex]
				type textureInput struct {
					data    *[]byte
					path    *string
					mime    *string
					name    string
					options graphics.TextureOptions
				}
				textures := [...]textureInput{
					{name: "base color", data: &material.BaseColorTextureData, path: &material.BaseColorTexture, mime: &material.BaseColorTextureMime, options: material.BaseColorSampling},
					{name: "normal", data: &material.NormalTextureData, path: &material.NormalTexture, mime: &material.NormalTextureMime, options: material.NormalSampling},
					{name: "metallic roughness", data: &material.MetallicRoughnessData, path: &material.MetallicRoughness, mime: &material.MetallicRoughnessMime, options: material.MetallicRoughnessSampling},
				}
				surfaceNames := [...]string{"occlusion", "emissive", "specular", "specular color", "clearcoat", "clearcoat roughness", "clearcoat normal", "sheen color", "sheen roughness", "anisotropy"}
				for slot := range len(textures) + len(material.Surface.Textures) {
					var texture textureInput
					if slot < len(textures) {
						texture = textures[slot]
					} else {
						index := slot - len(textures)
						t := &material.Surface.Textures[index]
						texture = textureInput{name: surfaceNames[index], data: &t.Data, path: &t.Path, mime: &t.Mime, options: t.Sampling}
					}
					data := *texture.data
					texturePath := strings.TrimSpace(*texture.path)
					if len(data) == 0 && texturePath != "" {
						resolvedTexture, err := NormalizeLocalResourcePath(texturePath)
						if err != nil {
							return nil, fmt.Errorf("model resource %q material %d %s texture: %w", modelPath, materialIndex, texture.name, err)
						}
						data, err = readProjectFile(source, resolvedTexture)
						if err != nil {
							return nil, fmt.Errorf("model resource %q material %d %s texture %q: %w", modelPath, materialIndex, texture.name, texturePath, err)
						}
					}
					if len(data) == 0 {
						continue
					}
					key := textureEncodeKey{path: texturePath, mime: *texture.mime, options: texture.options}
					encoded := encodedTextures[key]
					var err error
					if encoded == nil || texturePath == "" {
						encoded, err = textureEncoder(data, *texture.mime, texture.options)
						if err != nil {
							return nil, fmt.Errorf("model resource %q material %d %s texture: %w", modelPath, materialIndex, texture.name, err)
						}
						if texturePath != "" {
							encodedTextures[key] = encoded
						}
					}
					*texture.data, *texture.mime, *texture.path = encoded, "application/x-onixtex", ""
				}
			}
		}
		encoded, err := typedbin.Marshal(resource)
		if err != nil {
			return nil, fmt.Errorf("preprocess model resource %q: %w", modelPath, err)
		}
		compiled = append(compiled, PreprocessedFile{Path: resolved, Data: encoded, SourceSize: len(data)})
		loaded[resolved] = resource.Nodes
	}
	return compiled, nil
}

func preprocessCollisionResources(source iofs.FS, models []ModelSpec) ([]PreprocessedFile, error) {
	compiled := make([]PreprocessedFile, 0, len(models))
	loaded := make(map[string]CollisionResourceSpec, len(models))
	for _, model := range models {
		collisionPath := strings.TrimSpace(model.CollisionPath)
		if collisionPath == "" {
			continue
		}
		resolved, err := normalizeCollisionResourcePath(collisionPath)
		if err != nil {
			return nil, fmt.Errorf("model %q collisionPath: %w", model.ID, err)
		}
		spec, exists := loaded[resolved]
		var size int
		if !exists {
			spec, size, err = readSourceJSON[CollisionResourceSpec](source, resolved)
			if err != nil {
				return nil, fmt.Errorf("read collision resource %q: %w", collisionPath, err)
			}
			loaded[resolved] = spec
		}
		cooked, err := spec.cook(model.Collision)
		if err != nil {
			return nil, fmt.Errorf("collision resource %q: %w", collisionPath, err)
		}
		spec.Cooked = &cooked
		if exists {
			continue
		}
		file, err := preprocessManifest(resolved, spec, size)
		if err != nil {
			return nil, fmt.Errorf("preprocess collision resource %q: %w", collisionPath, err)
		}
		compiled = append(compiled, file)
	}
	return compiled, nil
}

func preprocessSpines(source iofs.FS, specs []SpineSpec) ([]PreprocessedFile, error) {
	atlases := make(map[string]string, len(specs))
	atlasData := make(map[string][]byte, len(specs))
	result := make([]PreprocessedFile, 0, len(specs)*2)
	for _, spec := range specs {
		skeletonPath, err := NormalizeLocalResourcePath(spec.Skeleton)
		if err != nil {
			return nil, fmt.Errorf("spine %q skeleton: %w", spec.ID, err)
		}
		atlasPath, err := NormalizeLocalResourcePath(spec.Atlas)
		if err != nil {
			return nil, fmt.Errorf("spine %q atlas: %w", spec.ID, err)
		}
		if previous, exists := atlases[skeletonPath]; exists {
			if previous != atlasPath {
				return nil, fmt.Errorf("%s: Spine skeleton %q uses conflicting atlases %q and %q", ModFileName, skeletonPath, previous, atlasPath)
			}
			continue
		}
		atlases[skeletonPath] = atlasPath
		skeleton, err := readProjectFile(source, skeletonPath)
		if err != nil {
			return nil, fmt.Errorf("preprocess Spine skeleton %s: %w", skeletonPath, err)
		}
		atlas, exists := atlasData[atlasPath]
		if !exists {
			atlas, err = readProjectFile(source, atlasPath)
			if err != nil {
				return nil, fmt.Errorf("preprocess Spine atlas %s: %w", atlasPath, err)
			}
			atlasData[atlasPath] = atlas
		}
		compiled, err := spineruntime.Preprocess(skeleton, atlas)
		if err != nil {
			return nil, fmt.Errorf("preprocess Spine skeleton %s: %w", skeletonPath, err)
		}
		result = append(result, PreprocessedFile{Path: skeletonPath, Data: compiled, SourceSize: len(skeleton)})
	}
	for path, data := range atlasData {
		result = append(result, PreprocessedFile{Path: path, SourceSize: len(data), Remove: true})
	}
	return result, nil
}

func preprocessManifest[T any](path string, value T, size int) (PreprocessedFile, error) {
	data, err := typedbin.Marshal(value)
	if err != nil {
		return PreprocessedFile{}, fmt.Errorf("preprocess %s: %w", path, err)
	}
	return PreprocessedFile{Path: path, Data: data, SourceSize: size}, nil
}

func decodeJSON[T any](data []byte, path string) (T, error) {
	var target T
	if err := strictjson.Decode(data, &target); err != nil {
		return target, fmt.Errorf("decode %s: %w", pathpkg.Base(path), err)
	}
	return target, nil
}

func readSourceJSON[T any](source iofs.FS, path string) (T, int, error) {
	data, err := readProjectFile(source, path)
	if err != nil {
		var zero T
		return zero, 0, err
	}
	value, err := decodeJSON[T](data, path)
	return value, len(data), err
}
