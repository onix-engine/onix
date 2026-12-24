package project

import (
	"path"
	"slices"
	"strings"
)

// NamedResourceKinds identifies the module registrations retained by a build.
type NamedResourceKinds uint8

const (
	NamedFont NamedResourceKinds = 1 << iota
	NamedVideo
	NamedHTML
	NamedAudio
	AllNamedResources = NamedFont | NamedVideo | NamedHTML | NamedAudio
)

func namedResourceKind(id ResourceID) NamedResourceKinds {
	switch id {
	case ResourceFont:
		return NamedFont
	case ResourceVideo:
		return NamedVideo
	case ResourceHTML:
		return NamedHTML
	case ResourceAudio:
		return NamedAudio
	}
	return 0
}

// BuildInputs combines the compiled project with data for code generation
// and packaging. Only CompiledProject is written to modules.bin.
type BuildInputs struct {
	*CompiledProject
	inputs           map[ModID]modAssetInputs
	ImageDecoders    []ImageDecoderID
	AudioExtensions  []string
	UsedMods         []bool
	usedCount        int
	Content          ModContentFeatures
	NamedResources   NamedResourceKinds
	HasShaderSources bool
	UsesSVG          bool
	UsesHTML         bool
	NativeControls   bool
	RenderOutputs    bool
	PaintLists       bool
	UltraHDR         bool
	AllAudioDecoders bool
}

// The compiler records each validated source once in declaration order.
type modAssetInputs struct {
	models  []ModelSpec
	rigs    []Rigby2DSpec
	shaders []int
}

// PackageInputs holds the reachable definitions and asset inputs for one target.
// Shader compilation replaces private element slices before serialization.
type PackageInputs struct {
	*CompiledProject
	inputs           map[ModID]modAssetInputs
	HasShaderSources bool
}

func (p *BuildInputs) PackageInputs() *PackageInputs {
	out := &PackageInputs{CompiledProject: p.CompiledProject, inputs: p.inputs, HasShaderSources: p.HasShaderSources}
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
	compiled.Mods = make([]CompiledMod, 0, p.usedCount)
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
	features := make(map[RuntimeFeatureID]bool, len(p.Spec.Engine.Features))
	var authored ModContentFeatures
	var named NamedResourceKinds
	var audioExtensions []string
	p.ImageDecoders = slices.Clone(p.Spec.Engine.ImageDecoders)
	for _, id := range p.Spec.Engine.Resources {
		named |= namedResourceKind(id)
		if id == ResourceAudio {
			p.AllAudioDecoders = true
		}
	}
	for _, f := range p.Spec.Engine.Features {
		features[f] = true
		if f == FeatureRender2D {
			authored |= ModContent2D
		}
	}
	content := func(c ModComponents) {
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
		if !p.UsedMods[i] {
			delete(p.inputs, p.Mods[i].ID)
			continue
		}
		p.usedCount++
		m := &p.Mods[i]
		for _, entry := range m.Resources {
			named |= namedResourceKind(entry.Kind)
			if entry.Kind == ResourceAudio {
				ext := strings.ToLower(path.Ext(entry.Path))
				if !slices.Contains(audioExtensions, ext) {
					audioExtensions = append(audioExtensions, ext)
				}
			}
		}
		for j := range m.Slots {
			if m.Slots[j].Type == VisualValue {
				p.RenderOutputs = true
				features[FeatureRender2D] = true
			}
		}
		content(m.Components)
		for j := range m.Elements {
			content(m.Elements[j].Components)
		}
	}
	if authored&(ModContent2D|ModContentTrail|ModContentHTML|ModContentTilemaps|ModContentRigby2D) != 0 {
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
		{FeatureRigby2D, ModContentRigby2D},
		{FeatureRender3D, ModContentRender3D},
		{FeaturePhysics2D, ModContentPhysics2D},
	} {
		if features[feature.id] {
			authored |= feature.content
		} else if authored&feature.content != 0 {
			features[feature.id] = true
		}
	}
	p.NativeControls = features[FeatureUIWidgets] || features[FeatureUIControls] || features[FeatureUITextInput] || features[FeatureUIMarkdown]
	p.UsesHTML = features[FeatureUIHTML] || named&NamedHTML != 0
	p.RenderOutputs = p.RenderOutputs || named&NamedFont != 0
	p.PaintLists = features[FeatureUIHTML] || features[FeatureUIMarkdown]
	// Explicit system choices also support content created by Go code.
	// Collision data may already be present without a physics system.
	if p.NativeControls || features[FeatureWebView] || features[FeatureUIHTML] {
		authored |= ModContentLayout
	}
	if features[FeaturePhysics3D] {
		authored |= ModContentPhysics3D
	}
	result := make([]RuntimeFeatureID, 0, len(features))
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
	var id ImageDecoderID
	switch ext {
	case ".png":
		id = ImageDecoderPNG
	case ".jpg", ".jpeg":
		id = ImageDecoderJPEG
	case ".gif":
		id = ImageDecoderGIF
	case ".webp":
		id = ImageDecoderWebP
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
