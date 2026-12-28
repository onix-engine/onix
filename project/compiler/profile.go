package compiler

import (
	"path"
	"slices"
	"strings"

	"github.com/onix-engine/onix/project"
)

func namedResourceKind(id project.ResourceID) project.NamedResourceKinds {
	switch id {
	case project.ResourceFont:
		return project.NamedFont
	case project.ResourceVideo:
		return project.NamedVideo
	case project.ResourceHTML:
		return project.NamedHTML
	case project.ResourceAudio:
		return project.NamedAudio
	}
	return 0
}

// BuildInputs combines the compiled project with data for code generation
// and packaging. Only CompiledProject is written to modules.bin.
type BuildInputs struct {
	*project.CompiledProject
	assets           map[project.ModID]project.ModAssetInputs
	ImageDecoders    []project.ImageDecoderID
	AudioExtensions  []string
	UsedMods         []bool
	usedCount        int
	Content          project.ModContentFeatures
	NamedResources   project.NamedResourceKinds
	HasShaderSources bool
	UsesSVG          bool
	UsesHTML         bool
	NativeControls   bool
	RenderOutputs    bool
	PaintLists       bool
	UltraHDR         bool
	AllAudioDecoders bool
}

func (p *BuildInputs) PackageInputs() *project.PackageInputs {
	out := &project.PackageInputs{CompiledProject: p.CompiledProject, Assets: p.assets, HasShaderSources: p.HasShaderSources}
	if p.usedCount == len(p.Mods) && !p.HasShaderSources {
		return out
	}
	compiled := *p.CompiledProject
	out.CompiledProject = &compiled
	if p.usedCount == 0 {
		// Match a project without definitions, including its binary fingerprint.
		compiled.Mods = nil
		return out
	}
	if p.usedCount == len(p.Mods) {
		compiled.Mods = slices.Clone(p.Mods)
		return out
	}
	remap := make([]uint32, len(p.Mods))
	compiled.Mods = make([]project.CompiledMod, 0, p.usedCount)
	for old, used := range p.UsedMods {
		if used {
			remap[old] = uint32(len(compiled.Mods))
			compiled.Mods = append(compiled.Mods, p.Mods[old])
		}
	}
	compiled.Scenes = slices.Clone(p.Scenes)
	for i := range compiled.Scenes {
		instances := slices.Clone(compiled.Scenes[i].Instances)
		for j := range instances {
			instances[j].Mod = remap[instances[j].Mod]
		}
		compiled.Scenes[i].Instances = instances
	}
	return out
}

// Build once after resolving all scenes. UsedMods is populated while flattening
// instances, including children and definitions shared by multiple scenes.
func (p *BuildInputs) resolveProfile() {
	features := make(map[project.RuntimeFeatureID]bool, len(p.Spec.Engine.Features))
	var authored project.ModContentFeatures
	var named project.NamedResourceKinds
	var audioExtensions []string
	p.ImageDecoders = slices.Clone(p.Spec.Engine.ImageDecoders)
	for _, id := range p.Spec.Engine.Resources {
		named |= namedResourceKind(id)
		if id == project.ResourceAudio {
			p.AllAudioDecoders = true
		}
	}
	for _, f := range p.Spec.Engine.Features {
		features[f] = true
		if f == project.FeatureRender2D {
			authored |= project.ModContent2D
		}
	}
	content := func(c project.ModComponents) {
		authored |= c.ContentFeatures()
		if c.Shader != nil && c.Shader.SourcePaths() != [2]string{} {
			p.HasShaderSources = true
		}
		if c.Camera != nil && c.Camera.Environment != nil {
			switch strings.ToLower(path.Ext(c.Camera.Environment.Path)) {
			case ".jpg", ".jpeg":
				p.UltraHDR = true
			}
		}
		if c.Input != nil && c.Input.Pointer {
			features[project.FeatureInput2D] = true
		}
		if c.Emitter != nil {
			features[project.FeatureRender2D] = true
		}
		if c.RigidBody3D != nil || c.TriangleMeshCollider3D != nil || c.ConvexHullCollider3D != nil || c.CompoundCollider3D != nil {
			features[project.FeaturePhysics3D] = true
		}
	}
	for i := range p.Mods {
		if !p.UsedMods[i] {
			delete(p.assets, p.Mods[i].ID)
			continue
		}
		p.usedCount++
		m := &p.Mods[i]
		for _, entry := range m.Resources {
			named |= namedResourceKind(entry.Kind)
			if entry.Kind == project.ResourceAudio {
				ext := strings.ToLower(path.Ext(entry.Path))
				if !slices.Contains(audioExtensions, ext) {
					audioExtensions = append(audioExtensions, ext)
				}
			}
		}
		if len(m.Mounts) != 0 {
			p.RenderOutputs = true
			features[project.FeatureRender2D] = true
		}
		content(m.Components)
		for j := range m.Elements {
			content(m.Elements[j].Components)
		}
	}
	if authored&(project.ModContent2D|project.ModContentTrail|project.ModContentHTML|project.ModContentTilemaps|project.ModContentRigby2D) != 0 {
		features[project.FeatureRender2D] = true
	}
	for _, feature := range [...]struct {
		id      project.RuntimeFeatureID
		content project.ModContentFeatures
	}{
		{project.FeatureAnimations2D, project.ModContentAnimations},
		{project.FeatureSpriteTrails2D, project.ModContentTrail},
		{project.FeatureUIControls, project.ModContentLayout},
		{project.FeatureUIHTML, project.ModContentHTML},
		{project.FeatureParticles2D, project.ModContentParticles},
		{project.FeatureTilemaps2D, project.ModContentTilemaps},
		{project.FeatureRigby2D, project.ModContentRigby2D},
		{project.FeatureRender3D, project.ModContentRender3D},
		{project.FeaturePhysics2D, project.ModContentPhysics2D},
	} {
		if features[feature.id] {
			authored |= feature.content
		} else if authored&feature.content != 0 {
			features[feature.id] = true
		}
	}
	p.NativeControls = features[project.FeatureUIWidgets] || features[project.FeatureUIControls] || features[project.FeatureUITextInput] || features[project.FeatureUIMarkdown]
	p.UsesHTML = features[project.FeatureUIHTML] || named&project.NamedHTML != 0
	p.RenderOutputs = p.RenderOutputs || named&project.NamedFont != 0
	p.PaintLists = features[project.FeatureUIHTML] || features[project.FeatureUIMarkdown]
	// Explicit system choices also support content created by Go code.
	// Collision data may already be present without a physics system.
	if p.NativeControls || features[project.FeatureWebView] || features[project.FeatureUIHTML] {
		authored |= project.ModContentLayout
	}
	if features[project.FeaturePhysics3D] {
		authored |= project.ModContentPhysics3D
	}
	result := make([]project.RuntimeFeatureID, 0, len(features))
	for f := range features {
		result = append(result, f)
	}
	slices.Sort(result)
	p.Systems = result
	p.Content = authored
	p.NamedResources = named
	p.AudioExtensions = audioExtensions
}

// IncludeAssetExtension records dependencies as the collector discovers them.
// ext is the lower-case extension including the leading dot.
func (p *BuildInputs) IncludeAssetExtension(ext string) {
	var id project.ImageDecoderID
	switch ext {
	case ".png":
		id = project.ImageDecoderPNG
	case ".jpg", ".jpeg":
		id = project.ImageDecoderJPEG
	case ".gif":
		id = project.ImageDecoderGIF
	case ".webp":
		id = project.ImageDecoderWebP
	case ".svg":
		p.UsesSVG = true
		return
	case ".html", ".htm":
		p.UsesHTML = true
		return
	default:
		return
	}
	if !slices.Contains(p.ImageDecoders, id) {
		p.ImageDecoders = append(p.ImageDecoders, id)
	}
}
