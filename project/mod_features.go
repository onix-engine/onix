package project

import (
	"path"
	"slices"
	"strings"
)

// UsedMods marks definitions instantiated by any registered scene.
func (p *ProjectPlan) UsedMods() []bool {
	used := make([]bool, len(p.Mods))
	for _, s := range p.Scenes {
		for _, i := range s.Instances {
			used[i.Mod] = true
		}
	}
	return used
}

// NamedResourceKinds identifies the module registrations retained by a build.
type NamedResourceKinds uint8

const (
	NamedFont NamedResourceKinds = 1 << iota
	NamedVideo
	NamedHTML
	NamedAudio
	AllNamedResources = NamedFont | NamedVideo | NamedHTML | NamedAudio
)

func namedResourceKind(id string) NamedResourceKinds {
	switch id {
	case "font", string(ResourceFonts):
		return NamedFont
	case "video", string(ResourceVideos):
		return NamedVideo
	case string(ResourceHTML):
		return NamedHTML
	case string(ResourceAudio):
		return NamedAudio
	}
	return 0
}

// RuntimeProfile is the build-time selection shared by generated code and assets.
type RuntimeProfile struct {
	AudioExtensions []string
	UsedMods        []bool
	Systems         []RuntimeFeatureID
	Content         ModContentFeatures
	NamedResources  NamedResourceKinds
}

// RuntimeFeatures lists explicitly enabled systems and those required by scenes.
func (p *ProjectPlan) RuntimeFeatures() []RuntimeFeatureID {
	return p.RuntimeProfile().Systems
}

func (p *ProjectPlan) RuntimeProfile() RuntimeProfile {
	used := p.UsedMods()
	features := make(map[RuntimeFeatureID]bool, len(p.Spec.Engine.Features))
	var authored ModContentFeatures
	var named NamedResourceKinds
	var audioExtensions []string
	for _, id := range p.Spec.Engine.Resources {
		named |= namedResourceKind(string(id))
	}
	for _, f := range p.Spec.Engine.Features {
		features[f] = true
		if f == FeatureRender2D {
			authored |= ModContent2D
		}
	}
	content := func(c ModComponents) {
		authored |= c.ContentFeatures()
		if c.Input != nil && c.Input.Pointer {
			features[FeatureInput2D] = true
		}
		if c.Emitter != nil {
			features[FeatureRender2D] = true
		}
		if c.RigidBody3D != nil || c.TriangleMeshCollider3D != nil || c.ConvexHullCollider3D != nil || c.CompoundCollider3D != nil {
			features[FeaturePhysics3D] = true
		}
	}
	for i := range p.Mods {
		if used[i] {
			m := &p.Mods[i]
			for _, entry := range m.Resources {
				named |= namedResourceKind(entry.Kind)
				if entry.Kind == "audio" {
					ext := strings.ToLower(path.Ext(entry.Path))
					if !slices.Contains(audioExtensions, ext) {
						audioExtensions = append(audioExtensions, ext)
					}
				}
			}
			for _, slot := range m.Slots {
				if slot.Type == VisualValue {
					features[FeatureRender2D] = true
				}
			}
			content(m.Spec.Components)
			for _, e := range m.Elements {
				content(e.Spec.Components)
			}
		}
	}
	if authored&(ModContent2D|ModContentTrail|ModContentHTML|ModContentTilemaps|ModContentSpine) != 0 {
		features[FeatureRender2D] = true
	}
	for _, feature := range [...]struct {
		id      RuntimeFeatureID
		content ModContentFeatures
	}{
		{FeatureAnimations2D, ModContentAnimations},
		{FeatureSpriteTrails2D, ModContentTrail},
		{FeatureUIControls, ModContentLayout},
		{FeatureUIHTML, ModContentHTML},
		{FeatureParticles2D, ModContentParticles},
		{FeatureTilemaps2D, ModContentTilemaps},
		{FeatureSpine2D, ModContentSpine},
		{FeatureRender3D, ModContentRender3D},
		{FeaturePhysics2D, ModContentPhysics2D},
	} {
		if authored&feature.content != 0 {
			features[feature.id] = true
		}
	}
	result := make([]RuntimeFeatureID, 0, len(features))
	for f := range features {
		result = append(result, f)
	}
	slices.Sort(result)
	return RuntimeProfile{UsedMods: used, Systems: result, Content: authored, NamedResources: named, AudioExtensions: audioExtensions}
}
