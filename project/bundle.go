package project

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"math"
	pathpkg "path"
	"strconv"
	"strings"
	"sync"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/typedbin"
	enginephysics "github.com/onix-engine/onix/physics"
	"github.com/onix-engine/onix/resource"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/scene/render3d"
	spineruntime "github.com/onix-engine/onix/spine"
	onixtext "github.com/onix-engine/onix/text"
	"github.com/onix-engine/onix/window"
)

// optionalResourceStore keeps feature-specific resource caches behind the
// resource lifecycle boundary. Narrow profiles leave these fields nil, so the
// concrete video/HTML cache instantiations are not reachable from their build.
type optionalResourceStore interface {
	resourceDisposer
	resourceStatisticsProvider
}

type modelResource struct {
	mesh          *graphics.Mesh
	material      *graphics.StandardMaterial
	materials     []graphics.StandardMaterial
	ownedTextures []*graphics.Texture
	asset         compiledModelResource
	collision     enginephysics.CookedCollision
	hasCollision  bool
}

func (value modelResource) dispose() error {
	var disposeErr error
	if value.mesh != nil {
		disposeErr = value.mesh.Dispose()
	}
	for _, texture := range value.ownedTextures {
		if texture != nil {
			disposeErr = errors.Join(disposeErr, texture.Dispose())
		}
	}
	return disposeErr
}

type WindowConfig struct {
	TPS                 *int                  `json:"tps"`
	Vsync               *bool                 `json:"vsync"`
	Antialias           *bool                 `json:"antialias,omitempty"`
	AlwaysOnTop         *bool                 `json:"alwaysOnTop,omitempty"`
	Border              *bool                 `json:"border,omitempty"`
	Shadow              *bool                 `json:"shadow,omitempty"`
	FPS                 *int                  `json:"fps"`
	ShowInTaskbar       *bool                 `json:"showInTaskbar,omitempty"`
	Resizable           *bool                 `json:"resizable,omitempty"`
	Title               string                `json:"title"`
	Icon                string                `json:"icon"`
	DRMDevice           string                `json:"drmDevice,omitempty"`
	Decorations         window.DecorationMode `json:"decorations,omitempty"`
	RenderScale         float64               `json:"renderScale,omitempty"`
	Height              int                   `json:"height"`
	Width               int                   `json:"width"`
	MaxDevicePixelRatio float64               `json:"maxDevicePixelRatio,omitempty"`
	CornerRadius        int                   `json:"cornerRadius,omitempty"`
	TitleBarHeight      float64               `json:"titleBarHeight,omitempty"`
	DRMConnectorID      uint32                `json:"drmConnectorId,omitempty"`
	Transparent         bool                  `json:"transparent,omitempty"`
}

type SizeConfig struct {
	Mode   window.ViewportMode `json:"mode,omitempty"`
	Width  int                 `json:"width"`
	Height int                 `json:"height"`
}

type FileResource struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Stream bool   `json:"stream,omitempty"`
}

type SceneID string

type CoordinateSpace string

const (
	CoordinateSpaceWorld CoordinateSpace = "world"
	CoordinateSpaceUI    CoordinateSpace = "ui"
)

// AnimationComponentSpec attaches one immutable inline clip to a node.
type AnimationComponentSpec struct {
	Clip  AnimationClipSpec `json:"clip,omitzero"`
	Speed float32           `json:"speed,omitempty"`
}

type TextComponentSpec struct {
	Shadow        *TextShadow `json:"shadow,omitempty"`
	Color         string      `json:"color,omitempty"`
	Font          string      `json:"font,omitempty"`
	WrapMode      string      `json:"wrapMode,omitempty"`
	OutlineColor  string      `json:"outlineColor,omitempty"`
	Value         string      `json:"value,omitempty"`
	TextAlignment string      `json:"textAlignment,omitempty"`
	FontSize      float64     `json:"fontSize,omitempty"`
	LineHeight    float32     `json:"lineHeight,omitempty"`
	OutlineWidth  float32     `json:"outlineWidth,omitempty"`
	LetterSpacing float32     `json:"letterSpacing,omitempty"`
	MaxWidth      float32     `json:"maxWidth,omitempty"`
	WrapWidth     float32     `json:"wrapWidth,omitempty"`
}

type Camera3DSpec struct {
	SSAO        *SSAOSpec            `json:"ssao,omitempty"`
	SSR         *SSRSpec             `json:"ssr,omitempty"`
	Environment *EnvironmentSpec     `json:"environment,omitempty"`
	Fog         *FogSpec             `json:"fog,omitempty"`
	ClearColor  string               `json:"clearColor"`
	ToneMapping graphics.ToneMapping `json:"toneMapping,omitempty"`
	Quality     render3d.Quality     `json:"quality,omitempty"`
	Exposure    graphics.Exposure    `json:"exposure"`
	Order       int                  `json:"order"`
	Viewport    CameraViewport3DSpec `json:"viewport"`
	Near        float32              `json:"near"`
	Fov         float32              `json:"fov"`
	FXAA        bool                 `json:"fxaa,omitempty"`
}

type CameraViewport3DSpec struct {
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

func NewCamera3DSpec() Camera3DSpec {
	return Camera3DSpec{
		Exposure:   graphics.NewExposure(),
		Fov:        float32(math.Pi / 4),
		Near:       0.1,
		ClearColor: "#06080aff",
	}
}

type DirectionalLightSpec struct {
	Shadows     *ShadowSpec `json:"shadows,omitempty"`
	Color       string      `json:"color"`
	Illuminance float32     `json:"illuminance"`
}

type EnvironmentSpec struct {
	Path       string  `json:"path"`
	Intensity  float32 `json:"intensity"`
	Rotation   float32 `json:"rotation,omitempty"`
	Exposure   float32 `json:"exposure,omitempty"`
	Background bool    `json:"background"`
}

type ShadowSpec struct {
	Resolution   int     `json:"resolution"`
	Radius       float32 `json:"radius"`
	Depth        float32 `json:"depth"`
	Bias         float32 `json:"bias"`
	NormalBias   float32 `json:"normalBias"`
	Cascades     int     `json:"cascades,omitempty"`
	Distance     float32 `json:"distance,omitempty"`
	SplitLambda  float32 `json:"splitLambda,omitempty"`
	CascadeBlend float32 `json:"cascadeBlend,omitempty"`
}

func (s ShadowSpec) Settings() render3d.ShadowSettings {
	return render3d.ShadowSettings{Enabled: true, Resolution: s.Resolution, Radius: s.Radius, Depth: s.Depth, Bias: s.Bias, NormalBias: s.NormalBias, Cascades: s.Cascades, Distance: s.Distance, SplitLambda: s.SplitLambda, CascadeBlend: s.CascadeBlend}
}

func NewShadowSpec() *ShadowSpec {
	s := render3d.NewShadowSettings()
	return &ShadowSpec{Resolution: s.Resolution, Radius: s.Radius, Depth: s.Depth, Bias: s.Bias, NormalBias: s.NormalBias, Cascades: s.Cascades, Distance: s.Distance, SplitLambda: s.SplitLambda, CascadeBlend: s.CascadeBlend}
}

func NewDirectionalLightSpec() DirectionalLightSpec {
	return DirectionalLightSpec{Color: "#ffffffff", Illuminance: 10000}
}

type AmbientLightSpec struct {
	Color      string  `json:"color"`
	Brightness float32 `json:"brightness"`
}

func NewAmbientLightSpec() AmbientLightSpec {
	return AmbientLightSpec{Color: "#ffffffff", Brightness: 800}
}

type TextShadow struct {
	Color   string  `json:"color"`
	OffsetX float32 `json:"offsetX"`
	OffsetY float32 `json:"offsetY"`
}

type Resources struct {
	videos        optionalResourceStore
	modModels     resourceDisposer
	fontDecoder   FontDecoder
	imageDecoder  ImageDecoder
	spines        optionalResourceStore
	html          optionalResourceStore
	source        iofs.FS
	fonts         *resourceCache[string, fontResource]
	environments  *resourceCache[resource.ContentID, environmentResource]
	atlasMetadata *resourceCache[resource.ContentID, *graphics.AtlasMetadata]
	atlases       *resourceCache[atlasResourceKey, *graphics.Atlas]
	modShaders    *resourceCache[ShaderSources, *modShaderResource]
	modParticles  map[string]*TextureSpec
	modRigs       map[string]*ModelRig
	textures      *resourceCache[textureResourceKey, *graphics.Texture]
	modClips      map[*AnimationComponentSpec]*scene.AnimationClip
	named         map[string]any
	modHTMLBases  map[string]string
	baseDir       string
	namedMu       sync.RWMutex
}

type textureResourceKey struct {
	content resource.ContentID
	options graphics.TextureOptions
}

type atlasResourceKey struct {
	metadata resource.ContentID
	texture  textureResourceKey
}

func retryableResourceError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, resource.ErrPackageNotLoaded) {
		return true
	}
	type retryable interface{ Retryable() bool }
	var retryableError retryable
	if errors.As(err, &retryableError) {
		return retryableError.Retryable()
	}
	type temporary interface{ Temporary() bool }
	var temporaryError temporary
	if errors.As(err, &temporaryError) {
		return temporaryError.Temporary()
	}
	return false
}

func newResources() *Resources {
	return &Resources{
		modShaders:    newResourceCache[ShaderSources, *modShaderResource](0),
		textures:      newResourceCache[textureResourceKey, *graphics.Texture](0),
		environments:  newResourceCache[resource.ContentID, environmentResource](0),
		atlasMetadata: newResourceCache[resource.ContentID, *graphics.AtlasMetadata](0),
		atlases:       newResourceCache[atlasResourceKey, *graphics.Atlas](0),
		fonts:         newResourceCache[string, fontResource](0),
		named:         make(map[string]any),
		fontDecoder:   builtinFontDecoder{},
	}
}

func loadNamedResource[T any](id, kind string, resources *resourceCache[string, T]) (T, error) {
	id = strings.TrimSpace(id)
	value, exists, err := resources.get(id)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("load %s resource %q: %w", kind, id, err)
	}
	if !exists {
		var zero T
		return zero, fmt.Errorf("%s resource %q not found", kind, id)
	}
	return value, nil
}

func (r *Resources) loadSpine(spec SpineSpec) (*spineruntime.Resource, error) {
	skeletonPath, err := ResolveResourcePath(r.baseDir, spec.Skeleton)
	if err != nil {
		return nil, fmt.Errorf("resolve skeleton: %w", err)
	}
	skeletonBlob, err := openProjectBlob(r.source, skeletonPath)
	if err != nil {
		return nil, fmt.Errorf("load skeleton: %w", err)
	}
	defer skeletonBlob.Close()
	skeletonData, err := skeletonBlob.Bytes()
	if err != nil {
		return nil, fmt.Errorf("load skeleton: %w", err)
	}
	var atlasData []byte
	var atlasBlob *resource.Blob
	if !spineruntime.IsPreprocessed(skeletonData) {
		atlasPath, resolveErr := ResolveResourcePath(r.baseDir, spec.Atlas)
		if resolveErr != nil {
			return nil, fmt.Errorf("resolve atlas: %w", resolveErr)
		}
		atlasBlob, err = openProjectBlob(r.source, atlasPath)
		if err != nil {
			return nil, fmt.Errorf("load atlas: %w", err)
		}
		defer atlasBlob.Close()
		atlasData, err = atlasBlob.Bytes()
		if err != nil {
			return nil, fmt.Errorf("load atlas: %w", err)
		}
	}
	texturePath, err := ResolveResourcePath(r.baseDir, spec.Texture)
	if err != nil {
		return nil, fmt.Errorf("resolve texture: %w", err)
	}
	if r.imageDecoder == nil {
		return nil, fmt.Errorf("spine texture %q requires an injected image decoder", spec.Texture)
	}
	return spineruntime.LoadWithTexture(skeletonData, atlasData, graphics.TextureOptions{
		PremultiplyAlpha: true,
		Usage:            graphics.ResourceUsageDefault,
	}, func(options graphics.TextureOptions) (*graphics.Texture, error) {
		texture, _, err := r.textureFromPath(texturePath, options)
		if err != nil {
			return nil, fmt.Errorf("load texture: %w", err)
		}
		return texture, nil
	})
}

func (r *Resources) texture(spec *TextureSpec) (*graphics.Texture, error) {
	if spec == nil {
		return nil, nil
	}
	if err := spec.validate(true); err != nil {
		return nil, err
	}
	switch {
	case spec.Color != "":
		color, err := r.ParseColor(spec.Color, 1)
		if err != nil {
			return nil, err
		}
		return graphics.CreateTextureByColor(color), nil
	case spec.Image != "":
		options := graphics.TextureOptions{Mipmap: spec.Mipmap, Usage: graphics.ResourceUsageGPU}
		imagePath, err := ResolveResourcePath(r.baseDir, spec.Image)
		if err != nil {
			return nil, fmt.Errorf("resolve image %q: %w", spec.Image, err)
		}
		if r.imageDecoder == nil {
			return nil, fmt.Errorf("image resource %q requires an injected image decoder", spec.Image)
		}
		texture, _, err := r.textureFromPath(imagePath, options)
		if err != nil {
			return nil, fmt.Errorf("load image %q: %w", spec.Image, err)
		}
		return texture, nil
	default:
		atlas, err := r.AtlasWithOptions(spec.Atlas, graphics.TextureOptions{Mipmap: spec.Mipmap, Usage: graphics.ResourceUsageGPU})
		if err != nil {
			return nil, err
		}
		texture := atlas.SubTexture(spec.Frame)
		if texture == nil {
			return nil, fmt.Errorf("atlas frame %q not found in %q", spec.Frame, spec.Atlas)
		}
		return texture, nil
	}
}

func (r *Resources) textureFromPath(path string, options graphics.TextureOptions) (*graphics.Texture, textureResourceKey, error) {
	if r == nil || r.imageDecoder == nil {
		return nil, textureResourceKey{}, fmt.Errorf("image decoder is not configured")
	}
	blob, err := openProjectBlob(r.source, path)
	if err != nil {
		return nil, textureResourceKey{}, err
	}
	defer blob.Close()
	key := textureResourceKey{content: blob.ContentID(), options: options}
	texture, err := r.textures.load(key, func() (*graphics.Texture, error) {
		data, err := blob.Bytes()
		if err != nil {
			return nil, err
		}
		return r.imageDecoder.DecodeImage(data, path, options)
	}, (*graphics.Texture).Dispose)
	return texture, key, err
}

func (r *Resources) ParseColor(value string, alpha float32) (graphics.ColorRGBA, error) {
	return parseColorValue(value, alpha)
}

func (r *Resources) Font(id string) (*onixtext.Font, error) {
	value, err := loadNamedResource(id, "font", r.fonts)
	return value.font, err
}

func (r *Resources) Video(id string) (*Video, error) {
	if r == nil || r.videos == nil {
		return nil, fmt.Errorf("video resources are not configured")
	}
	videos, ok := r.videos.(*resourceCache[string, *Video])
	if !ok {
		return nil, fmt.Errorf("video resources are not configured")
	}
	return loadNamedResource(id, "video", videos)
}

// HTML returns the source of a named HTML resource, loaded lazily on first use.
func (r *Resources) HTML(id string) (string, error) {
	if r == nil || r.html == nil {
		return "", fmt.Errorf("html resources are not configured")
	}
	html, ok := r.html.(*resourceCache[string, string])
	if !ok {
		return "", fmt.Errorf("html resources are not configured")
	}
	return loadNamedResource(id, "html", html)
}

func (r *Resources) Atlas(path string) (*graphics.Atlas, error) {
	return r.AtlasWithOptions(path, graphics.TextureOptions{Usage: graphics.ResourceUsageGPU})
}

func (r *Resources) AtlasWithOptions(path string, options graphics.TextureOptions) (*graphics.Atlas, error) {
	switch strings.ToLower(pathpkg.Ext(path)) {
	case ".atlas", ".json":
	default:
		return nil, fmt.Errorf("atlas path %q must include the .atlas or .json extension", path)
	}
	metaPath, err := ResolveResourcePath(r.baseDir, path)
	if err != nil {
		return nil, fmt.Errorf("resolve atlas metadata %q: %w", path, err)
	}
	options.Usage = graphics.ResourceUsageGPU
	metaBlob, err := openProjectBlob(r.source, metaPath)
	if err != nil {
		return nil, fmt.Errorf("load atlas metadata %q: %w", path, err)
	}
	defer metaBlob.Close()
	metadata, err := r.atlasMetadata.load(metaBlob.ContentID(), func() (*graphics.AtlasMetadata, error) {
		data, err := metaBlob.Bytes()
		if err != nil {
			return nil, err
		}
		return graphics.ParseAtlas(data)
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("decode atlas metadata %q: %w", path, err)
	}
	if strings.TrimSpace(metadata.Meta.Image) == "" {
		return nil, fmt.Errorf("atlas metadata %q requires meta.image", path)
	}
	imagePath, err := ResolveResourcePath(pathpkg.Dir(metaPath), metadata.Meta.Image)
	if err != nil {
		return nil, fmt.Errorf("resolve atlas image for %q: %w", path, err)
	}
	if r.imageDecoder == nil {
		return nil, fmt.Errorf("atlas image %q requires an injected image decoder", metadata.Meta.Image)
	}
	texture, textureKey, err := r.textureFromPath(imagePath, options)
	if err != nil {
		return nil, fmt.Errorf("load atlas image for %q: %w", path, err)
	}
	key := atlasResourceKey{metadata: metaBlob.ContentID(), texture: textureKey}
	atlasResource, err := r.atlases.load(key, func() (*graphics.Atlas, error) {
		return graphics.NewAtlas(texture, metadata)
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("decode atlas %q: %w", path, err)
	}
	return atlasResource, nil
}

func (r *Resources) loadFont(path, displayPath string) (fontResource, error) {
	blob, err := openProjectBlob(r.source, path)
	if err != nil {
		return fontResource{}, fmt.Errorf("read %s: %w", displayPath, err)
	}
	data, err := blob.Bytes()
	if err != nil {
		_ = blob.Close()
		return fontResource{}, fmt.Errorf("read %s: %w", displayPath, err)
	}
	font, err := r.decodeFont(data, path)
	if err != nil {
		_ = blob.Close()
		return fontResource{}, err
	}
	_ = blob.ReleaseResidentPages()
	return fontResource{font: font, source: blob}, nil
}

func (r *Resources) Statistics() ResourceStatistics {
	if r == nil {
		return ResourceStatistics{}
	}
	statistics := ResourceStatistics{}
	addResourceStatistics(&statistics, r.textures)
	addResourceStatistics(&statistics, r.environments)
	addResourceStatistics(&statistics, r.atlasMetadata)
	addResourceStatistics(&statistics, r.atlases)
	addResourceStatistics(&statistics, r.fonts)
	addResourceStatistics(&statistics, r.videos)
	addResourceStatistics(&statistics, r.html)
	addResourceStatistics(&statistics, r.spines)
	if r.modShaders != nil {
		addResourceStatistics(&statistics, r.modShaders)
	}
	r.namedMu.RLock()
	for _, table := range r.named {
		if provider, ok := table.(resourceStatisticsProvider); ok {
			addResourceStatistics(&statistics, provider)
		}
	}
	r.namedMu.RUnlock()
	return statistics
}

func (r *Resources) Dispose() error {
	if r == nil {
		return nil
	}
	errList := make([]error, 0)
	if r.modShaders != nil {
		disposeResource("element shader", r.modShaders, &errList)
	}
	if r.modModels != nil {
		disposeResource("module model", r.modModels, &errList)
	}
	clear(r.modClips)
	clear(r.modRigs)
	clear(r.modHTMLBases)
	r.namedMu.Lock()
	for kind, table := range r.named {
		if disposer, ok := table.(namedResourceDisposer); ok {
			if err := disposer.disposeResources(); err != nil {
				errList = append(errList, fmt.Errorf("dispose %s resources: %w", kind, err))
			}
		}
		delete(r.named, kind)
	}
	r.namedMu.Unlock()
	disposeResource("font", r.fonts, &errList)
	disposeResource("video", r.videos, &errList)
	disposeResource("html", r.html, &errList)
	disposeResource("Spine", r.spines, &errList)
	disposeResource("atlas", r.atlases, &errList)
	disposeResource("atlas metadata", r.atlasMetadata, &errList)
	disposeResource("texture", r.textures, &errList)
	disposeResource("environment", r.environments, &errList)
	return errors.Join(errList...)
}

func countTrue(values ...bool) int {
	count := 0
	for _, value := range values {
		if value {
			count++
		}
	}
	return count
}

func readJSON[T any](source iofs.FS, path string) (T, error) {
	var target T
	data, err := readProjectFile(source, path)
	if err != nil {
		return target, err
	}
	if typedbin.IsEncoded(data) {
		target, err = typedbin.Unmarshal[T](data)
		if err != nil {
			return target, fmt.Errorf("decode preprocessed %s: %w", pathpkg.Base(path), err)
		}
		return target, nil
	}
	return decodeJSON[T](data, path)
}

func parseColorValue(value string, alpha float32) (graphics.ColorRGBA, error) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "rgb(") || strings.HasPrefix(value, "rgba(") {
		clr, err := parseFunctionalColor(value)
		if err != nil {
			return graphics.ColorRGBA{}, fmt.Errorf("unsupported color %q", value)
		}
		clr.A *= alpha
		return clr, nil
	}
	if !strings.HasPrefix(value, "#") {
		return graphics.ColorRGBA{}, fmt.Errorf("unsupported color %q", value)
	}
	s := strings.TrimPrefix(value, "#")
	if !isHexColor(s) {
		return graphics.ColorRGBA{}, fmt.Errorf("unsupported color %q", value)
	}
	switch len(s) {
	case 3:
		s = strings.Repeat(string(s[0]), 2) + strings.Repeat(string(s[1]), 2) + strings.Repeat(string(s[2]), 2) + "ff"
	case 4:
		s = strings.Repeat(string(s[0]), 2) + strings.Repeat(string(s[1]), 2) + strings.Repeat(string(s[2]), 2) + strings.Repeat(string(s[3]), 2)
	case 6:
		s += "ff"
	case 8:
	default:
		return graphics.ColorRGBA{}, fmt.Errorf("unsupported color %q", value)
	}

	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return graphics.ColorRGBA{}, err
	}

	r := uint8(n >> 24)
	g := uint8((n >> 16) & 0xff)
	b := uint8((n >> 8) & 0xff)
	a := uint8(n & 0xff)

	clr := graphics.ColorFromRGBA(r, g, b, a)
	clr.A *= alpha
	return clr, nil
}

func parseFunctionalColor(value string) (graphics.ColorRGBA, error) {
	open := strings.IndexByte(value, '(')
	if open < 0 || !strings.HasSuffix(value, ")") {
		return graphics.ColorRGBA{}, fmt.Errorf("invalid functional color")
	}
	name := strings.TrimSpace(value[:open])
	parts := strings.Split(value[open+1:len(value)-1], ",")
	want := 3
	if name == "rgba" {
		want = 4
	} else if name != "rgb" {
		return graphics.ColorRGBA{}, fmt.Errorf("invalid functional color name")
	}
	if len(parts) != want {
		return graphics.ColorRGBA{}, fmt.Errorf("invalid functional color fields")
	}
	channels := [4]float64{0, 0, 0, 1}
	for index, part := range parts {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return graphics.ColorRGBA{}, err
		}
		maximum := float64(255)
		if index == 3 {
			maximum = 1
		}
		if parsed < 0 || parsed > maximum {
			return graphics.ColorRGBA{}, fmt.Errorf("functional color channel out of range")
		}
		channels[index] = parsed
	}
	return graphics.ColorRGBA{
		R: float32(channels[0] / 255), G: float32(channels[1] / 255),
		B: float32(channels[2] / 255), A: float32(channels[3]),
	}, nil
}

func isHexColor(value string) bool {
	switch len(value) {
	case 3, 4, 6, 8:
	default:
		return false
	}
	for _, ch := range value {
		switch {
		case ch >= '0' && ch <= '9':
		case ch >= 'a' && ch <= 'f':
		case ch >= 'A' && ch <= 'F':
		default:
			return false
		}
	}
	return true
}
