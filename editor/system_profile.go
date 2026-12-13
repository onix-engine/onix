package editor

import (
	"slices"

	"github.com/onix-engine/onix/project"
)

type projectImageDecoderDescriptor struct {
	ID         project.ImageDecoderID
	ImportName string
	ImportPath string
	GoType     string
}

var projectImageDecoderDescriptors = [...]projectImageDecoderDescriptor{
	{ID: project.ImageDecoderGIF, ImportName: "graphicsgif", ImportPath: "github.com/onix-engine/onix/graphics/codec/gif", GoType: "graphicsgif.Decoder"},
	{ID: project.ImageDecoderJPEG, ImportName: "graphicsjpeg", ImportPath: "github.com/onix-engine/onix/graphics/codec/jpeg", GoType: "graphicsjpeg.Decoder"},
	{ID: project.ImageDecoderPNG, ImportName: "graphicspng", ImportPath: "github.com/onix-engine/onix/graphics/codec/png", GoType: "graphicspng.Decoder"},
	{ID: project.ImageDecoderWebP, ImportName: "graphicswebp", ImportPath: "github.com/onix-engine/onix/graphics/codec/webp", GoType: "graphicswebp.Decoder"},
}

// projectTextureContainerDecoder is not a user-selectable image format. A
// platform that packs block-compressed textures always has to read them back,
// so the container decoder follows the texture compression switch instead of
// the image decoder list.
var projectTextureContainerDecoder = projectImageDecoderDescriptor{
	ImportName: "ontex",
	ImportPath: "github.com/onix-engine/onix/graphics/codec/ontex",
	GoType:     "ontex.Decoder",
}

func projectImageDecoderEnabled(decoders []project.ImageDecoderID, id project.ImageDecoderID) bool {
	for _, decoder := range decoders {
		if decoder == id {
			return true
		}
	}
	return false
}

func setProjectImageDecoder(decoders []project.ImageDecoderID, id project.ImageDecoderID, enabled bool) []project.ImageDecoderID {
	if enabled {
		if projectImageDecoderEnabled(decoders, id) {
			return decoders
		}
		return append(decoders, id)
	}
	for index, decoder := range decoders {
		if decoder != id {
			continue
		}
		copy(decoders[index:], decoders[index+1:])
		return decoders[:len(decoders)-1]
	}
	return decoders
}

type projectRuntimeFeatureDescriptor struct {
	ID         project.RuntimeFeatureID
	GoType     string
	ImportName string
	ImportPath string
	Content    []string
	Register   bool
}

// Keep this table in the editor because it is the code-generation boundary:
// manifest IDs are stable data, while Go type names are compile-time API.
var projectRuntimeFeatureDescriptors = [...]projectRuntimeFeatureDescriptor{
	{ID: project.FeatureRender2D, GoType: "Render2D"},
	{ID: project.FeatureRender3D, Content: []string{"Render3DContent"}, GoType: "Render3D"},
	{ID: project.FeatureInput2D, GoType: "Input2D"},
	{ID: project.FeatureAnimations2D, Content: []string{"AnimationsContent"}, GoType: "Animations2D"},
	{ID: project.FeatureSpriteTrails2D, Content: []string{"TrailsContent"}, GoType: "SpriteTrails2D"},
	{ID: project.FeatureParticles2D, Content: []string{"ParticlesContent"}, GoType: "Particles2D"},
	{ID: project.FeatureTilemaps2D, Content: []string{"TilemapsContent"}, GoType: "Tilemaps2D"},
	{ID: project.FeatureSpine2D, Content: []string{"SpineContent"}, GoType: "Spine2D"},
	{ID: project.FeaturePhysics2D, Content: []string{"Physics2DContent"}, GoType: "Physics2D"},
	{ID: project.FeaturePhysics3D, Content: []string{"Physics3DContent"}, GoType: "Physics3D"},
	{ID: project.FeatureUIControls, Content: []string{"LayoutContent"}, GoType: "UIControls"},
	{ID: project.FeatureUIWidgets, Content: []string{"LayoutContent"}, GoType: "UIWidgets"},
	{ID: project.FeatureUITextInput, Content: []string{"LayoutContent"}, GoType: "UITextInput"},
	{ID: project.FeatureUIMarkdown, Content: []string{"LayoutContent"}, GoType: "UIMarkdown[markdown.Feature]", ImportName: "markdown", ImportPath: "github.com/onix-engine/onix/ui/markdown"},
	{ID: project.FeatureUIHTML, Content: []string{"LayoutContent", "HTMLContent"}, GoType: "UIHTML"},
	{ID: project.FeatureWebView, Content: []string{"LayoutContent"}, GoType: "WebView", ImportName: "onixwebview", ImportPath: "github.com/onix-engine/onix/window/webview", Register: true},
	{ID: project.FeatureFileDialogs, ImportName: "filedialog", ImportPath: "github.com/onix-engine/onix/window/filedialog", Register: true},
}

func setProjectResource(config project.EngineConfig, id project.ResourceID, enabled bool) (project.EngineConfig, []project.ResourceID) {
	resources := slices.Clone(config.Resources)
	added := make([]project.ResourceID, 0, 1)
	set := func(resource project.ResourceID) {
		for _, current := range resources {
			if current == resource {
				return
			}
		}
		resources = append(resources, resource)
		added = append(added, resource)
	}
	if enabled {
		set(id)
		switch id {
		case project.ResourceSpine:
			set(project.ResourceImages)
		}
	} else {
		for index := 0; index < len(resources); {
			current := resources[index]
			if current != id && !(id == project.ResourceImages && current == project.ResourceSpine) {
				index++
				continue
			}
			copy(resources[index:], resources[index+1:])
			resources = resources[:len(resources)-1]
		}
	}
	config.Resources = resources
	return config, added
}

func setProjectRuntimeFeature(config project.EngineConfig, id project.RuntimeFeatureID, enabled bool) (project.EngineConfig, []project.RuntimeFeatureID) {
	features := slices.Clone(config.Features)
	added := make([]project.RuntimeFeatureID, 0, 4)
	set := func(feature project.RuntimeFeatureID) {
		for _, current := range features {
			if current == feature {
				return
			}
		}
		features = append(features, feature)
		added = append(added, feature)
	}
	if enabled {
		set(id)
		for _, dependency := range id.Dependencies() {
			set(dependency)
		}
	} else {
		for index := 0; index < len(features); {
			current := features[index]
			if current != id && !slices.Contains(current.Dependencies(), id) {
				index++
				continue
			}
			copy(features[index:], features[index+1:])
			features = features[:len(features)-1]
		}
	}
	config.Features = features
	return config, added
}
