package editor

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strings"

	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/project/compiler"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/resource"
	htmlui "github.com/onix-engine/onix/ui/html"
)

type moduleAssetCollector struct {
	moduleRoots
	files  map[string]resourceInput
	owners map[string]string
	kinds  map[string]project.ResourceID
	queue  []string
}

// collectModuleAssets collects declared resources and dependencies, once per
// used definition across all registered scenes. No layout is imposed on modules.
func (build *moduleBuild) collectModuleAssets(mode BuildMode) (map[string]resourceInput, error) {
	roots, inputs, config := build.moduleRoots, build.inputs, build.config
	directory := roots.directory
	c := moduleAssetCollector{moduleRoots: roots, files: make(map[string]resourceInput), owners: make(map[string]string), kinds: make(map[string]project.ResourceID)}
	if icon := inputs.Spec.Window.Icon; icon != "" {
		if !fs.ValidPath(icon) {
			return nil, fmt.Errorf("invalid window icon %q", icon)
		}
		name := path.Join("resources", icon)
		absolute := filepath.Join(directory, filepath.FromSlash(name))
		real, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			return nil, err
		}
		relative, err := filepath.Rel(roots.directory, real)
		if err != nil || !pathWithinRoot(relative) {
			return nil, fmt.Errorf("window icon escapes project")
		}
		info, err := os.Stat(real)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			return nil, fmt.Errorf("window icon must be a file")
		}
		c.files[name] = resourceInput{source: absolute}
		inputs.IncludeAssetExtension(strings.ToLower(path.Ext(name)))
	}
	build.omitted = buildOmissions{dynamicPackages: config.DynamicPackages}
	var omissions *buildOmissions
	var omitted *htmlFeatures
	if mode == BuildModeRelease {
		omissions = &build.omitted
		omissions.namedResources = project.AllNamedResources &^ inputs.NamedResources
		omissions.omitMarkdownHighlighting = config.OmitMarkdownHighlighting
		omitted = &omissions.html
		if scene := config.StaticScene; scene != nil {
			omissions.omitUltraHDR = !scene.UltraHDR && !config.DynamicPackages && !inputs.UltraHDR
			omissions.omitPNGGlyphs = scene.OmitPNGGlyphs && !config.DynamicPackages
			omissions.omitCFFGlyphs = scene.OmitUnusedCFFGlyphs && !config.DynamicPackages
			omissions.renderOutputs = !scene.RenderOutputs && !inputs.RenderOutputs
			omissions.paintLists = !scene.PaintLists && !inputs.PaintLists
			omissions.defaultSpriteLayers = scene.OmitUnusedSpriteLayers
			const effects = project.ModContentParticles | project.ModContentTilemaps | project.ModContentRigby2D
			omissions.omitEffectSnapshots = scene.OmitUnusedEffectSnapshots && !config.DynamicPackages && inputs.Content&effects == 0
		}
	}
	for i, m := range inputs.Mods {
		if !inputs.UsedMods[i] {
			continue
		}
		owner := string(m.ID)
		for _, r := range m.Resources {
			name := path.Join(owner, r.Path)
			if c.kinds[name] != "atlas" {
				c.kinds[name] = r.Kind
			}
			if err := c.add(owner, name); err != nil {
				return nil, fmt.Errorf("%s/mod.json resources.%s: %w", owner, r.Name, err)
			}
			if config.PrecompileHTML && r.Kind == "html" {
				input := c.files[name]
				input.compileHTML = true
				c.files[name] = input
			}
		}
		texture := func(t *project.TextureSpec) error {
			if t == nil {
				return nil
			}
			if t.Atlas != "" {
				c.kinds[path.Join(owner, t.Atlas)] = "atlas"
			}
			for _, p := range []string{t.Image, t.Atlas} {
				if p != "" {
					if err := c.add(owner, path.Join(owner, p)); err != nil {
						return err
					}
				}
			}
			return nil
		}
		content := func(components project.ModComponents) error {
			if shader := components.Shader; shader != nil {
				for _, p := range shader.SourcePaths() {
					if p != "" {
						if err := c.add(owner, path.Join(owner, p)); err != nil {
							return err
						}
					}
				}
			}
			if m := components.Model; m != nil {
				for _, p := range []string{m.Path, m.AnimationPath, m.CollisionPath} {
					if p != "" {
						if err := c.add(owner, path.Join(owner, p)); err != nil {
							return err
						}
					}
				}
			}
			if s := components.Rigby2D; s != nil {
				c.kinds[path.Join(owner, s.Source.Skeleton)] = "rigby2d"
				c.kinds[path.Join(owner, s.Source.Atlas)] = "rigby2d"
				for _, p := range []string{s.Source.Skeleton, s.Source.Atlas, s.Source.Texture} {
					if err := c.add(owner, path.Join(owner, p)); err != nil {
						return err
					}
				}
			}
			if components.Sprite != nil {
				if err := texture(components.Sprite.Texture); err != nil {
					return err
				}
			}
			if err := texture(components.Particle); err != nil {
				return err
			}
			if t := components.Tilemap; t != nil && t.Tileset != "" {
				if err := c.add(owner, path.Join(owner, t.Tileset)); err != nil {
					return err
				}
			}
			if camera := components.Camera; camera != nil && camera.Environment != nil && camera.Environment.Path != "" {
				name := path.Join(owner, camera.Environment.Path)
				if err := c.add(owner, name); err != nil {
					return err
				}
				input := c.files[name]
				input.preserveTexture = true
				c.files[name] = input
			}
			if a := components.Animation; a != nil {
				for _, track := range a.Clip.TextureTracks {
					for _, key := range track.Keyframes {
						if err := texture(&key.Value); err != nil {
							return err
						}
					}
				}
			}
			return nil
		}
		if err := content(m.Components); err != nil {
			return nil, err
		}
		for _, element := range m.Elements {
			if err := content(element.Components); err != nil {
				return nil, err
			}
		}
	}
	// Extra dynamic resources must be declared by a project keep/include pattern.
	// They still belong to one module and cannot reach a sibling or engine tree.
	var patterns []string
	patterns = append(patterns, config.Keep...)
	for _, r := range config.Packages {
		patterns = append(patterns, r.Include...)
	}
	if len(patterns) > 0 {
		compiled := make([]compiledPackagePattern, len(patterns))
		matched := make([]bool, len(patterns))
		for i, p := range patterns {
			if !filepath.IsLocal(filepath.FromSlash(p)) {
				return nil, fmt.Errorf("resource pattern %q escapes project", p)
			}
			compiled[i] = strings.Split(path.Clean(p), "/")
		}
		err := filepath.WalkDir(directory, func(name string, e fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(directory, name)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if e.IsDir() {
				if e.Name() == "dist" || strings.HasPrefix(e.Name(), ".") && rel != "." {
					return filepath.SkipDir
				}
				return nil
			}
			if e.Name() == "mod.json" || e.Name() == "go.mod" || e.Name() == "go.sum" || ignoredResourceFile(e) {
				return nil
			}
			parts := strings.Split(rel, "/")
			for i, p := range compiled {
				if !matchPackagePattern(p, parts) {
					continue
				}
				matched[i] = true
				owner := c.owner(rel)
				if owner == "" {
					return fmt.Errorf("%s: dynamic resources must belong to a module", rel)
				}
				if err := c.add(owner, rel); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		for i, ok := range matched {
			if !ok {
				return nil, fmt.Errorf("resource pattern %q matched no module assets", patterns[i])
			}
		}
	}
	if omitted != nil && config.StaticHTML && !config.DynamicPackages {
		*omitted = allHTMLFeatures
		if config.OmitUnusedCSSParser && config.PrecompileHTML && inputs.UsesHTML {
			*omitted |= htmlRuntimeCSS
		}
		if inputs.NativeControls {
			*omitted &^= htmlTextEditing
		}
	}
	for i := 0; i < len(c.queue); i++ {
		name := c.queue[i]
		// Rigby2D export metadata and atlas region names are not file references;
		// runtime dependencies are its explicitly declared atlas and texture.
		extension := strings.ToLower(path.Ext(name))
		if omissions != nil && omissions.omitCFFGlyphs && (c.kinds[name] == "font" || extension == ".ttf" || extension == ".otf" || extension == ".ttc" || extension == ".otc" || extension == ".woff2") {
			omissions.omitCFFGlyphs = hasTrueTypeOutlines(c.files[name].source)
		}
		document := c.kinds[name] == "html" || extension == ".html" || extension == ".htm"
		inputs.IncludeAssetExtension(extension)
		inspect := omitted != nil && *omitted != 0 && (document || extension == ".css")
		references := c.kinds[name] != "data" && c.kinds[name] != "rigby2d" && (scannableResource(name) || document || extension == ".css")
		if !inspect && !references {
			continue
		}
		data, err := c.files[name].bytes()
		if err != nil {
			return nil, err
		}
		if inspect {
			if document {
				if !c.files[name].compileHTML {
					*omitted &^= htmlRuntimeCSS
				}
				omitted.inspectDocument(string(data))
			} else {
				*omitted &^= htmlRuntimeCSS
				omitted.inspectCSS(string(data))
			}
		}
		if !references {
			continue
		}
		visitor := func(reference string) error {
			if !looksLikeResourceReference(reference) || strings.HasPrefix(reference, "data:") {
				return nil
			}
			u, err := url.Parse(reference)
			if err != nil {
				return fmt.Errorf("%s: invalid resource reference %q", name, reference)
			}
			if u.IsAbs() || u.Host != "" {
				return nil
			}
			p := u.Path
			if strings.HasPrefix(p, "/") || strings.ContainsAny(p, `\:`) {
				return fmt.Errorf("%s: resource reference %q escapes module %q", name, reference, c.owners[name])
			}
			resolved := path.Clean(path.Join(path.Dir(name), p))
			if !fs.ValidPath(resolved) || c.owner(resolved) != c.owners[name] {
				return fmt.Errorf("%s: resource reference %q escapes module %q", name, reference, c.owners[name])
			}
			err = c.add(c.owners[name], resolved)
			if os.IsNotExist(err) {
				return fmt.Errorf("%s: missing resource dependency %q", name, reference)
			}
			return err
		}
		switch {
		case c.kinds[name] == "atlas":
			input := c.files[name]
			input.compileAtlas = true
			c.files[name] = input
			var atlas struct{ Meta struct{ Image string } }
			if err = json.Unmarshal(data, &atlas); err == nil {
				err = visitor(atlas.Meta.Image)
			}
		case extension == ".gltf":
			err = visitGLTFReferences(data, visitor)
		case extension == ".glb":
			if document, ok := glbJSON(data); ok {
				err = visitGLTFReferences(document, visitor)
			}
		case extension == ".json":
			err = visitJSONStrings(data, visitor)
		case extension == ".atlas":
			if len(data) > 0 && strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
				err = visitJSONStrings(data, visitor)
			} else {
				for _, line := range strings.Split(string(data), "\n") {
					line = strings.TrimSpace(line)
					if looksLikeResourceReference(line) && !strings.ContainsAny(line, "\t :") {
						if err = visitor(line); err != nil {
							break
						}
					}
				}
			}
		case document || extension == ".css":
			for _, match := range moduleHTMLAssetReference.FindAllSubmatch(data, -1) {
				value := match[1]
				if len(value) == 0 {
					value = match[2]
				}
				if err = visitor(string(value)); err != nil {
					break
				}
			}
		default:
			err = visitTextReferences(data, visitor)
		}
		if err != nil {
			return nil, err
		}
	}
	// Fitted HTML images and authored control selections use sprite layers.
	if omissions != nil && (inputs.NativeControls || inputs.UsesHTML && omissions.html&htmlImageSize == 0) {
		omissions.defaultSpriteLayers = false
	}
	// HTML also enables ModContentLayout for Go-created controls. Only native
	// controls and authored layouts require the engine's Layout/Widget pass.
	if scene := config.StaticScene; omissions != nil && scene != nil && !config.DynamicPackages &&
		!inputs.NativeControls && !slices.Contains(inputs.Systems, project.FeatureWebView) {
		omissions.omitUILayout = scene.OmitUnusedUILayout
		// Select popups and editing can scroll without an overflow declaration.
		const scrollUsers = htmlOverflow | htmlSelect | htmlTextEditing
		omissions.omitUIScroll = scene.OmitUnusedUIScroll && (!inputs.UsesHTML || omissions.html&scrollUsers == scrollUsers)
	}
	// Read-only HTML runs already carry glyph positions. Controls that edit
	// their own text and authored Text2D components need independent layout.
	if scene := config.StaticScene; omissions != nil && scene != nil && scene.OmitUnusedTextLayout {
		const controls = htmlTextEditing | htmlSelect | htmlForms
		omissions.omitTextLayout = inputs.UsesHTML && !inputs.NativeControls && inputs.Content&project.ModContentText == 0 &&
			omissions.html&controls == controls && !scene.RenderOutputs
	}
	if omitted != nil && config.PrecompileHTML {
		*omitted |= htmlSourceParser
		omissions.omitHTMLSource = config.OmitHTMLSource
	}
	return c.files, nil
}

// Only a standalone SFNT with a glyf table proves that the CFF decoders
// are unnecessary. Keep both for collections, wrappers and unknown formats.
func hasTrueTypeOutlines(name string) bool {
	file, err := os.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	var header [1024]byte
	n, _ := file.Read(header[:])
	if n < 12 || string(header[:4]) != "\x00\x01\x00\x00" && string(header[:4]) != "true" {
		return false
	}
	end := 12 + 16*int(binary.BigEndian.Uint16(header[4:6]))
	if end > n {
		return false
	}
	glyf := false
	for i := 12; i < end; i += 16 {
		switch string(header[i : i+4]) {
		case "CFF ", "CFF2":
			return false
		case "glyf":
			glyf = true
		}
	}
	return glyf
}

// The owner index includes unused definitions so draft modules remain private.
// Real paths are cached only for this build. Resolve each individual file.
type moduleRoots struct {
	modules   map[string]string
	directory string
}

func newModuleRoots(directory string, compiled *project.CompiledProject) moduleRoots {
	roots := moduleRoots{directory: directory, modules: make(map[string]string, len(compiled.Mods))}
	for i := range compiled.Mods {
		roots.modules[string(compiled.Mods[i].ID)] = ""
	}
	return roots
}

func (roots moduleRoots) owner(name string) string {
	for name != "." {
		if _, ok := roots.modules[name]; ok {
			return name
		}
		parent := path.Dir(name)
		if parent == name {
			break
		}
		name = parent
	}
	return ""
}
func (c *moduleAssetCollector) add(owner, name string) error {
	if !fs.ValidPath(name) || c.owner(name) != owner {
		return fmt.Errorf("%s must stay within module %q", name, owner)
	}
	if _, ok := c.files[name]; ok {
		return nil
	}
	absolute := filepath.Join(c.directory, filepath.FromSlash(name))
	real, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return err
	}
	realOwner := c.modules[owner]
	if realOwner == "" {
		realOwner, err = filepath.EvalSymlinks(filepath.Join(c.directory, filepath.FromSlash(owner)))
		if err != nil {
			return err
		}
		c.modules[owner] = realOwner
	}
	projectRelative, err := filepath.Rel(c.directory, real)
	if err != nil || !filepath.IsLocal(projectRelative) || c.owner(filepath.ToSlash(projectRelative)) != owner {
		return fmt.Errorf("%s: symlink escapes module %q", name, owner)
	}
	rel, err := filepath.Rel(realOwner, real)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("%s: symlink escapes module %q", name, owner)
	}
	if info, err := os.Stat(real); err != nil {
		return err
	} else if info.IsDir() {
		return fmt.Errorf("%s: resource must be a file", name)
	}
	c.files[name] = resourceInput{source: absolute}
	c.owners[name] = owner
	c.queue = append(c.queue, name)
	return nil
}

func partitionModuleAssets(files map[string]resourceInput, config resourcePackageConfig) (map[string]map[string]resourceInput, map[string]resourcePackageRule, error) {
	rules := make(map[string]resourcePackageRule, len(config.Packages))
	compiled := make([]compiledPackageRule, 0, len(config.Packages))
	for _, r := range config.Packages {
		x := compiledPackageRule{resourcePackageRule: r}
		rules[r.Name] = r
		for _, p := range r.Include {
			x.include = append(x.include, strings.Split(path.Clean(p), "/"))
		}
		for _, p := range r.Exclude {
			x.exclude = append(x.exclude, strings.Split(path.Clean(p), "/"))
		}
		compiled = append(compiled, x)
	}
	groups := map[string]map[string]resourceInput{resource.BasePackage: {}}
	for name, input := range files {
		if input.compileHTML {
			if _, exists := files[name+htmlui.CompiledDocumentSuffix]; exists {
				return nil, nil, fmt.Errorf("compiled HTML path already in use: %s%s", name, htmlui.CompiledDocumentSuffix)
			}
		}
		owner := resource.BasePackage
		if name != project.CompiledProjectFile {
			parts := strings.Split(name, "/")
			for _, r := range compiled {
				if matchesAny(r.include, parts) && !matchesAny(r.exclude, parts) {
					if owner != resource.BasePackage {
						return nil, nil, fmt.Errorf("resource %q matches multiple packages", name)
					}
					owner = r.Name
				}
			}
		}
		if groups[owner] == nil {
			groups[owner] = make(map[string]resourceInput)
		}
		groups[owner][name] = input
	}
	for _, r := range config.Packages {
		if len(groups[r.Name]) == 0 {
			return nil, nil, fmt.Errorf("resource package %q matched no published assets", r.Name)
		}
	}
	return groups, rules, nil
}

// Each invocation owns its build inputs and asset map. Packaging consumes
// the map and may replace authored shaders with target-specific compiled stages.
type moduleBuild struct {
	inputs *compiler.BuildInputs
	files  map[string]resourceInput
	moduleRoots
	config  resourcePackageConfig
	omitted buildOmissions
}

func collectModuleBuild(directory string, mode BuildMode) (*moduleBuild, error) {
	directory, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return nil, err
	}
	inputs, err := compiler.CompileBuildInputs(os.DirFS(directory), ".")
	if err != nil {
		return nil, err
	}
	config, err := loadResourcePackageConfig(directory)
	if err != nil {
		return nil, err
	}
	if err := validateResourcePackageConfig(config); err != nil {
		return nil, err
	}
	build := &moduleBuild{moduleRoots: newModuleRoots(directory, inputs.CompiledProject), inputs: inputs, config: config}
	if mode != BuildModeRelease {
		build.config.PrecompileHTML = false
		build.config.OmitHTMLSource = false
	}
	build.files, err = build.collectModuleAssets(mode)
	if err != nil {
		return nil, err
	}
	return build, nil
}

func (build *moduleBuild) remotePackageDir(platform BuildPlatform, mode BuildMode) string {
	return filepath.Join(build.directory, buildOutputDirName, "remote", string(platform)+"-"+string(mode))
}

func (build *moduleBuild) writePackages(output string, options resourcePackageOptions) (resource.Catalog, []byte, error) {
	defer debug.FreeOSMemory()
	catalog, data, err := build.packResources(output, options)
	if err != nil {
		return resource.Catalog{}, nil, err
	}
	remoteDir := build.remotePackageDir(options.Platform, options.Mode)
	if err := publishRemotePackages(output, remoteDir, catalog); err != nil {
		return resource.Catalog{}, nil, err
	}
	return catalog, data, nil
}

func (build *moduleBuild) packResources(output string, options resourcePackageOptions) (resource.Catalog, []byte, error) {
	directory, inputs, files, config := build.directory, build.inputs.PackageInputs(), build.files, build.config
	build.files = nil
	if options.omitted == nil {
		options.omitted = &build.omitted
	} else {
		*options.omitted = build.omitted
	}
	data, err := project.MarshalCompiledProject(inputs.CompiledProject)
	if err != nil {
		return resource.Catalog{}, nil, err
	}
	files[project.CompiledProjectFile] = memoryResourceInput(data)
	digests := loadResourceDigestCache(directory)
	fingerprint, err := fingerprintResourceBuild(files, config, options, digests)
	digests.save()
	if err != nil {
		return resource.Catalog{}, nil, err
	}
	if catalog, bytes, ok := restoreCachedResourceBuild(directory, output, fingerprint, options); ok {
		return catalog, bytes, nil
	}
	groups, rules, err := partitionModuleAssets(files, config)
	if err != nil {
		return resource.Catalog{}, nil, err
	}
	clear(files)
	if err := os.MkdirAll(output, 0o755); err != nil {
		return resource.Catalog{}, nil, err
	}
	temporary, err := os.MkdirTemp(output, ".onix-module-preprocess-")
	if err != nil {
		return resource.Catalog{}, nil, err
	}
	defer os.RemoveAll(temporary)
	context := resourcePreprocessContext{ProjectDir: directory, TempDir: temporary, Options: options, Config: config}
	target := textureTargetForBuildPlatform(options.Platform)
	icon := path.Join("resources", inputs.Spec.Window.Icon)
	if inputs.Spec.Engine.TextureCompression && target != TextureTargetSource && !target.Encodable() {
		return resource.Catalog{}, nil, fmt.Errorf("texture compression %s is unavailable for %s", target, options.Platform)
	}
	reportBuildActivity(options.Progress, "Compiling module resources...", .2)
	if err := preprocessModuleContent(context, inputs, groups); err != nil {
		return resource.Catalog{}, nil, err
	}
	if inputs.Spec.Engine.TextureCompression && target.Encodable() {
		for _, group := range groups {
			for name, input := range group {
				if input.preserveTexture || name == icon || textureCompressionExcluded(inputs.Spec.Engine.TextureCompressionExcludes, name) || !compressibleTextureSource(name) {
					continue
				}
				if options.Progress != nil {
					reportBuildActivity(options.Progress, "Compressing texture "+name, .5)
				}
				data, err := input.bytes()
				if err != nil {
					return resource.Catalog{}, nil, err
				}
				// These vectors are colored at runtime. Rasterizing them here
				// freezes currentColor to SVG's default black before a theme exists.
				if strings.EqualFold(path.Ext(name), ".svg") && bytes.Contains(bytes.ToLower(data), []byte("currentcolor")) {
					continue
				}
				packed, err := packTextureSource(data, name, target, false)
				if err != nil {
					return resource.Catalog{}, nil, err
				}
				if packed != nil {
					group[name], err = context.store(name, packed)
					if err != nil {
						return resource.Catalog{}, nil, err
					}
				}
			}
		}
	}
	if err := preprocessPackageAssets(context, groups); err != nil {
		return resource.Catalog{}, nil, err
	}
	infos := make([]resource.PackageInfo, 0, len(groups))
	report := newResourceBuildReport(fingerprint, options, len(groups))
	packages := make([]string, 0, len(groups))
	var total, completed int
	for name, group := range groups {
		packages = append(packages, name)
		total += 2 * len(group)
	}
	sort.Strings(packages)
	for packageIndex, name := range packages {
		file := name + resource.Extension
		if options.Progress != nil {
			options.Progress(BuildProgress{Message: fmt.Sprintf("Packing module package %s (%d/%d)", name, packageIndex+1, len(groups)), Value: .6 + .35*float32(completed)/float32(max(1, total))})
		}
		var progress func(resource.PackProgress)
		if options.Progress != nil {
			progress = func(p resource.PackProgress) {
				verb := "Checking"
				if p.Writing {
					verb = "Packing"
				}
				options.Progress(BuildProgress{Message: fmt.Sprintf("%s %s / %s (%d/%d)", verb, name, p.Path, p.Completed, p.Total), Value: .6 + .35*float32(completed+p.Completed)/float32(max(1, total)), Indeterminate: p.Active})
			}
		}
		written, err := writeResourcePackageWithProgress(filepath.Join(output, file), groups[name], progress)
		if err != nil {
			return resource.Catalog{}, nil, err
		}
		completed += 2 * len(groups[name])
		if options.Progress != nil {
			options.Progress(BuildProgress{Message: fmt.Sprintf("Packed module package %s (%d/%d, %d resources)", name, packageIndex+1, len(groups), written.stats.Files), Value: .6 + .35*float32(completed)/float32(max(1, total))})
		}
		clear(groups[name])
		rule := rules[name]
		info := resource.PackageInfo{
			Name: name, File: file, URL: rule.URL, SHA256: written.digest, Size: written.size, Assets: written.assets,
			Required: name == resource.BasePackage || rule.Required,
		}
		if name != resource.BasePackage {
			info.Dependencies = append([]string{resource.BasePackage}, rule.Dependencies...)
			sort.Strings(info.Dependencies)
			info.Dependencies = slices.Compact(info.Dependencies)
		}
		infos = append(infos, info)
		report.addPackage(name, file, written.stats)
	}
	catalog := resource.Catalog{Version: resource.CatalogVersion, Packages: infos}
	bytes, err := resource.MarshalCatalog(catalog)
	if err != nil {
		return resource.Catalog{}, nil, err
	}
	if err := writeAtomic(filepath.Join(output, resource.CatalogFile), bytes); err != nil {
		return resource.Catalog{}, nil, err
	}
	if err := removeStalePackages(output, catalog); err != nil {
		return resource.Catalog{}, nil, err
	}
	report.sortPackages()
	reportBuildActivity(options.Progress, "Saving resource build cache...", .98)
	storeCachedResourceBuild(directory, output, catalog, bytes, report, options.omitted.html&htmlRuntimeCSS != 0)
	if options.Progress != nil {
		options.Progress(BuildProgress{Message: "Resource packages ready", Value: 1})
	}
	return catalog, bytes, nil
}

var moduleHTMLAssetReference = regexp.MustCompile(`(?i)(?:src|href|poster)\s*=\s*["']([^"']+)["']|url\(\s*["']?([^"')\s]+)["']?\s*\)`)

func preprocessModuleContent(context resourcePreprocessContext, inputs *project.PackageInputs, groups map[string]map[string]resourceInput) error {
	compiler := context.Options.ShaderCompiler
	if compiler == nil {
		compiler = NagaShaderCompiler{}
	}
	backend, err := render.ResolveBackend(string(context.Options.Platform), context.Options.Backend)
	if err != nil && context.Options.Platform != "" {
		return err
	}
	options := project.PreprocessOptions{ShaderTarget: project.ShaderTargetForBackend(backend), ShaderCompiler: compiler}
	if context.Options.Progress != nil {
		options.Progress = func(module, asset string, completed, total int) {
			context.Options.Progress(BuildProgress{Message: fmt.Sprintf("Compiling module %s / %s (%d/%d)", module, asset, completed, total), Value: .2 + .3*float32(completed)/float32(max(1, total)), Indeterminate: asset != "ready"})
		}
	}
	target := textureTargetForBuildPlatform(context.Options.Platform)
	if inputs.Spec.Engine.TextureCompression && target.Encodable() {
		options.TextureEncoder = func(data []byte, mime string, opts graphics.TextureOptions) ([]byte, error) {
			return packEmbeddedTextureSource(data, mime, target, opts)
		}
	}
	files, err := project.PreprocessModuleAssets(os.DirFS(context.ProjectDir), inputs, options)
	if err != nil {
		return err
	}
	// Each preprocessor emits generated stages before removing their source,
	// so the owning package is still available when a stage is inserted.
	for _, file := range files {
		input := resourceInput{}
		if !file.Remove {
			input, err = context.store(file.Path, file.Data)
			if err != nil {
				return err
			}
		}
		if updateGroupedResource(groups, file.Path, input, file.Remove) {
			continue
		}
		if file.SourcePath != "" && addGeneratedResource(groups, file.SourcePath, file.Path, input) {
			continue
		}
		return fmt.Errorf("module asset %q was not collected", file.Path)
	}
	if !inputs.HasShaderSources {
		return nil
	}
	data, err := project.MarshalCompiledProject(inputs.CompiledProject)
	if err != nil {
		return err
	}
	groups[resource.BasePackage][project.CompiledProjectFile] = memoryResourceInput(data)
	return nil
}
