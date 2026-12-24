package editor

import (
	"slices"

	"github.com/onix-engine/onix/project"
)

type projectImageDecoderDescriptor struct {
	ID         project.ImageDecoderID
	ImportName string
	ImportPath string
}

var projectImageDecoderDescriptors = [...]projectImageDecoderDescriptor{
	{ID: project.ImageDecoderGIF, ImportName: "graphicsgif", ImportPath: "github.com/onix-engine/onix/graphics/codec/gif"},
	{ID: project.ImageDecoderJPEG, ImportName: "graphicsjpeg", ImportPath: "github.com/onix-engine/onix/graphics/codec/jpeg"},
	{ID: project.ImageDecoderPNG, ImportName: "graphicspng", ImportPath: "github.com/onix-engine/onix/graphics/codec/png"},
	{ID: project.ImageDecoderWebP, ImportName: "graphicswebp", ImportPath: "github.com/onix-engine/onix/graphics/codec/webp"},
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
	Register   bool
}

// Keep this table in the editor because it is the code-generation boundary:
// manifest IDs are stable data, while Go type names are compile-time API.
var projectRuntimeFeatureDescriptors = [...]projectRuntimeFeatureDescriptor{
	{ID: project.FeatureRender2D, GoType: "Render2D"},
	{ID: project.FeatureRender3D, GoType: "Render3D"},
	{ID: project.FeatureInput2D, GoType: "Input2D"},
	{ID: project.FeatureAnimations2D, GoType: "Animations2D"},
	{ID: project.FeatureSpriteTrails2D, GoType: "SpriteTrails2D"},
	{ID: project.FeatureParticles2D, GoType: "Particles2D"},
	{ID: project.FeatureTilemaps2D, GoType: "Tilemaps2D"},
	{ID: project.FeatureRigby2D, GoType: "Rigby2D"},
	{ID: project.FeaturePhysics2D, GoType: "Physics2D"},
	{ID: project.FeaturePhysics3D, GoType: "Physics3D"},
	{ID: project.FeatureUIControls, GoType: "UIControls"},
	{ID: project.FeatureUIWidgets, GoType: "UIWidgets"},
	{ID: project.FeatureUITextInput, GoType: "UITextInput"},
	{ID: project.FeatureUIMarkdown, GoType: "UIMarkdown[markdown.Feature]", ImportName: "markdown", ImportPath: "github.com/onix-engine/onix/ui/markdown"},
	{ID: project.FeatureUIHTML, GoType: "UIHTML"},
	{ID: project.FeatureWebView, GoType: "WebView", ImportName: "onixwebview", ImportPath: "github.com/onix-engine/onix/window/webview", Register: true},
	{ID: project.FeatureFileDialogs, ImportName: "filedialog", ImportPath: "github.com/onix-engine/onix/window/filedialog", Register: true},
}

func setProjectResource(config project.EngineConfig, id project.ResourceID, enabled bool) project.EngineConfig {
	if index := slices.Index(config.Resources, id); index >= 0 {
		if !enabled {
			config.Resources = slices.Delete(slices.Clone(config.Resources), index, index+1)
		}
	} else if enabled {
		config.Resources = append(slices.Clip(config.Resources), id)
	}
	return config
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
