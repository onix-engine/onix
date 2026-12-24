package rigby2d

import (
	"fmt"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/typedbin"
)

// packedExport shares the normalized timeline schema with both source readers.
// Atlas page references are indices. Texture handles stay local to the device.
type packedExport struct {
	Skeleton *skeletonFile
	Atlas    atlasData
}

// IsPreprocessed reports whether a skeleton includes its Onix atlas data.
func IsPreprocessed(data []byte) bool { return typedbin.IsEncoded(data) }

// Preprocess validates a source export and packs its skeleton and atlas for
// a release build. Page textures remain independent, cacheable resources.
func Preprocess(skeleton, atlasData []byte) ([]byte, error) {
	f, a, err := decodeExport(skeleton, atlasData, nil)
	if err != nil {
		return nil, err
	}
	if _, err = compileResource(f, a); err != nil {
		return nil, err
	}
	return typedbin.Marshal(packedExport{f, a.atlasData})
}

func decodeExport(skeleton, atlasBytes []byte, load func(Page) (*graphics.Texture, error)) (*skeletonFile, atlas, error) {
	if !IsPreprocessed(skeleton) {
		f, err := decodeSkeleton(skeleton)
		if err != nil {
			return nil, atlas{}, err
		}
		a, err := parseAtlas(atlasBytes, load)
		return f, a, err
	}
	data, err := typedbin.UnmarshalResource[packedExport](skeleton,
		typedbin.Map[string, *animationFile], typedbin.Map[string, eventFile],
		typedbin.Map[string, channels], typedbin.Map[string, []keyFile],
		typedbin.Map[string, map[string]channels], typedbin.Map[string, map[string]map[string]channels],
		typedbin.Map[string, map[string]*attachmentFile], typedbin.Map[string, *attachmentFile],
		typedbin.Map[string, propertyFile], typedbin.Map[string, mappingFile], typedbin.Map[string, region])
	if err != nil {
		return nil, atlas{}, fmt.Errorf("rigby2d: packed skeleton: %w", err)
	}
	f := data.Skeleton
	if f == nil || f.Skeleton == nil || len(f.Bones) == 0 {
		return nil, atlas{}, fmt.Errorf("rigby2d: missing packed skeleton")
	}
	a := newAtlas(load)
	a.atlasData = data.Atlas
	for i := range a.Pages {
		page := &a.Pages[i]
		if page.Width <= 0 || page.Height <= 0 {
			return nil, atlas{}, fmt.Errorf("rigby2d: invalid atlas page %q", page.Name)
		}
		if err := a.resolve(page); err != nil {
			return nil, atlas{}, err
		}
	}
	return f, a, nil
}
