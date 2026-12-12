package project

import (
	"errors"
	iofs "io/fs"
	"math"
	pathpkg "path"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/render"
)

type compiledModelResource struct {
	Vertices     []render.Vertex3D
	Indices      []uint32
	Submeshes    []graphics.Submesh
	Nodes        []ModelNode
	Skin         []compiledModelSkinVertex
	Materials    []compiledModelMaterial
	MorphTargets []compiledModelMorphTarget
	Joints       []compiledModelJoint
	Animations   []compiledModelAnimation
}

type compiledModelSkinVertex = graphics.SkinVertex

func modelQuaternionEuler(value [4]float32) [3]float32 {
	x, y, z, w := float64(value[0]), float64(value[1]), float64(value[2]), float64(value[3])
	siny := 2 * (w*y - z*x)
	if siny > 1 {
		siny = 1
	}
	if siny < -1 {
		siny = -1
	}
	return [3]float32{float32(math.Atan2(2*(w*x+y*z), 1-2*(x*x+y*y))), float32(math.Asin(siny)), float32(math.Atan2(2*(w*z+x*y), 1-2*(y*y+z*z)))}
}

type compiledModelMaterial struct {
	NormalTexture             string
	BaseColorTexture          string
	MetallicRoughnessMime     string
	MetallicRoughness         string
	Name                      string
	NormalTextureMime         string
	BaseColorTextureMime      string
	NormalTextureData         []byte
	BaseColorTextureData      []byte
	MetallicRoughnessData     []byte
	Surface                   compiledMaterialSurface
	BaseColor                 [4]float32
	Emissive                  [3]float32
	Metallic                  float32
	Roughness                 float32
	BaseColorSampling         graphics.TextureOptions
	MetallicRoughnessSampling graphics.TextureOptions
	NormalSampling            graphics.TextureOptions
}

type compiledMaterialTexture struct {
	Path     string
	Mime     string
	Data     []byte
	Sampling graphics.TextureOptions
}

type compiledMaterialSurface struct {
	Textures             [render.MeshSurfaceTextureSlots]compiledMaterialTexture
	SpecularColor        [3]float32
	SheenColor           [3]float32
	ClearcoatNormalScale float32
	SheenRoughness       float32
	OcclusionStrength    float32
	ClearcoatFactor      float32
	ClearcoatRoughness   float32
	IOR                  float32
	NormalScale          float32
	SpecularFactor       float32
	AnisotropyStrength   float32
	AnisotropyRotation   float32
	EmissiveStrength     float32
	AlphaCutoff          float32
	AlphaMode            graphics.AlphaMode
	Unlit                bool
	DoubleSided          bool
}

type compiledModelMorphTarget = graphics.MorphTarget

type compiledModelJoint struct {
	Name        string
	Node        int32
	Parent      int32
	InverseBind [16]float32
}

type compiledModelAnimation struct {
	Name     string
	Tracks   []compiledModelAnimationTrack
	Duration float32
}

type compiledModelAnimationTrack struct {
	Path          string
	Target        string
	Interpolation string
	Keyframes     []compiledModelAnimationKeyframe
	Components    uint8
	Component     uint8
}

type compiledModelAnimationKeyframe struct {
	Time       float32
	Value      [4]float32
	InTangent  [4]float32
	OutTangent [4]float32
}

func (resource compiledModelResource) validate() error {
	if len(resource.Vertices) == 0 {
		return errors.New("model has no vertices")
	}
	if len(resource.Indices) == 0 || len(resource.Indices)%3 != 0 {
		return errors.New("model index count must be a non-zero multiple of three")
	}
	var indexEnd uint64
	for index, part := range resource.Submeshes {
		if uint64(part.FirstIndex) != indexEnd || part.IndexCount == 0 || part.IndexCount%3 != 0 {
			return errors.New("submesh " + strconv.Itoa(index) + " has an invalid index range")
		}
		indexEnd += uint64(part.IndexCount)
		if indexEnd > uint64(len(resource.Indices)) || uint64(part.Material) > uint64(len(resource.Materials)) || part.Node < -1 || int(part.Node) >= len(resource.Nodes) {
			return errors.New("submesh " + strconv.Itoa(index) + " references invalid geometry, material or node")
		}
	}
	if len(resource.Submeshes) != 0 && indexEnd != uint64(len(resource.Indices)) {
		return errors.New("submeshes do not cover the model indices")
	}
	var inlineVisited [128]uint8
	visited := inlineVisited[:]
	if len(resource.Nodes) > len(visited) {
		visited = make([]uint8, len(resource.Nodes))
	}
	for index, node := range resource.Nodes {
		if node.Parent < -1 || int(node.Parent) >= len(resource.Nodes) {
			return errors.New("model node " + strconv.Itoa(index) + " parent is out of range")
		}
		current := int32(index)
		for current >= 0 {
			if int(current) >= len(resource.Nodes) || visited[current] == 1 {
				return errors.New("model node " + strconv.Itoa(index) + " hierarchy is invalid")
			}
			if visited[current] == 2 {
				break
			}
			visited[current] = 1
			current = resource.Nodes[current].Parent
		}
		for current = int32(index); current >= 0 && visited[current] == 1; current = resource.Nodes[current].Parent {
			visited[current] = 2
		}
		for component := range node.Local {
			if !finiteFloat32(node.Local[component]) || !finiteFloat32(node.World[component]) {
				return errors.New("model node " + strconv.Itoa(index) + " transform is not finite")
			}
		}
	}
	for index, vertex := range resource.Vertices {
		for component, value := range vertex.Position {
			if !finiteFloat32(value) {
				return errors.New("vertex " + strconv.Itoa(index) + " position component " + strconv.Itoa(component) + " is not finite")
			}
		}
		for component, value := range vertex.Normal {
			if !finiteFloat32(value) {
				return errors.New("vertex " + strconv.Itoa(index) + " normal component " + strconv.Itoa(component) + " is not finite")
			}
		}
		for component, value := range vertex.Tangent {
			if !finiteFloat32(value) {
				return errors.New("vertex " + strconv.Itoa(index) + " tangent component " + strconv.Itoa(component) + " is not finite")
			}
		}
		if w := vertex.Tangent[3]; w != 0 && w != -1 && w != 1 {
			return errors.New("vertex " + strconv.Itoa(index) + " has invalid tangent handedness")
		}
		for component, value := range vertex.UV {
			if !finiteFloat32(value) {
				return errors.New("vertex " + strconv.Itoa(index) + " UV component " + strconv.Itoa(component) + " is not finite")
			}
		}
	}
	if len(resource.Skin) != 0 && len(resource.Skin) != len(resource.Vertices) {
		return errors.New("skin vertex count " + strconv.Itoa(len(resource.Skin)) + " does not match vertex count " + strconv.Itoa(len(resource.Vertices)))
	}
	for vertex, skin := range resource.Skin {
		if !skin.Active {
			continue
		}
		total := float32(0)
		for influence, weight := range skin.Weights {
			if !finiteFloat32(weight) || weight < 0 || weight > 1 {
				return errors.New("skin vertex " + strconv.Itoa(vertex) + " influence " + strconv.Itoa(influence) + " has invalid weight")
			}
			if weight > 0 && uint64(skin.Joints[influence]) >= uint64(len(resource.Joints)) {
				return errors.New("skin vertex " + strconv.Itoa(vertex) + " influence " + strconv.Itoa(influence) + " joint is out of range")
			}
			total += weight
		}
		if math.Abs(float64(total-1)) > 0.01 {
			return errors.New("skin vertex " + strconv.Itoa(vertex) + " weights sum to " + strconv.FormatFloat(float64(total), 'g', -1, 32))
		}
	}
	for index, joint := range resource.Joints {
		if len(resource.Nodes) != 0 && (joint.Node < 0 || int(joint.Node) >= len(resource.Nodes)) {
			return errors.New("joint " + strconv.Itoa(index) + " node is out of range")
		}
	}
	for materialIndex, material := range resource.Materials {
		if err := material.Surface.validate(); err != nil {
			return errutil.Wrap("material "+strconv.Itoa(materialIndex)+": ", err)
		}
		for component, value := range material.BaseColor {
			if !finiteFloat32(value) {
				return errors.New("material " + strconv.Itoa(materialIndex) + " base color component " + strconv.Itoa(component) + " is not finite")
			}
		}
		for component, value := range material.Emissive {
			if !finiteFloat32(value) {
				return errors.New("material " + strconv.Itoa(materialIndex) + " emissive component " + strconv.Itoa(component) + " is not finite")
			}
		}
		if !finiteFloat32(material.Metallic) || !finiteFloat32(material.Roughness) || material.Metallic < 0 || material.Metallic > 1 || material.Roughness < 0 || material.Roughness > 1 {
			return errors.New("material " + strconv.Itoa(materialIndex) + " has invalid metallic/roughness")
		}
	}
	for targetIndex, target := range resource.MorphTargets {
		if len(target.PositionDelta) != len(resource.Vertices) || (len(target.NormalDelta) != 0 && len(target.NormalDelta) != len(resource.Vertices)) || (len(target.TangentDelta) != 0 && len(target.TangentDelta) != len(resource.Vertices)) {
			return errors.New("morph target " + strconv.Itoa(targetIndex) + " delta counts do not match vertex count")
		}
		for deltaKind, values := range map[string][][3]float32{"position": target.PositionDelta, "normal": target.NormalDelta, "tangent": target.TangentDelta} {
			for vertex, value := range values {
				for component, item := range value {
					if !finiteFloat32(item) {
						return errors.New("morph target " + strconv.Itoa(targetIndex) + " " + deltaKind + " delta vertex " + strconv.Itoa(vertex) + " component " + strconv.Itoa(component) + " is not finite")
					}
				}
			}
		}
	}
	for animationIndex, animation := range resource.Animations {
		for trackIndex, track := range animation.Tracks {
			if track.Components == 0 || track.Components > 4 {
				return errors.New("animation " + strconv.Itoa(animationIndex) + " track " + strconv.Itoa(trackIndex) + " has invalid component count")
			}
			if track.Interpolation != "LINEAR" && track.Interpolation != "STEP" && track.Interpolation != "CUBICSPLINE" {
				return errors.New("animation " + strconv.Itoa(animationIndex) + " track " + strconv.Itoa(trackIndex) + " has invalid interpolation " + strconv.Quote(track.Interpolation))
			}
			for keyIndex, key := range track.Keyframes {
				if !finiteFloat32(key.Time) || keyIndex > 0 && key.Time < track.Keyframes[keyIndex-1].Time {
					return errors.New("animation " + strconv.Itoa(animationIndex) + " track " + strconv.Itoa(trackIndex) + " keyframe times are invalid")
				}
				for component := range int(track.Components) {
					if !finiteFloat32(key.Value[component]) || !finiteFloat32(key.InTangent[component]) || !finiteFloat32(key.OutTangent[component]) {
						return errors.New("animation " + strconv.Itoa(animationIndex) + " track " + strconv.Itoa(trackIndex) + " keyframe " + strconv.Itoa(keyIndex) + " component " + strconv.Itoa(component) + " is not finite")
					}
				}
			}
		}
	}
	for offset, index := range resource.Indices {
		if uint64(index) >= uint64(len(resource.Vertices)) {
			return errors.New("index " + strconv.FormatUint(uint64(index), 10) + " at offset " + strconv.Itoa(offset) + " exceeds " + strconv.Itoa(len(resource.Vertices)) + " vertices")
		}
	}
	return nil
}

func finiteFloat32(value float32) bool {
	return !math.IsNaN(float64(value)) && !math.IsInf(float64(value), 0)
}

func (r *Resources) loadImportedTexture(path string, data []byte, mime string, options graphics.TextureOptions) (*graphics.Texture, error) {
	options.Usage = graphics.ResourceUsageGPU
	if len(data) == 0 {
		if path == "" {
			return nil, nil
		}
		if _, err := NormalizeResourcePath(path); err != nil {
			return nil, errutil.Wrap("resolve imported image "+strconv.Quote(path)+": ", err)
		}
		texture, _, err := r.textureFromPath(path, options)
		if err != nil {
			return nil, errutil.Wrap("load imported image "+strconv.Quote(path)+": ", err)
		}
		return texture, nil
	}
	if r == nil || r.imageDecoder == nil {
		return nil, errors.New("embedded model texture requires an injected image decoder")
	}
	extension := ".bin"
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		extension = ".png"
	case "image/jpeg", "image/jpg":
		extension = ".jpg"
	case "image/webp":
		extension = ".webp"
	case "image/gif":
		extension = ".gif"
	case "image/svg+xml":
		extension = ".svg"
	}
	return r.imageDecoder.DecodeImage(data, "model-embedded"+extension, options)
}

func (r *Resources) loadModelAsset(value string) (compiledModelResource, *graphics.Mesh, error) {
	if r == nil || r.source == nil {
		return compiledModelResource{}, nil, errors.New("project resources are nil")
	}
	normalized, err := NormalizeResourcePath(value)
	if err != nil {
		return compiledModelResource{}, nil, err
	}
	resolved, err := ResolveResourcePath(r.baseDir, normalized)
	if err != nil {
		return compiledModelResource{}, nil, err
	}
	blob, err := openProjectBlob(r.source, resolved)
	if err != nil {
		return compiledModelResource{}, nil, errutil.Wrap("read model resource "+strconv.Quote(value)+": ", err)
	}
	defer blob.Close()
	data, err := blob.Bytes()
	if err != nil {
		return compiledModelResource{}, nil, errutil.Wrap("read model resource "+strconv.Quote(value)+": ", err)
	}
	resource, err := decodeModelResource(r.source, resolved, data)
	if err != nil {
		return compiledModelResource{}, nil, errutil.Wrap("model resource "+strconv.Quote(value)+": ", err)
	}
	if err := resource.validate(); err != nil {
		return compiledModelResource{}, nil, errutil.Wrap("model resource "+strconv.Quote(value)+": ", err)
	}
	mesh, err := graphics.NewMeshOwned(resource.Vertices, resource.Indices)
	if err != nil {
		return compiledModelResource{}, nil, err
	}
	mesh.Submeshes = resource.Submeshes
	mesh.Skin = resource.Skin
	mesh.MorphTargets = resource.MorphTargets
	return resource, mesh, nil
}

type modelBufferSource struct {
	source iofs.FS
	path   string
	data   []byte
}

func (source modelBufferSource) readRelative(uri string) ([]byte, error) {
	resolved, err := ResolveResourcePath(pathpkg.Dir(source.path), uri)
	if err != nil {
		return nil, err
	}
	return readProjectFile(source.source, resolved)
}

func modelPathExtension(path string) string {
	return strings.ToLower(pathpkg.Ext(path))
}
