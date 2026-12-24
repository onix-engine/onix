//go:build !onix_release

package project

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"math"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/binzume/modelconv/fbx"
	"github.com/binzume/modelconv/geom"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	imagecodec "github.com/onix-engine/onix/graphics/codec"
	"github.com/onix-engine/onix/internal/typedbin"
	"github.com/onix-engine/onix/mgl32"
	enginephysics "github.com/onix-engine/onix/physics"
	"github.com/onix-engine/onix/render"
)

func TestImportGLTFExternalBufferAppliesNodeTransforms(t *testing.T) {
	buffer := testTriangleBuffer()
	document := fmt.Sprintf(`{
  "asset":{"version":"2.0"},
  "buffers":[{"uri":"triangle.bin","byteLength":%d}],
  "bufferViews":[{"buffer":0,"byteLength":%d}],
  "accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"}],
  "meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}],
  "nodes":[{"mesh":0},{"mesh":0,"translation":[2,0,0]}],
  "scenes":[{"nodes":[0,1]}],"scene":0
}`, len(buffer), len(buffer))
	source := fstest.MapFS{
		"models/triangle.gltf": {Data: []byte(document)},
		"models/triangle.bin":  {Data: buffer},
	}
	resource, err := decodeModelResource(source, "models/triangle.gltf", []byte(document))
	if err != nil {
		t.Fatalf("import glTF: %v", err)
	}
	if len(resource.Vertices) != 6 || len(resource.Indices) != 6 {
		t.Fatalf("merged geometry = %d vertices, %d indices", len(resource.Vertices), len(resource.Indices))
	}
	if got := resource.Vertices[4].Position; got != [3]float32{3, 0, 0} {
		t.Fatalf("translated vertex = %v", got)
	}
	for index, vertex := range resource.Vertices {
		if vertex.Normal != [3]float32{0, 0, 1} {
			t.Fatalf("generated normal %d = %v", index, vertex.Normal)
		}
	}
}

func TestImportGLBReadsNormalsUVsAndIndices(t *testing.T) {
	resource, err := decodeModelResource(fstest.MapFS{}, "models/triangle.glb", testTriangleGLB())
	if err != nil {
		t.Fatalf("import GLB: %v", err)
	}
	if len(resource.Vertices) != 3 || len(resource.Indices) != 3 {
		t.Fatalf("geometry = %+v", resource)
	}
	if resource.Vertices[1].Normal != [3]float32{0, 0, 1} || resource.Vertices[1].UV != [2]float32{1, 0} {
		t.Fatalf("vertex attributes = %+v", resource.Vertices[1])
	}
	if resource.Indices[2] != 2 {
		t.Fatalf("indices = %v", resource.Indices)
	}
}

func TestImportGLTFPreservesPBRMaterialTextureReferences(t *testing.T) {
	buffer := testTriangleBuffer()
	document := fmt.Sprintf(`{
  "asset":{"version":"2.0"},
  "buffers":[{"uri":"data:application/octet-stream;base64,%s","byteLength":36}],
  "bufferViews":[{"buffer":0,"byteLength":36}],
  "accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"}],
  "images":[{"uri":"albedo.png"},{"uri":"normal.png"}],
  "textures":[{"source":0},{"source":1}],
  "materials":[{"name":"paint","pbrMetallicRoughness":{"baseColorFactor":[0.2,0.4,0.8,1],"baseColorTexture":{"index":0},"metallicFactor":0.7,"roughnessFactor":0.25},"normalTexture":{"index":1}}],
  "meshes":[{"primitives":[{"attributes":{"POSITION":0},"material":0}]}]
}`, base64.StdEncoding.EncodeToString(buffer))
	resource, err := decodeModelResource(fstest.MapFS{}, "resources/models/paint.gltf", []byte(document))
	if err != nil {
		t.Fatalf("import material glTF: %v", err)
	}
	if len(resource.Materials) != 1 {
		t.Fatalf("materials = %+v", resource.Materials)
	}
	material := resource.Materials[0]
	if material.Name != "paint" || material.BaseColor != [4]float32{0.2, 0.4, 0.8, 1} || material.Metallic != 0.7 || material.Roughness != 0.25 || material.BaseColorTexture != "resources/models/albedo.png" || material.NormalTexture != "resources/models/normal.png" {
		t.Fatalf("material = %+v", material)
	}
}

func TestLoadImportedTextureUsesResolvedGLTFPath(t *testing.T) {
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	const imagePath = "apps/game/resources/models/textures/albedo.png"
	resources := newResources()
	resources.source = fstest.MapFS{imagePath: {Data: imageData.Bytes()}}
	resources.imageDecoder = imagecodec.RasterDecoder{}
	texture, err := resources.loadImportedTexture(imagePath, nil, "image/png", graphics.TextureOptions{})
	if err != nil {
		t.Fatalf("load resolved glTF texture: %v", err)
	}
	texture.Dispose()
}

func TestGLTFImporterLoadsDataURIAndBufferViewImages(t *testing.T) {
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(imageData.Bytes())
	dataURIDocument := gltfDocument{
		Images:    []gltfImage{{URI: "data:image/png;base64," + encoded}},
		Textures:  []gltfTexture{{Source: ptrInt(0)}},
		Materials: []gltfMaterial{{}},
	}
	dataURIDocument.Materials[0].PBR.BaseColorTexture = &gltfTextureRef{Index: 0}
	plainDataURIDocument := gltfDocument{
		Images:    []gltfImage{{URI: "data:image/png,hello%20world"}},
		Textures:  []gltfTexture{{Source: ptrInt(0)}},
		Materials: []gltfMaterial{{}},
	}
	plainDataURIDocument.Materials[0].PBR.BaseColorTexture = &gltfTextureRef{Index: 0}
	for _, test := range []struct {
		check func(t *testing.T, material compiledModelMaterial)
		name  string
		doc   gltfDocument
		data  []byte
	}{
		{
			name: "data URI",
			doc:  dataURIDocument,
			check: func(t *testing.T, material compiledModelMaterial) {
				if len(material.BaseColorTextureData) != imageData.Len() || material.BaseColorTextureMime != "image/png" {
					t.Fatalf("data URI texture = %d bytes, %q", len(material.BaseColorTextureData), material.BaseColorTextureMime)
				}
			},
		},
		{
			name: "plain data URI",
			doc:  plainDataURIDocument,
			check: func(t *testing.T, material compiledModelMaterial) {
				if string(material.BaseColorTextureData) != "hello world" || material.BaseColorTextureMime != "image/png" {
					t.Fatalf("plain data URI texture = %q, %q", material.BaseColorTextureData, material.BaseColorTextureMime)
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			importer := gltfImporter{document: test.doc, buffers: [][]byte{test.data}}
			if err := importer.appendMaterials(); err != nil {
				t.Fatal(err)
			}
			test.check(t, importer.result.Materials[0])
		})
	}

	view := 0
	document := gltfDocument{
		Images:      []gltfImage{{BufferView: &view, MimeType: "image/png"}},
		Textures:    []gltfTexture{{Source: ptrInt(0)}},
		Materials:   []gltfMaterial{{}},
		BufferViews: []gltfBufferView{{Buffer: 0, ByteLength: uint64(imageData.Len())}},
	}
	document.Materials[0].PBR.BaseColorTexture = &gltfTextureRef{Index: 0}
	importer := gltfImporter{document: document, buffers: [][]byte{imageData.Bytes()}}
	if err := importer.appendMaterials(); err != nil {
		t.Fatal(err)
	}
	if got := importer.result.Materials[0].BaseColorTextureData; !bytes.Equal(got, imageData.Bytes()) {
		t.Fatalf("bufferView texture bytes do not match: %d vs %d", len(got), imageData.Len())
	}
}

func sampleModelNode(t *testing.T, asset compiledModelResource, animation, node string, time float32) mgl32.Mat4 {
	t.Helper()
	rig, err := newModelRig(asset)
	if err != nil {
		t.Fatal(err)
	}
	clip, err := rig.Animation(animation)
	if err != nil {
		t.Fatal(err)
	}
	index, err := rig.NodeIndex(node)
	if err != nil {
		t.Fatal(err)
	}
	pose := rig.NewPose()
	pose.Sample(clip, time, false)
	return pose.NodeMatrix(index)
}

func TestGLTFEmbeddedImageDataURIAndCubicSplineFixture(t *testing.T) {
	const fixture = "resources/fixtures/gltf/embedded_cubic.gltf"
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	resource, err := decodeModelResource(os.DirFS("."), fixture, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(resource.Materials) != 1 || len(resource.Materials[0].BaseColorTextureData) == 0 || !bytes.Equal(resource.Materials[0].BaseColorTextureData, resource.Materials[0].NormalTextureData) {
		t.Fatalf("embedded textures = %+v", resource.Materials)
	}
	if resource.Materials[0].BaseColorTextureMime != "image/png" || resource.Materials[0].NormalTextureMime != "image/png" {
		t.Fatalf("embedded texture MIME types = %q, %q", resource.Materials[0].BaseColorTextureMime, resource.Materials[0].NormalTextureMime)
	}
	if _, err := png.Decode(bytes.NewReader(resource.Materials[0].BaseColorTextureData)); err != nil {
		t.Fatalf("decode fixture PNG: %v", err)
	}
	if len(resource.Animations) != 1 || resource.Animations[0].Tracks[0].Interpolation != "CUBICSPLINE" {
		t.Fatalf("fixture animations = %+v", resource.Animations)
	}
	matrix := sampleModelNode(t, resource, "cubic-move", "animated", .5)
	if x := matrix.Col(3).X(); math.Abs(float64(x-.75)) > 1e-6 {
		t.Fatalf("fixture cubic midpoint X = %g, want 0.75", x)
	}
}

func TestGLTFImporterLoadsMorphAndSkinVertexData(t *testing.T) {
	document := gltfDocument{Nodes: []gltfNode{{Name: "root", Children: []int{1}}, {Name: "child"}}, Skins: []gltfSkin{{Joints: []int{0, 1}}}}
	data := make([]byte, 0, 128)
	positions := addTestGLTFFloatAccessor(&document, &data, "VEC3", 3, 0, 0, 0, 1, 0, 0, 0, 1, 0)
	morph := addTestGLTFFloatAccessor(&document, &data, "VEC3", 3, 0, 0, 1, 0, 0, 1, 0, 0, 1)
	joints := addTestGLTFUnsignedAccessor(&document, &data, "VEC4", 3, gltfComponentUnsignedByte, []byte{0, 1, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0})
	weights := addTestGLTFFloatAccessor(&document, &data, "VEC4", 3, 0.5, 0.5, 0, 0, 1, 0, 0, 0, 0.25, 0.75, 0, 0)
	importer := gltfImporter{document: document, buffers: [][]byte{data}}
	if err := importer.appendSkins(); err != nil {
		t.Fatal(err)
	}
	primitive := gltfPrimitive{Attributes: map[string]int{"POSITION": positions, "JOINTS_0": joints, "WEIGHTS_0": weights}, Targets: []map[string]int{{"POSITION": morph}}}
	if err := importer.appendPrimitive(primitive, mgl32.Ident4(), 0); err != nil {
		t.Fatal(err)
	}
	if err := importer.result.validate(); err != nil {
		t.Fatal(err)
	}
	if len(importer.result.MorphTargets) != 1 || importer.result.MorphTargets[0].PositionDelta[2] != [3]float32{0, 0, 1} {
		t.Fatalf("morph targets = %+v", importer.result.MorphTargets)
	}
	if len(importer.result.Skin) != 3 || importer.result.Skin[0].Joints[0] != 0 || importer.result.Skin[0].Joints[1] != 1 || importer.result.Joints[1].Parent != 0 {
		t.Fatalf("skin = %+v, joints = %+v", importer.result.Skin, importer.result.Joints)
	}
}

func TestGLTFAnimationsCompileTranslationRotationScaleAndInterpolation(t *testing.T) {
	document := gltfDocument{Nodes: []gltfNode{{Name: "bone"}}}
	data := make([]byte, 0, 256)
	times := addTestGLTFFloatAccessor(&document, &data, "SCALAR", 2, 0, 1)
	translation := addTestGLTFFloatAccessor(&document, &data, "VEC3", 2, 0, 0, 0, 2, 4, 6)
	rotation := addTestGLTFFloatAccessor(&document, &data, "VEC4", 2, 0, 0, 0, 1, 0, 0, 1, 0)
	scale := addTestGLTFFloatAccessor(&document, &data, "VEC3", 2, 1, 1, 1, 2, 3, 4)
	node := 0
	document.Animations = []gltfAnimation{
		{Name: "move", Samplers: []gltfAnimationSampler{{Input: times, Output: translation, Interpolation: "STEP"}, {Input: times, Output: rotation}}, Channels: []gltfAnimationChannel{{Sampler: 0, Target: gltfAnimationTarget{Node: &node, Path: "translation"}}, {Sampler: 1, Target: gltfAnimationTarget{Node: &node, Path: "rotation"}}}},
		{Name: "scale", Samplers: []gltfAnimationSampler{{Input: times, Output: scale}}, Channels: []gltfAnimationChannel{{Sampler: 0, Target: gltfAnimationTarget{Node: &node, Path: "scale"}}}},
	}
	importer := gltfImporter{document: document, buffers: [][]byte{data}}
	if err := importer.appendNodes(); err != nil {
		t.Fatal(err)
	}
	if err := importer.appendAnimations(); err != nil {
		t.Fatal(err)
	}
	if len(importer.result.Animations) != 2 || importer.result.Animations[0].Duration != 1 || importer.result.Animations[1].Duration != 1 {
		t.Fatalf("animations = %+v", importer.result.Animations)
	}
	move := sampleModelNode(t, importer.result, "move", "bone", .5)
	if move.Col(3).Vec3() != (mgl32.Vec3{}) || move.Col(0).Vec3().Sub(mgl32.Vec3{0, 1, 0}).Len() > 1e-5 {
		t.Fatalf("midpoint of step translation and linear rotation = %v", move)
	}
	end := sampleModelNode(t, importer.result, "move", "bone", 1)
	if got := end.Col(3).Vec3(); got != (mgl32.Vec3{2, 4, 6}) {
		t.Fatalf("final step translation = %v", got)
	}
	scaled := sampleModelNode(t, importer.result, "scale", "bone", .5)
	if !scaled.ApproxEqualThreshold(mgl32.Scale3D(1.5, 2, 2.5), 1e-5) {
		t.Fatalf("linear scale midpoint = %v", scaled)
	}
}

func TestGLTFCubicSplineAnimationUsesMiddleValues(t *testing.T) {
	document := gltfDocument{Nodes: []gltfNode{{Name: "bone"}}}
	data := make([]byte, 0, 256)
	times := addTestGLTFFloatAccessor(&document, &data, "SCALAR", 2, 0, 1)
	values := addTestGLTFFloatAccessor(&document, &data, "VEC3", 6,
		0, 0, 0, 1, 2, 3, 6, 0, 0,
		0, 0, 0, 4, 5, 6, 0, 0, 0,
	)
	node := 0
	document.Animations = []gltfAnimation{{Name: "cubic", Samplers: []gltfAnimationSampler{{Input: times, Output: values, Interpolation: "CUBICSPLINE"}}, Channels: []gltfAnimationChannel{{Sampler: 0, Target: gltfAnimationTarget{Node: &node, Path: "translation"}}}}}
	importer := gltfImporter{document: document, buffers: [][]byte{data}}
	if err := importer.appendNodes(); err != nil {
		t.Fatal(err)
	}
	if err := importer.appendAnimations(); err != nil {
		t.Fatal(err)
	}
	track := importer.result.Animations[0].Tracks[0]
	if len(track.Keyframes) != 2 || track.Keyframes[0].Value != [4]float32{1, 2, 3} || track.Keyframes[0].OutTangent != [4]float32{6, 0, 0} || track.Keyframes[1].Value != [4]float32{4, 5, 6} {
		t.Fatalf("cubic spline values = %+v", track.Keyframes)
	}
	matrix := sampleModelNode(t, importer.result, "cubic", "bone", .5)
	if x := matrix.Col(3).X(); math.Abs(float64(x-3.25)) > 1e-5 {
		t.Fatalf("cubic spline midpoint X = %g, want 3.25", x)
	}
}

func TestModelPoseCubicSplineRotationNormalizesQuaternion(t *testing.T) {
	animation := compiledModelAnimation{Name: "rotate", Duration: 1, Tracks: []compiledModelAnimationTrack{{
		Path: "bone", Target: "transform.rotation", Components: 4, Interpolation: "CUBICSPLINE",
		Keyframes: []compiledModelAnimationKeyframe{
			{Time: 0, Value: [4]float32{0, 0, 0, 1}},
			{Time: 1, Value: [4]float32{0, 0, 1, 0}},
		},
	}}}
	asset := compiledModelResource{
		Nodes:      []ModelNode{{Path: "bone", Parent: -1, Local: mgl32.Ident4(), World: mgl32.Ident4()}},
		Animations: []compiledModelAnimation{animation},
	}
	matrix := sampleModelNode(t, asset, "rotate", "bone", .5)
	if axis := matrix.Col(0).Vec3(); axis.Sub(mgl32.Vec3{0, 1, 0}).Len() > 1e-5 {
		t.Fatalf("cubic quaternion midpoint = %v, want 90 degrees about Z", matrix)
	}
}

func TestImportFBXAppliesUnitsAndModelTransform(t *testing.T) {
	resource, err := decodeModelResource(fstest.MapFS{}, "models/triangle.fbx", testTriangleFBX(t))
	if err != nil {
		t.Fatalf("import FBX: %v", err)
	}
	if len(resource.Vertices) != 3 || len(resource.Indices) != 3 {
		t.Fatalf("geometry = %+v", resource)
	}
	if got := resource.Vertices[0].Position; got != [3]float32{1, 0, 0} {
		t.Fatalf("translated centimeter vertex = %v", got)
	}
	if got := resource.Vertices[1].Position; got != [3]float32{2, 0, 0} {
		t.Fatalf("scaled centimeter vertex = %v", got)
	}
	if resource.Vertices[0].Normal != [3]float32{0, 0, 1} {
		t.Fatalf("generated normal = %v", resource.Vertices[0].Normal)
	}
}

func TestImportGLTFRejectsInvalidGeometry(t *testing.T) {
	tests := []struct {
		name   string
		mode   string
		want   string
		buffer []byte
	}{
		{name: "index range", buffer: testIndexedTriangleBuffer(3), want: "exceeds 3 vertices"},
		{name: "non-finite position", buffer: testNonFiniteTriangleBuffer(), want: "not finite"},
		{name: "topology", buffer: testIndexedTriangleBuffer(2), mode: `,"mode":1`, want: "only TRIANGLES"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			document := fmt.Sprintf(`{
  "asset":{"version":"2.0"},
  "buffers":[{"uri":"data.bin","byteLength":%d}],
  "bufferViews":[{"buffer":0,"byteLength":36},{"buffer":0,"byteOffset":36,"byteLength":6}],
  "accessors":[
    {"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"},
    {"bufferView":1,"componentType":5123,"count":3,"type":"SCALAR"}
  ],
  "meshes":[{"primitives":[{"attributes":{"POSITION":0},"indices":1%s}]}]
}`, len(test.buffer), test.mode)
			source := fstest.MapFS{"models/data.bin": {Data: test.buffer}}
			_, err := decodeModelResource(source, "models/data.gltf", []byte(document))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("import error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestPreprocessCompilesGLTFModel(t *testing.T) {
	source := fstest.MapFS{
		"models/triangle.glb": {Data: testTriangleGLB()},
	}
	files, err := preprocessModelResources(source, []ModelSpec{{ID: "triangle", Path: "models/triangle.glb"}}, nil)
	if err != nil {
		t.Fatalf("preprocess model: %v", err)
	}
	for _, file := range files {
		if file.Path != "models/triangle.glb" {
			continue
		}
		if !typedbin.IsEncoded(file.Data) {
			t.Fatal("model resource was not encoded as ONIXBIN2")
		}
		resource, decodeErr := typedbin.Unmarshal[compiledModelResource](file.Data)
		if decodeErr != nil || len(resource.Vertices) != 3 || len(resource.Indices) != 3 {
			t.Fatalf("compiled model = %+v, %v", resource, decodeErr)
		}
		return
	}
	t.Fatal("preprocessor omitted referenced model")
}

func TestPreprocessEncodesEmbeddedModelTextures(t *testing.T) {
	const fixture = "resources/fixtures/gltf/embedded_cubic.gltf"
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	source := fstest.MapFS{
		fixture: {Data: data},
	}
	var srgb []bool
	files, err := preprocessModelResources(source, []ModelSpec{{ID: "embedded", Path: "resources/fixtures/gltf/embedded_cubic.gltf"}}, func(data []byte, mime string, options graphics.TextureOptions) ([]byte, error) {
		if len(data) == 0 || mime != "image/png" {
			t.Fatalf("embedded input = %d bytes, MIME %q", len(data), mime)
		}
		srgb = append(srgb, options.SRGB)
		return []byte("ONIXTEX-test"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(srgb) != 2 || !srgb[0] || srgb[1] {
		t.Fatalf("embedded texture color spaces = %v", srgb)
	}
	for _, file := range files {
		if file.Path != fixture {
			continue
		}
		resource, err := typedbin.Unmarshal[compiledModelResource](file.Data)
		if err != nil {
			t.Fatal(err)
		}
		material := resource.Materials[0]
		if string(material.BaseColorTextureData) != "ONIXTEX-test" || string(material.NormalTextureData) != "ONIXTEX-test" ||
			material.BaseColorTextureMime != "application/x-onixtex" || material.NormalTextureMime != "application/x-onixtex" {
			t.Fatalf("embedded textures were not encoded: %+v", material)
		}
		return
	}
	t.Fatal("preprocessor omitted embedded model")
}

func TestPreprocessEncodesExternalModelTextures(t *testing.T) {
	const modelPath = "resources/model.gltf"
	const texturePath = "resources/albedo.png"
	model := []byte(`{
  "asset":{"version":"2.0"},
  "images":[{"uri":"albedo.png","mimeType":"image/png"}],
  "textures":[{"source":0}],
  "materials":[{"pbrMetallicRoughness":{"baseColorTexture":{"index":0}}}],
  "meshes":[{"primitives":[{"attributes":{"POSITION":0},"material":0}]}],
  "buffers":[{"uri":"data:application/octet-stream;base64,AAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAAAAAAAAgD8AAAAA","byteLength":36}],
  "bufferViews":[{"buffer":0,"byteLength":36}],
  "accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"}],
  "nodes":[{"mesh":0}],"scenes":[{"nodes":[0]}],"scene":0
}`)
	pngData := []byte("png-source")
	source := fstest.MapFS{
		modelPath:   {Data: model},
		texturePath: {Data: pngData},
	}
	var calls int
	files, err := preprocessModelResources(source, []ModelSpec{{ID: "external", Path: "resources/model.gltf"}}, func(data []byte, mime string, options graphics.TextureOptions) ([]byte, error) {
		calls++
		if !bytes.Equal(data, pngData) || mime != "image/png" || !options.SRGB {
			t.Fatalf("external texture input = %q, MIME %q, sRGB %v", data, mime, options.SRGB)
		}
		return []byte("ONIXTEX-external"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("texture encoder called %d times, want 1", calls)
	}
	for _, file := range files {
		if file.Path != modelPath {
			continue
		}
		resource, err := typedbin.Unmarshal[compiledModelResource](file.Data)
		if err != nil {
			t.Fatal(err)
		}
		material := resource.Materials[0]
		if string(material.BaseColorTextureData) != "ONIXTEX-external" || material.BaseColorTexture != "" || material.BaseColorTextureMime != "application/x-onixtex" {
			t.Fatalf("external texture was not embedded: %+v", material)
		}
		return
	}
	t.Fatal("preprocessor omitted external model")
}

func TestPreprocessCompilesFBXModel(t *testing.T) {
	source := fstest.MapFS{
		"models/triangle.fbx": {Data: testTriangleFBX(t)},
	}
	files, err := preprocessModelResources(source, []ModelSpec{{ID: "triangle", Path: "models/triangle.fbx"}}, nil)
	if err != nil {
		t.Fatalf("preprocess FBX: %v", err)
	}
	for _, file := range files {
		if file.Path == "models/triangle.fbx" && typedbin.IsEncoded(file.Data) {
			return
		}
	}
	t.Fatal("preprocessor omitted compiled FBX model")
}

func testTriangleBuffer() []byte {
	values := [...]float32{0, 0, 0, 1, 0, 0, 0, 1, 0}
	data := make([]byte, len(values)*4)
	for index, value := range values {
		binary.LittleEndian.PutUint32(data[index*4:], math.Float32bits(value))
	}
	return data
}

func addTestGLTFFloatAccessor(document *gltfDocument, data *[]byte, kind string, count int, values ...float32) int {
	start := len(*data)
	for _, value := range values {
		*data = binary.LittleEndian.AppendUint32(*data, math.Float32bits(value))
	}
	view := len(document.BufferViews)
	document.BufferViews = append(document.BufferViews, gltfBufferView{Buffer: 0, ByteOffset: uint64(start), ByteLength: uint64(len(*data) - start)})
	document.Accessors = append(document.Accessors, gltfAccessor{BufferView: &view, ComponentType: gltfComponentFloat, Count: uint64(count), Type: kind})
	return len(document.Accessors) - 1
}

func ptrInt(value int) *int { return &value }

func addTestGLTFUnsignedAccessor(document *gltfDocument, data *[]byte, kind string, count int, componentType uint32, values []byte) int {
	start := len(*data)
	*data = append(*data, values...)
	view := len(document.BufferViews)
	document.BufferViews = append(document.BufferViews, gltfBufferView{Buffer: 0, ByteOffset: uint64(start), ByteLength: uint64(len(values))})
	document.Accessors = append(document.Accessors, gltfAccessor{BufferView: &view, ComponentType: componentType, Count: uint64(count), Type: kind})
	return len(document.Accessors) - 1
}

func testIndexedTriangleBuffer(lastIndex uint16) []byte {
	data := append(testTriangleBuffer(), make([]byte, 6)...)
	binary.LittleEndian.PutUint16(data[36:], 0)
	binary.LittleEndian.PutUint16(data[38:], 1)
	binary.LittleEndian.PutUint16(data[40:], lastIndex)
	return data
}

func testNonFiniteTriangleBuffer() []byte {
	data := testIndexedTriangleBuffer(2)
	binary.LittleEndian.PutUint32(data[0:], math.Float32bits(float32(math.Inf(1))))
	return data
}

func testTriangleGLB() []byte {
	binaryChunk := make([]byte, 104)
	positions := [...][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}
	uvs := [...]float32{0, 0, 1, 0, 0, 1}
	for vertex, position := range positions {
		for component, value := range position {
			binary.LittleEndian.PutUint32(binaryChunk[vertex*32+component*4:], math.Float32bits(value))
		}
		binary.LittleEndian.PutUint32(binaryChunk[vertex*32+20:], math.Float32bits(1))
		for component := range 2 {
			binary.LittleEndian.PutUint32(binaryChunk[vertex*32+24+component*4:], math.Float32bits(uvs[vertex*2+component]))
		}
	}
	binary.LittleEndian.PutUint16(binaryChunk[98:], 1)
	binary.LittleEndian.PutUint16(binaryChunk[100:], 2)
	jsonData := []byte(`{
  "asset":{"version":"2.0"},
  "buffers":[{"byteLength":102}],
  "bufferViews":[
	{"buffer":0,"byteLength":96,"byteStride":32},
	{"buffer":0,"byteOffset":96,"byteLength":6}
  ],
  "accessors":[
    {"bufferView":0,"componentType":5126,"count":3,"type":"VEC3"},
	{"bufferView":0,"byteOffset":12,"componentType":5126,"count":3,"type":"VEC3"},
	{"bufferView":0,"byteOffset":24,"componentType":5126,"count":3,"type":"VEC2"},
	{"bufferView":1,"componentType":5123,"count":3,"type":"SCALAR"}
  ],
  "meshes":[{"primitives":[{"attributes":{"POSITION":0,"NORMAL":1,"TEXCOORD_0":2},"indices":3}]}],
  "nodes":[{"mesh":0}],"scenes":[{"nodes":[0]}],"scene":0
}`)
	for len(jsonData)%4 != 0 {
		jsonData = append(jsonData, ' ')
	}
	data := make([]byte, 12+8+len(jsonData)+8+len(binaryChunk))
	copy(data[:4], "glTF")
	binary.LittleEndian.PutUint32(data[4:8], 2)
	binary.LittleEndian.PutUint32(data[8:12], uint32(len(data)))
	binary.LittleEndian.PutUint32(data[12:16], uint32(len(jsonData)))
	binary.LittleEndian.PutUint32(data[16:20], 0x4e4f534a)
	copy(data[20:], jsonData)
	offset := 20 + len(jsonData)
	binary.LittleEndian.PutUint32(data[offset:offset+4], uint32(len(binaryChunk)))
	binary.LittleEndian.PutUint32(data[offset+4:offset+8], 0x004e4942)
	copy(data[offset+8:], binaryChunk)
	return data
}

func testTriangleFBX(t *testing.T) []byte {
	t.Helper()
	document := fbx.NewDocument()
	geometry := fbx.NewGeometry("Triangle", []*geom.Vector3{
		geom.NewVector3(0, 0, 0),
		geom.NewVector3(100, 0, 0),
		geom.NewVector3(0, 100, 0),
	}, [][]int{{0, 1, 2}})
	model := fbx.NewModel("Triangle", "Mesh")
	model.SetTranslation(geom.NewVector3(100, 0, 0))
	document.AddObject(geometry)
	document.AddObject(model)
	document.AddConnection(model, geometry)
	document.AddConnection(document.Scene, model)
	var data bytes.Buffer
	if err := fbx.Write(&data, document); err != nil {
		t.Fatalf("write FBX fixture: %v", err)
	}
	return data.Bytes()
}

func TestGLTFSamplerAddressModes(t *testing.T) {
	importer := gltfImporter{document: gltfDocument{Textures: []gltfTexture{{}, {Sampler: ptrInt(0)}}, Samplers: []gltfSampler{{WrapS: 33071, WrapT: 33648, MinFilter: 9729}}}}
	defaults, err := importer.textureSampling(0)
	if err != nil {
		t.Fatal(err)
	}
	if defaults.WrapU != render.TextureAddressRepeat || defaults.WrapV != render.TextureAddressRepeat {
		t.Fatal("glTF default sampler must repeat")
	}
	specified, err := importer.textureSampling(1)
	if err != nil {
		t.Fatal(err)
	}
	if specified.WrapU != render.TextureAddressClamp || specified.WrapV != render.TextureAddressMirror || specified.Mipmap {
		t.Fatalf("sampler not preserved: %+v", specified)
	}
	importer.document.Samplers[0].WrapS = 123
	if _, err := importer.textureSampling(1); err == nil {
		t.Fatal("invalid wrap accepted")
	}
}

func TestPreprocessCompilesCollisionResource(t *testing.T) {
	source := fstest.MapFS{
		"resources/collisions/crate.collision.json": {Data: []byte(`{
  "mode":"singleConvex",
  "vertices":[[-1,-1,-1],[1,-1,-1],[1,1,-1],[-1,1,-1],[-1,-1,1],[1,-1,1],[1,1,1],[-1,1,1]]
}`)},
	}
	files, err := preprocessCollisionResources(source, []ModelSpec{{ID: "crate", Path: "models/crate.glb", Collision: "singleConvex", CollisionPath: "resources/collisions/crate.collision.json"}})
	if err != nil {
		t.Fatalf("preprocess collision resource: %v", err)
	}
	for _, file := range files {
		if file.Path != "resources/collisions/crate.collision.json" {
			continue
		}
		if !typedbin.IsEncoded(file.Data) {
			t.Fatal("collision resource was not encoded for release loading")
		}
		decoded, decodeErr := typedbin.Unmarshal[CollisionResourceSpec](file.Data)
		if decodeErr != nil || decoded.Mode != enginephysics.CollisionModeSingleConvex || decoded.Cooked == nil || !decoded.Cooked.ConvexHull.Cooked() {
			t.Fatalf("encoded collision resource = %+v, %v", decoded, decodeErr)
		}
		return
	}
	t.Fatal("preprocessor did not return the referenced collision resource")
}

func TestCollisionDoesNotHideMissingRenderModel(t *testing.T) {
	source := fstest.MapFS{"shape.collision.json": {Data: []byte(`{}`)}}
	model := ModelSpec{ID: "shape", Path: "missing.glb", CollisionPath: "shape.collision.json"}
	if _, err := preprocessModelResources(source, []ModelSpec{model}, nil); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("preprocess accepted missing model: %v", err)
	}
	r := &Resources{source: source}
	var b ecs.Bundle
	if err := r.AppendModContentRender3D(&b, ModComponents{Model: &model}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("render accepted missing model: %v", err)
	}
	model.Path = ""
	if err := r.AppendModContentRender3D(&b, ModComponents{Model: &model}); err != nil {
		t.Fatal("collision-only model requested a mesh", err)
	}
}

func TestSharedModelValidatesEveryAnimationSource(t *testing.T) {
	source := fstest.MapFS{
		"model.glb": {Data: testTriangleGLB()},
		"bad.json":  {Data: []byte(`[{"name":"move","duration":1,"tracks":[{"name":"missing.position","type":"vector","times":[0],"values":[0,0,0]}]}]`)},
	}
	models := []ModelSpec{{ID: "first", Path: "model.glb"}, {ID: "second", Path: "model.glb", AnimationPath: "bad.json"}}
	if _, err := preprocessModelResources(source, models, nil); err == nil || !strings.Contains(err.Error(), `"second" animationPath`) {
		t.Fatal("unvalidated second animation", err)
	}
}

func TestBuildInputsCollectUniquePrivateAssetsDuringValidation(t *testing.T) {
	const model = `"model":{"id":"body","path":"shape.glb"}`
	const rigby2d = `"rigby2d":{"source":{"id":"rig","skeleton":"rig.json","atlas":"rig.atlas","texture":"rig.png"}}`
	source := fstest.MapFS{
		"resources/project.json":     {Data: []byte(`{"entry":"main.json"}`)},
		"resources/scenes/main.json": {Data: []byte(`{"modules":[{"id":"actor","mod":"actor"}]}`)},
		"actor/mod.json":             {Data: []byte(`{"space":"world","components":{` + model + `},"elements":[{"id":"body_copy","components":{` + model + `}},{"id":"a","components":{` + rigby2d + `}},{"id":"b","components":{` + rigby2d + `}}]}`)},
		"actor/shape.glb":            {}, "actor/rig.json": {}, "actor/rig.atlas": {}, "actor/rig.png": {},
		"draft/mod.json":  {Data: []byte(`{"space":"world","components":{` + model + `}}`)},
		"draft/shape.glb": {},
	}
	build, err := CompileBuildInputs(source, ".")
	if err != nil {
		t.Fatal(err)
	}
	inputs := build.PackageInputs().inputs
	if len(inputs) != 1 || len(inputs["actor"].models) != 1 || len(inputs["actor"].rigs) != 1 {
		t.Fatal("duplicate or unused assets reached preprocessing", inputs)
	}
	for _, test := range []struct{ key, original, replacement string }{
		{"model", "shape.glb", "other.glb"},
		{"rigby2d", "rig.png", "other.png"},
	} {
		copySource := source["actor/mod.json"].Data
		source["actor/mod.json"].Data = bytes.Replace(copySource, []byte(test.original), []byte(test.replacement), 1)
		source["actor/"+test.replacement] = &fstest.MapFile{}
		if _, err := CompileBuildInputs(source, "."); err == nil || !strings.Contains(err.Error(), "conflicting private "+test.key) {
			t.Fatal("missing conflict", err)
		}
		source["actor/mod.json"].Data = copySource
	}
}
