package project

import (
	"errors"
	"github.com/onix-engine/onix/internal/errutil"
	"strconv"
)

// RuntimeFeatureID identifies one engine-owned runtime feature in a project
// manifest. IDs are persisted instead of Go type names so manifests remain
// stable when a feature's implementation changes.
type RuntimeFeatureID string

// ResourceID identifies one resource family enabled by a project.
type ResourceID string

// ImageDecoderID identifies one statically linked image format decoder.
type ImageDecoderID string

const (
	ResourceImages    ResourceID = "images"
	ResourceFonts     ResourceID = "fonts"
	ResourceAudio     ResourceID = "audio"
	ResourceVideos    ResourceID = "videos"
	ResourceParticles ResourceID = "particles"
	ResourceTilemaps  ResourceID = "tilemaps"
	ResourceModels    ResourceID = "models"
	ResourceSpine     ResourceID = "spine"
	ResourceShaders   ResourceID = "shaders"
	ResourceHTML      ResourceID = "html"
)

const (
	ImageDecoderGIF  ImageDecoderID = "gif"
	ImageDecoderJPEG ImageDecoderID = "jpeg"
	ImageDecoderPNG  ImageDecoderID = "png"
	ImageDecoderWebP ImageDecoderID = "webp"
)

const (
	FeatureRender2D       RuntimeFeatureID = "render2d"
	FeatureRender3D       RuntimeFeatureID = "render3d"
	FeatureInput2D        RuntimeFeatureID = "input2d"
	FeatureAnimations2D   RuntimeFeatureID = "animations2d"
	FeatureSpriteTrails2D RuntimeFeatureID = "sprite-trails2d"
	FeatureParticles2D    RuntimeFeatureID = "particles2d"
	FeatureTilemaps2D     RuntimeFeatureID = "tilemaps2d"
	FeatureSpine2D        RuntimeFeatureID = "spine2d"
	FeaturePhysics2D      RuntimeFeatureID = "physics2d"
	FeaturePhysics3D      RuntimeFeatureID = "physics3d"
	FeatureUIControls     RuntimeFeatureID = "ui-controls"
	FeatureUIWidgets      RuntimeFeatureID = "ui-widgets"
	FeatureUITextInput    RuntimeFeatureID = "ui-text-input"
	FeatureUIMarkdown     RuntimeFeatureID = "ui-markdown"
	FeatureUIHTML         RuntimeFeatureID = "ui-html"
	FeatureWebView        RuntimeFeatureID = "webview"
	FeatureFileDialogs    RuntimeFeatureID = "file-dialogs"
)

// EngineConfig contains explicit project-level runtime and resource choices.
// The editor turns feature IDs into static InstallSystems calls during code
// generation.
type EngineConfig struct {
	Features      []RuntimeFeatureID `json:"features,omitempty"`
	Resources     []ResourceID       `json:"resources,omitempty"`
	ImageDecoders []ImageDecoderID   `json:"imageDecoders,omitempty"`
	// TextureCompressionExcludes lists project-relative resources that must keep
	// their source pixels, for example "resources/ui.png". This is useful for
	// pixel-art and other assets where block compression is visibly lossy.
	TextureCompressionExcludes []string `json:"textureCompressionExcludes,omitempty"`
	// TextureCompression enables build-time block compression for module assets.
	TextureCompression bool `json:"textureCompression,omitempty"`
}

// Validate checks IDs, duplicates, and explicit feature dependencies.
func (config EngineConfig) Validate() error {
	for index, id := range config.Resources {
		if !validResourceID(id) {
			return errutil.Quoted("unsupported project resource ", string(id))
		}
		for _, previous := range config.Resources[:index] {
			if previous == id {
				return errutil.Quoted("duplicate project resource ", string(id))
			}
		}
	}
	for index, id := range config.ImageDecoders {
		if !validImageDecoderID(id) {
			return errutil.Quoted("unsupported image decoder ", string(id))
		}
		for _, previous := range config.ImageDecoders[:index] {
			if previous == id {
				return errutil.Quoted("duplicate image decoder ", string(id))
			}
		}
	}
	for index, id := range config.Features {
		if !validRuntimeFeatureID(id) {
			return errutil.Quoted("unsupported runtime feature ", string(id))
		}
		for _, previous := range config.Features[:index] {
			if previous == id {
				return errutil.Quoted("duplicate runtime feature ", string(id))
			}
		}
	}
	for _, id := range config.Resources {
		if id == ResourceSpine && !containsResource(config.Resources, ResourceImages) {
			return errors.New("resource " + strconv.Quote(string(id)) + " requires " + strconv.Quote(string(ResourceImages)))
		}
	}
	for _, id := range config.Features {
		for _, dependency := range id.Dependencies() {
			if !containsRuntimeFeature(config.Features, dependency) {
				return errors.New("runtime feature " + strconv.Quote(string(id)) + " requires " + strconv.Quote(string(dependency)))
			}
		}
	}
	return nil
}

func containsResource(values []ResourceID, id ResourceID) bool {
	for _, value := range values {
		if value == id {
			return true
		}
	}
	return false
}

func containsRuntimeFeature(values []RuntimeFeatureID, id RuntimeFeatureID) bool {
	for _, value := range values {
		if value == id {
			return true
		}
	}
	return false
}

// Dependencies lists the runtime features required in a project's engine configuration.
func (id RuntimeFeatureID) Dependencies() []RuntimeFeatureID {
	switch id {
	case FeatureAnimations2D, FeatureSpriteTrails2D, FeatureParticles2D, FeatureTilemaps2D, FeatureSpine2D:
		return []RuntimeFeatureID{FeatureRender2D}
	case FeatureUIControls, FeatureUIWidgets, FeatureUIHTML, FeatureUIMarkdown:
		return []RuntimeFeatureID{FeatureRender2D, FeatureInput2D}
	case FeatureUITextInput:
		return []RuntimeFeatureID{FeatureRender2D, FeatureInput2D, FeatureUIWidgets}
	default:
		return nil
	}
}

func validImageDecoderID(id ImageDecoderID) bool {
	switch id {
	case ImageDecoderGIF, ImageDecoderJPEG, ImageDecoderPNG, ImageDecoderWebP:
		return true
	default:
		return false
	}
}

// HasFeature reports whether a runtime feature is explicitly enabled.
func (config EngineConfig) HasFeature(id RuntimeFeatureID) bool {
	for _, enabled := range config.Features {
		if enabled == id {
			return true
		}
	}
	return false
}

// HasResource reports whether a resource family is explicitly enabled.
func (config EngineConfig) HasResource(id ResourceID) bool {
	for _, enabled := range config.Resources {
		if enabled == id {
			return true
		}
	}
	return false
}

func validResourceID(id ResourceID) bool {
	switch id {
	case ResourceImages, ResourceFonts, ResourceAudio, ResourceVideos, ResourceParticles, ResourceTilemaps, ResourceModels, ResourceSpine, ResourceShaders, ResourceHTML:
		return true
	default:
		return false
	}
}

func validRuntimeFeatureID(id RuntimeFeatureID) bool {
	switch id {
	case FeatureRender2D, FeatureRender3D,
		FeatureInput2D, FeatureAnimations2D, FeatureSpriteTrails2D,
		FeatureParticles2D, FeatureTilemaps2D, FeatureSpine2D, FeaturePhysics2D, FeaturePhysics3D,
		FeatureUIControls, FeatureUIWidgets,
		FeatureUITextInput, FeatureUIMarkdown, FeatureUIHTML, FeatureWebView, FeatureFileDialogs:
		return true
	default:
		return false
	}
}
