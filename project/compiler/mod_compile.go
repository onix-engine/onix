// Package compiler validates Onix source documents and resolves them into a runtime project.
package compiler

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"maps"
	"math"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/onix-engine/onix/internal/strictjson"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/project"
	"github.com/onix-engine/onix/resource"
	"github.com/onix-engine/onix/scene"
)

// Only scene-addressable slots and physics validation survive compilation.
type modIndices struct {
	slots   map[string]uint32
	physics bool
}

type modValidation struct {
	resources map[string]ModResourceSpec
	elements  map[string]int32
	models    map[string]*project.ModelSpec
	rigs      map[string]*project.Rigby2DSpec
	claims    map[scene.AnimationBinding]string
	modIndices
	inputs project.ModAssetInputs
}

type modCompiler struct {
	source        fs.FS
	mods          map[project.ModID]uint32
	cache         *CompileCache
	files         map[string]struct{}
	build         *BuildInputs
	index         []modIndices
	collectAssets bool
}

// CompileCache retains immutable compiled modules between authoring transactions.
// Scenes are always rebuilt so changed slots, types and hierarchy are validated.
// A cache belongs to one sequential compilation owner.
type CompileCache struct {
	scenes  map[project.SceneID]SceneSpec
	types   map[project.ValueType]project.ValueSchema
	mods    map[project.ModID]cachedMod
	scratch bytes.Buffer
}

// ModSpec and SceneSpec expose the authoring documents until the next Compile.
func (cache *CompileCache) ModSpec(id project.ModID) ModSpec       { return cache.mods[id].spec }
func (cache *CompileCache) SceneSpec(id project.SceneID) SceneSpec { return cache.scenes[id] }

type cachedMod struct {
	spec     ModSpec
	index    modIndices
	files    []string
	compiled project.CompiledMod
	digest   [sha256.Size]byte
}

func (cache *CompileCache) Compile(source fs.FS, root string, definitions []project.ModID) (*project.CompiledProject, error) {
	build, err := compileBuildInputs(source, root, definitions, cache, false)
	if err != nil {
		return nil, err
	}
	return build.CompiledProject, nil
}

// CompileProject reads project, scene, and module documents.
// The compiled project uses indices and typed values at runtime.
func CompileProject(source fs.FS, root string) (*project.CompiledProject, error) {
	build, err := compileBuildInputs(source, root, nil, nil, false)
	if err != nil {
		return nil, err
	}
	return build.CompiledProject, nil
}

// CompileBuildInputs compiles the project and collects inputs for code generation and packaging.
func CompileBuildInputs(source fs.FS, root string) (*BuildInputs, error) {
	return compileBuildInputs(source, root, nil, nil, true)
}

func compileBuildInputs(source fs.FS, root string, definitions []project.ModID, cache *CompileCache, collectAssets bool) (*BuildInputs, error) {
	if source == nil {
		return nil, fmt.Errorf("project source is nil")
	}
	if root != "." {
		if !fs.ValidPath(root) || strings.ContainsAny(root, `\:`) {
			return nil, fmt.Errorf("invalid project root %q", root)
		}
		var err error
		source, err = resource.Sub(source, root)
		if err != nil {
			return nil, err
		}
	}
	spec, err := readModJSON[project.ProjectSpec](source, "resources/project.json")
	if err != nil {
		return nil, err
	}
	entry, err := validateProjectSpec(&spec, source)
	if err != nil {
		return nil, fmt.Errorf("resources/project.json: %w", err)
	}
	if cache != nil {
		if cache.mods == nil {
			cache.mods = make(map[project.ModID]cachedMod)
			cache.scenes = make(map[project.SceneID]SceneSpec)
		} else if !maps.EqualFunc(cache.types, spec.Types, func(a, b project.ValueSchema) bool { return maps.Equal(a.Fields, b.Fields) }) {
			clear(cache.mods)
		}
		cache.types = spec.Types
		clear(cache.scenes)
	}
	compiled := &project.CompiledProject{Spec: spec, Entry: entry, Scenes: make([]project.CompiledScene, 0, len(spec.Scenes))}
	compiler := modCompiler{source: source, build: &BuildInputs{CompiledProject: compiled}, mods: make(map[project.ModID]uint32), cache: cache, collectAssets: collectAssets}
	// Only mod.json identifies a module. Folder names such as resources, images,
	// or contracts have no special meaning to the module discovery process.
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		return nil, fmt.Errorf("discover modules: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := path.Join(entry.Name(), project.ModFileName)
		if _, err := fs.Stat(source, name); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if _, err := compiler.loadMod(project.ModID(entry.Name())); err != nil {
			return nil, err
		}
	}
	for _, id := range definitions {
		if _, err := compiler.loadMod(id); err != nil {
			return nil, err
		}
	}
	for _, id := range spec.Scenes {
		scene, err := readModJSON[SceneSpec](source, project.ScenePath(id))
		if err != nil {
			return nil, err
		}
		if scene.Modules == nil {
			return nil, fmt.Errorf("%s: modules must be a JSON array", id)
		}
		compiledScene, err := compiler.compileScene(id, scene)
		if err != nil {
			return nil, err
		}
		if cache != nil {
			cache.scenes[id] = scene
		}
		compiler.build.Scenes = append(compiler.build.Scenes, compiledScene)
	}
	if cache != nil {
		for id := range cache.mods {
			if _, loaded := compiler.mods[id]; !loaded {
				delete(cache.mods, id)
			}
		}
	}
	compiler.build.resolveProfile()
	return compiler.build, nil
}

func ValidateProjectSpec(spec project.ProjectSpec) error {
	_, err := validateProjectSpec(&spec, nil)
	return err
}

// With a source, append discovered scenes after the explicit order. Without
// one, the supplied scene list is the complete registry.
func validateProjectSpec(spec *project.ProjectSpec, source fs.FS) (uint32, error) {
	if err := validateLaunch(spec.Launch, source); err != nil {
		return 0, fmt.Errorf("launch: %w", err)
	}
	if err := spec.Engine.Validate(); err != nil {
		return 0, fmt.Errorf("engine: %w", err)
	}
	if err := validateSceneFile(spec.Entry); err != nil {
		return 0, fmt.Errorf("entry: %w", err)
	}
	entry := -1
	ordered := make(map[project.SceneID]bool, len(spec.Scenes))
	for index, id := range spec.Scenes {
		if err := validateSceneFile(id); err != nil {
			return 0, fmt.Errorf("scenes[%d]: %w", index, err)
		}
		if _, exists := ordered[id]; exists {
			return 0, fmt.Errorf("scenes[%d]: duplicate scene %q", index, id)
		}
		ordered[id] = false
		if id == spec.Entry {
			entry = index
		}
	}
	if source != nil {
		entries, err := fs.ReadDir(source, project.SceneDirectory)
		if err != nil {
			return 0, fmt.Errorf("discover scenes: %w", err)
		}
		missing := len(ordered)
		for _, file := range entries {
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
				continue
			}
			id := project.SceneID(file.Name())
			if _, exists := ordered[id]; exists {
				ordered[id] = true
				missing--
				continue
			}
			if err := validateSceneFile(id); err != nil {
				return 0, fmt.Errorf("scenes[%d]: %w", len(spec.Scenes), err)
			}
			if id == spec.Entry {
				entry = len(spec.Scenes)
			}
			spec.Scenes = append(spec.Scenes, id)
		}
		if missing != 0 {
			for _, id := range spec.Scenes[:len(ordered)] {
				if !ordered[id] {
					return 0, fmt.Errorf("scene file %q does not exist", project.ScenePath(id))
				}
			}
		}
	}
	if entry < 0 {
		return 0, fmt.Errorf("entry scene %q is not registered in scenes", spec.Entry)
	}
	if spec.ClearColor != "" {
		if _, err := project.ParseColor(spec.ClearColor, 1); err != nil {
			return 0, fmt.Errorf("clearColor: %w", err)
		}
	}
	if spec.Window.Width < 0 || spec.Window.Height < 0 || spec.Viewport.Width < 0 || spec.Viewport.Height < 0 {
		return 0, fmt.Errorf("window and viewport dimensions cannot be negative")
	}
	for _, name := range sortedModKeys(spec.Types) {
		if !token.IsIdentifier(string(name)) || name.Reserved() {
			return 0, fmt.Errorf("types.%s: expected a non-reserved Go type name", name)
		}
		if _, err := compileSlotValue(name, nil, spec.Types, 0); err != nil {
			return 0, fmt.Errorf("types.%s: %w", name, err)
		}
	}
	return uint32(entry), nil
}

func validateSceneFile(id project.SceneID) error {
	name := string(id)
	if !fs.ValidPath(name) || strings.ContainsAny(name, `/\:`) || !strings.HasSuffix(name, ".json") || name == project.ModFileName {
		return fmt.Errorf("scene %q must be a JSON filename in %s", name, project.SceneDirectory)
	}
	return nil
}

func (compiler *modCompiler) loadMod(id project.ModID) (uint32, error) {
	if _, err := project.NormalizeModPath(id); err != nil {
		return 0, err
	}
	if index, exists := compiler.mods[id]; exists {
		return index, nil
	}
	file := path.Join(string(id), project.ModFileName)
	data, err := compiler.readModule(file)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", file, err)
	}
	var digest [sha256.Size]byte
	if compiler.cache != nil {
		digest = sha256.Sum256(data)
		if cached, ok := compiler.cache.mods[id]; ok && cached.digest == digest {
			for _, name := range cached.files {
				info, err := fs.Stat(compiler.source, name)
				if err != nil {
					return 0, fmt.Errorf("%s: %s: %w", file, name, err)
				}
				if info.IsDir() {
					return 0, fmt.Errorf("%s: %s must be a file", file, name)
				}
			}
			return compiler.addMod(cached.compiled, cached.index), nil
		}
		compiler.files = make(map[string]struct{})
	}
	var spec ModSpec
	if err := strictjson.Decode(data, &spec); err != nil {
		return 0, fmt.Errorf("%s: %w", file, err)
	}
	space := spec.Space
	if space == "" {
		space = project.CoordinateSpaceUI
	}
	switch space {
	case project.CoordinateSpaceUI, project.CoordinateSpaceWorld:
	case project.CoordinateSpaceNone:
		if len(spec.Elements) != 0 || !reflect.ValueOf(spec.Components).IsZero() || !reflect.ValueOf(spec.Transform).IsZero() {
			return 0, fmt.Errorf("%s: space none cannot have components, elements or a transform", file)
		}
	default:
		return 0, fmt.Errorf("%s: space %q must be ui, world or none", file, space)
	}
	transform, err := compileModTransform(spec.Transform)
	if err != nil {
		return 0, fmt.Errorf("%s: transform: %w", file, err)
	}
	compiled := project.CompiledMod{ID: id, Components: spec.Components, Behavior: spec.Behavior, Space: space, Transform: transform}
	if len(spec.Elements) != 0 {
		compiled.Elements = make([]project.CompiledModElement, 0, len(spec.Elements))
	}
	if len(spec.Slots) != 0 {
		compiled.Slots = make([]project.CompiledSlot, 0, len(spec.Slots))
	}
	if len(spec.Resources) != 0 {
		compiled.Resources = make([]project.CompiledModResource, 0, len(spec.Resources))
	}
	indices := modValidation{
		modIndices: modIndices{slots: make(map[string]uint32, len(spec.Slots))},
		resources:  spec.Resources,
		elements:   make(map[string]int32, len(spec.Elements)),
		models:     map[string]*project.ModelSpec{},
		rigs:       map[string]*project.Rigby2DSpec{},
	}
	indices.physics = spec.Components.RigidBody2D != nil || spec.Components.RigidBody3D != nil
	for _, name := range sortedModKeys(spec.Resources) {
		resource := spec.Resources[name]
		if !validModName(name) || !validModResourceKind(resource.Kind) {
			return 0, fmt.Errorf("%s: resources.%s: invalid resource name or kind %q", file, name, resource.Kind)
		}
		if err := compiler.resourceFile(id, resource.Path); err != nil {
			return 0, fmt.Errorf("%s: resources.%s.path: %w", file, name, err)
		}
		compiled.Resources = append(compiled.Resources, project.CompiledModResource{Name: name, Kind: resource.Kind, Path: resource.Path})
	}
	for _, name := range sortedModKeys(spec.Slots) {
		slot := spec.Slots[name]
		if !validModName(name) {
			return 0, fmt.Errorf("%s: slots.%s: invalid slot name", file, name)
		}
		if slot.Type == "" {
			return 0, fmt.Errorf("%s: slots.%s.type: a value type is required", file, name)
		}
		value, err := compileSlotValue(slot.Type, slot.Default, compiler.build.Spec.Types, 0)
		if err != nil {
			return 0, fmt.Errorf("%s: slots.%s.default: %w", file, name, err)
		}
		index := uint32(len(compiled.Slots))
		if slot.Type == project.VisualValue {
			if space == project.CoordinateSpaceNone {
				return 0, fmt.Errorf("%s: slots.%s: space none cannot have visual slots", file, name)
			}
			placement, err := compileModTransform(slot.MountTransform())
			if err != nil {
				return 0, fmt.Errorf("%s: slots.%s.placement: %w", file, name, err)
			}
			compiled.Mounts = append(compiled.Mounts, project.CompiledSlotMount{Slot: index, Placement: placement})
		} else if slot.Placement != nil {
			return 0, fmt.Errorf("%s: slots.%s.placement: only visual slots have a placement", file, name)
		}
		indices.slots[name] = index
		compiled.Slots = append(compiled.Slots, project.CompiledSlot{Name: name, Type: slot.Type, Default: value, Writable: slot.Writable == nil || *slot.Writable})
	}
	if spec.Behavior != "" {
		if !token.IsIdentifier(spec.Behavior) || !ast.IsExported(spec.Behavior) {
			return 0, fmt.Errorf("%s: behavior must name an exported Go type", file)
		}
		if err := compiler.resourceFile(id, "mod.go"); err != nil {
			return 0, fmt.Errorf("%s: behavior: %w", file, err)
		}
	}
	for i, element := range spec.Elements {
		indices.physics = indices.physics || element.Components.RigidBody2D != nil || element.Components.RigidBody3D != nil
		if element.Space != "" && element.Space != project.CoordinateSpaceWorld && element.Space != project.CoordinateSpaceUI {
			return 0, fmt.Errorf("%s: element %s: invalid coordinate space", file, element.ID)
		}
		if !validModName(element.ID) {
			return 0, fmt.Errorf("%s: elements[%d]: invalid private id", file, i)
		}
		_, slot := indices.slots[element.ID]
		if _, exists := indices.elements[element.ID]; exists || slot {
			return 0, fmt.Errorf("%s: duplicate private id %q", file, element.ID)
		}
		parent := int32(-1)
		if element.Parent != "" {
			var found bool
			parent, found = indices.elements[element.Parent]
			if !found {
				return 0, fmt.Errorf("%s: element %s parent %q must precede its child", file, element.ID, element.Parent)
			}
		}
		transform, err := compileModTransform(element.Transform)
		if err != nil {
			return 0, fmt.Errorf("%s: element %s: %w", file, element.ID, err)
		}
		indices.elements[element.ID] = int32(i)
		elementSpace := element.Space
		if elementSpace == "" {
			elementSpace = space
		}
		compiled.Elements = append(compiled.Elements, project.CompiledModElement{
			ID: element.ID, Space: elementSpace, Components: element.Components, Parent: parent,
			Transform: transform, Visible: element.Visible == nil || *element.Visible,
		})
	}
	// Resolve animation targets against the complete private namespace, including
	// forward targets. No scene instance or foreign module can be addressed.
	if compiled.Components.Shader != nil {
		return 0, fmt.Errorf("%s: shader must be attached to an element", file)
	}
	if err := compiler.validateContent(&compiled, &indices, "", compiled.Space, compiled.Components); err != nil {
		return 0, fmt.Errorf("%s: components: %w", file, err)
	}
	for i := range compiled.Elements {
		element := &compiled.Elements[i]
		if shader := element.Components.Shader; compiler.collectAssets && shader != nil && shader.SourcePaths() != [2]string{} {
			indices.inputs.Shaders = append(indices.inputs.Shaders, i)
		}
		if err := compiler.validateContent(&compiled, &indices, element.ID, element.Space, element.Components); err != nil {
			return 0, fmt.Errorf("%s: element %s: %w", file, element.ID, err)
		}
	}
	if indices.physics {
		if err := validateModPhysicsTransforms(&compiled, mgl32.Ident4()); err != nil {
			return 0, fmt.Errorf("%s: %w", file, err)
		}
	}
	if inputs := indices.inputs; len(inputs.Models)+len(inputs.Rigs)+len(inputs.Shaders) != 0 {
		if compiler.build.assets == nil {
			compiler.build.assets = make(map[project.ModID]project.ModAssetInputs)
		}
		compiler.build.assets[id] = inputs
	}
	if compiler.cache != nil {
		compiler.cache.mods[id] = cachedMod{spec: spec, digest: digest, compiled: compiled, index: indices.modIndices, files: sortedModKeys(compiler.files)}
		compiler.files = nil
	}
	return compiler.addMod(compiled, indices.modIndices), nil
}

// The digest and decoder must see the same snapshot, including on a cache miss.
// Decoding finishes before the next module can reuse the scratch space.
func (compiler *modCompiler) readModule(name string) ([]byte, error) {
	if compiler.cache == nil {
		return fs.ReadFile(compiler.source, name)
	}
	file, err := compiler.source.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if view, ok := file.(interface{ ReadOnlyBytes() []byte }); ok {
		return view.ReadOnlyBytes(), nil
	}
	buffer := &compiler.cache.scratch
	buffer.Reset()
	_, err = buffer.ReadFrom(file)
	data := buffer.Bytes()
	if buffer.Cap() > 1<<20 {
		*buffer = bytes.Buffer{}
	}
	return data, err
}

func (compiler *modCompiler) addMod(compiled project.CompiledMod, indices modIndices) uint32 {
	index := uint32(len(compiler.build.Mods))
	compiler.build.Mods = append(compiler.build.Mods, compiled)
	compiler.build.UsedMods = append(compiler.build.UsedMods, false)
	compiler.index = append(compiler.index, indices)
	compiler.mods[compiled.ID] = index
	return index
}

func (compiler *modCompiler) resourceFile(id project.ModID, file string) error {
	resolved, err := project.ResolveModResourcePath(id, file)
	if err != nil {
		return err
	}
	info, err := fs.Stat(compiler.source, resolved)
	if err != nil {
		return fmt.Errorf("%s: %w", resolved, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s must be a file", resolved)
	}
	if compiler.files != nil {
		compiler.files[resolved] = struct{}{}
	}
	return nil
}

func (compiler *modCompiler) validateContent(compiled *project.CompiledMod, indices *modValidation, owner string, space project.CoordinateSpace, components project.ModComponents) error {
	id := compiled.ID
	if components.RigidBody2D != nil && components.RigidBody3D != nil {
		return fmt.Errorf("an element cannot contain both 2D and 3D rigid bodies")
	}
	if components.Anchor != nil && !finiteModValues(components.Anchor[:]) {
		return fmt.Errorf("anchor must be finite")
	}
	if len(components.Size) != 0 && (len(components.Size) != 2 || !finiteModValues(components.Size) || components.Size[0] < 0 || components.Size[1] < 0) {
		return fmt.Errorf("size must contain two finite non-negative numbers")
	}
	if material := components.Material; material != nil {
		for _, row := range material.Custom {
			if !finiteModValues(row[:]) {
				return fmt.Errorf("material.custom must be finite")
			}
		}
	}
	if shader := components.Shader; shader != nil {
		for _, p := range shader.SourcePaths() {
			if p != "" && strings.TrimSpace(p) == "" {
				return fmt.Errorf("WGSL source path cannot be blank")
			}
			if p != "" {
				if err := compiler.resourceFile(id, p); err != nil {
					return err
				}
			}
		}
		if components.Model != nil && components.Sprite != nil {
			return fmt.Errorf("shader cannot target both a model and a sprite on the same element")
		}
		for _, row := range shader.Custom {
			if !finiteModValues(row[:]) {
				return fmt.Errorf("shader.custom must be finite")
			}
		}
	}
	if trail := components.Trail; trail != nil {
		if err := validateSpriteTrail(*trail); err != nil {
			return err
		}
	}
	if sprite := components.Sprite; sprite != nil {
		if err := compiler.validateTexture(id, sprite.Texture); err != nil {
			return fmt.Errorf("sprite.texture: %w", err)
		}
		if sprite.Alpha != nil && (!finiteModValues([]float32{*sprite.Alpha}) || *sprite.Alpha < 0 || *sprite.Alpha > 1) {
			return fmt.Errorf("sprite.alpha must be between 0 and 1")
		}
	}
	if html := components.HTML; html != nil {
		resource, exists := indices.resources[html.Resource]
		if !exists || resource.Kind != project.ResourceHTML {
			return fmt.Errorf("html.resource %q must be declared by this module", html.Resource)
		}
		for _, name := range []string{html.Font, html.BoldFont} {
			if name == "" {
				continue
			}
			font, ok := indices.resources[name]
			if !ok || font.Kind != project.ResourceFont {
				return fmt.Errorf("html.font %q must be privately declared", html.Font)
			}
		}
	}
	if e := components.Emitter; e != nil {
		if !finiteModValues([]float32{e.Width, e.Height, e.Rate, e.Lifetime, e.SpeedMin, e.SpeedMax, e.SizeMin, e.SizeMax, e.Direction, e.Spread, e.GravityX, e.GravityY, e.AlphaStart, e.AlphaEnd}) || e.Width < 0 || e.Height < 0 || e.Count <= 0 || e.Rate < 0 || e.Lifetime <= 0 || e.SpeedMin < 0 || e.SpeedMax < e.SpeedMin || e.SizeMin < 0 || e.SizeMax < e.SizeMin || e.Spread < 0 || e.AlphaStart < 0 || e.AlphaStart > 1 || e.AlphaEnd < 0 || e.AlphaEnd > 1 {
			return fmt.Errorf("emitter requires finite values, positive count and lifetime, ordered speed/size ranges and alpha between 0 and 1")
		}
		if len(e.Particles) == 0 {
			return fmt.Errorf("emitter requires a particle element")
		}
		selected := make(map[string]struct{}, len(e.Particles))
		for _, name := range e.Particles {
			index, found := indices.elements[name]
			if !found {
				return fmt.Errorf("emitter references unknown particle element %q", name)
			}
			element := &compiled.Elements[index]
			if element.Components.Particle == nil {
				return fmt.Errorf("emitter particle element %q has no particle component", name)
			}
			if _, duplicate := selected[name]; duplicate {
				return fmt.Errorf("emitter repeats particle element %q", name)
			}
			selected[name] = struct{}{}
		}
	}
	if err := compiler.validateTexture(id, components.Particle); err != nil {
		return fmt.Errorf("particle: %w", err)
	}
	if t := components.Tilemap; t != nil {
		if t.Width <= 0 || t.Height <= 0 || t.TileWidth <= 0 || t.TileHeight <= 0 {
			return fmt.Errorf("tilemap dimensions must be positive")
		}
		if t.Tileset != "" {
			if err := compiler.resourceFile(id, t.Tileset); err != nil {
				return err
			}
		}
		if count, ok := project.TilemapCellCount(t.Width, t.Height); !ok || count != len(t.Tiles) {
			return fmt.Errorf("tilemap tiles must match dimensions")
		}
	}
	if m := components.Model; m != nil {
		if previous := indices.models[m.ID]; previous != nil {
			if !previous.Equal(*m) {
				return fmt.Errorf("conflicting private model id %q", m.ID)
			}
		} else {
			if err := m.Validate(); err != nil {
				return err
			}
			for _, p := range [...]string{m.Path, m.AnimationPath, m.CollisionPath} {
				if p != "" {
					if err := compiler.resourceFile(id, p); err != nil {
						return err
					}
				}
			}
			indices.models[m.ID] = m
			if compiler.collectAssets {
				indices.inputs.Models = append(indices.inputs.Models, *m)
			}
		}
	}
	if s := components.Rigby2D; s != nil {
		if previous := indices.rigs[s.Source.ID]; previous != nil {
			if *previous != s.Source {
				return fmt.Errorf("conflicting private rigby2d id %q", s.Source.ID)
			}
		} else {
			if err := s.Source.Validate(); err != nil {
				return err
			}
			for _, p := range [...]string{s.Source.Skeleton, s.Source.Atlas, s.Source.Texture} {
				if err := compiler.resourceFile(id, p); err != nil {
					return err
				}
			}
			indices.rigs[s.Source.ID] = &s.Source
			if compiler.collectAssets {
				indices.inputs.Rigs = append(indices.inputs.Rigs, s.Source)
			}
		}
	}
	if components.Model != nil || components.Camera != nil || components.Camera2D != nil || components.AmbientLight != nil || components.DirectionalLight != nil || components.PointLight != nil || components.SpotLight != nil || components.AreaLight != nil || components.RigidBody2D != nil || components.RigidBody3D != nil {
		if space != project.CoordinateSpaceWorld {
			return fmt.Errorf("camera, lighting and physics require world space")
		}
	}
	if camera := components.Camera2D; camera != nil {
		if components.Camera != nil {
			return fmt.Errorf("an element cannot contain both 2D and 3D cameras")
		}
		if !finiteModValues([]float32{camera.Scale, camera.Viewport.X, camera.Viewport.Y, camera.Viewport.Width, camera.Viewport.Height}) || camera.Scale < 0 || camera.Viewport.Width < 0 || camera.Viewport.Height < 0 {
			return fmt.Errorf("camera2D requires finite non-negative scale and viewport")
		}
		if camera.ClearColor != "" {
			if _, err := project.ParseColor(camera.ClearColor, 1); err != nil {
				return err
			}
		}
	}
	if camera := components.Camera; camera != nil && camera.Environment != nil && camera.Environment.Path != "" {
		if err := compiler.resourceFile(id, camera.Environment.Path); err != nil {
			return err
		}
	}
	if camera := components.Camera; camera != nil {
		if !finiteModValues([]float32{camera.Fov, camera.Near, camera.Viewport.X, camera.Viewport.Y, camera.Viewport.Width, camera.Viewport.Height}) || camera.Fov <= 0 || camera.Fov >= math.Pi || camera.Near <= 0 || camera.Viewport.Width < 0 || camera.Viewport.Height < 0 {
			return fmt.Errorf("camera requires a finite field of view between 0 and pi, positive near plane and non-negative viewport")
		}
		if _, err := project.ParseColor(camera.ClearColor, 1); err != nil {
			return fmt.Errorf("camera.clearColor: %w", err)
		}
		if _, err := camera.RenderSettings(); err != nil {
			return fmt.Errorf("camera: %w", err)
		}
	}
	if (components.CircleCollider2D != nil || components.BoxCollider2D != nil || components.SegmentCollider2D != nil) && components.RigidBody2D == nil {
		return fmt.Errorf("2D collider requires a rigid body on the same element")
	}
	if (components.TriangleMeshCollider3D != nil || components.ConvexHullCollider3D != nil || components.CompoundCollider3D != nil) && components.RigidBody3D == nil {
		return fmt.Errorf("3D collider requires a rigid body on the same element")
	}
	if err := components.ValidatePhysics(string(id), "private content"); err != nil {
		return err
	}
	if (components.TriangleMeshCollider3D != nil || components.ConvexHullCollider3D != nil || components.CompoundCollider3D != nil) && components.Model == nil {
		return fmt.Errorf("3D collider requires a private model on the same element")
	}
	if collision := components.Collision; collision != nil {
		if collision.Emit == "" {
			return fmt.Errorf("collision.emit requires a message topic")
		}
		if (components.RigidBody2D == nil) == (components.RigidBody3D == nil) {
			return fmt.Errorf("collision requires exactly one rigid body dimension on the same element")
		}
	}
	if text := components.Text; text != nil && text.Font != "" {
		resource, exists := indices.resources[text.Font]
		if !exists || resource.Kind != project.ResourceFont {
			return fmt.Errorf("text.font %q must be a font declared by this module", text.Font)
		}
	}
	if animation := components.Animation; animation != nil {
		if err := animation.Clip.Validate(); err != nil {
			return fmt.Errorf("animation.clip: %w", err)
		}
		if err := indices.validateAnimation(compiled, owner, animation); err != nil {
			return err
		}
		for index := range animation.Clip.TextureTracks {
			for frame, key := range animation.Clip.TextureTracks[index].Keyframes {
				texture := key.Value
				if err := compiler.validateTexture(id, &texture); err != nil {
					return fmt.Errorf("animation.clip.textureTracks[%d].keyframes[%d]: %w", index, frame, err)
				}
			}
		}
	}
	return nil
}

func (compiler *modCompiler) validateTexture(id project.ModID, texture *project.TextureSpec) error {
	if texture == nil {
		return nil
	}
	value := *texture
	if err := value.Validate(true); err != nil {
		return err
	}
	if value.Color != "" {
		_, err := project.ParseColor(value.Color, 1)
		return err
	}
	for _, file := range [...]string{texture.Image, texture.Atlas} {
		if file != "" {
			if err := compiler.resourceFile(id, file); err != nil {
				return err
			}
		}
	}
	return nil
}

func (compiler *modCompiler) compileScene(id project.SceneID, spec SceneSpec) (project.CompiledScene, error) {
	compiled := project.CompiledScene{ID: id, Behavior: spec.Behavior, ExitPolicy: spec.ExitPolicy}
	var err error
	if spec.Behavior != "" {
		if !token.IsIdentifier(spec.Behavior) || !ast.IsExported(spec.Behavior) {
			return compiled, fmt.Errorf("%s: behavior must name an exported Go type", id)
		}
		if _, err := fs.Stat(compiler.source, strings.TrimSuffix(string(id), ".json")+".go"); err != nil {
			return compiled, fmt.Errorf("%s: behavior: %w", id, err)
		}
	}
	compiled.Transform, err = compileModTransform(spec.Transform)
	if err != nil {
		return compiled, fmt.Errorf("%s: transform: %w", id, err)
	}
	instances := make(map[string]int32, len(spec.Modules))
	compiled.Instances = slices.Grow(compiled.Instances, len(spec.Modules))
	// Keep only the active branch. Diagnostic paths are needed on failure.
	var inline [16]int
	indices := inline[:0]
	location := func() string {
		var b strings.Builder
		b.WriteString(string(id))
		b.WriteString(": modules")
		for depth, index := range indices {
			if depth > 0 {
				b.WriteString(".children")
			}
			fmt.Fprintf(&b, "[%d]", index)
		}
		return b.String()
	}
	var appendInstances func([]ModInstanceSpec, int32, int32, mgl32.Mat4) error
	appendInstances = func(values []ModInstanceSpec, parent, spatial int32, parentMatrix mgl32.Mat4) error {
		for index := range values {
			instance := &values[index]
			indices = append(indices, index)
			if !validModName(instance.ID) {
				return fmt.Errorf("%s.id: invalid instance id %q", location(), instance.ID)
			}
			if _, exists := instances[instance.ID]; exists {
				return fmt.Errorf("%s.id: duplicate instance id %q", location(), instance.ID)
			}
			mod, err := compiler.loadMod(instance.Mod)
			if err != nil {
				return fmt.Errorf("%s.mod: %w", location(), err)
			}
			placement, err := compileModTransform(instance.Placement)
			if err != nil {
				return fmt.Errorf("%s.placement: %w", location(), err)
			}
			compiler.build.UsedMods[mod] = true
			definition := &compiler.build.Mods[mod]
			if definition.Space == project.CoordinateSpaceNone {
				if instance.Visible != nil || !reflect.ValueOf(instance.Placement).IsZero() {
					return fmt.Errorf("%s: space none cannot have placement or visibility", location())
				}
			} else if spatial >= 0 && definition.Space != compiler.build.Mods[compiled.Instances[spatial].Mod].Space {
				return fmt.Errorf("%s.mod: parent and child coordinate spaces differ", location())
			}
			slots := make([]project.SlotValue, len(definition.Slots))
			for name, data := range instance.Slots {
				slotIndex, exists := compiler.index[mod].slots[name]
				if !exists {
					return fmt.Errorf("%s.slots.%s: slot is not declared by module %q", location(), name, instance.Mod)
				}
				value, err := compileSlotValue(definition.Slots[slotIndex].Type, data, compiler.build.Spec.Types, 0)
				if err != nil {
					return fmt.Errorf("%s.slots.%s: %w", location(), name, err)
				}
				slots[slotIndex] = value
			}
			for slotIndex, slot := range definition.Slots {
				if slots[slotIndex].Type == "" {
					slots[slotIndex] = slot.Default.Clone()
				}
			}
			current := int32(len(compiled.Instances))
			matrix, nextSpatial := parentMatrix, spatial
			if definition.Space != project.CoordinateSpaceNone {
				matrix, nextSpatial = parentMatrix.Mul4(modWorldMatrix(placement)), current
			}
			if compiler.index[mod].physics {
				if err := validateModPhysicsTransforms(definition, matrix); err != nil {
					return fmt.Errorf("%s: instance %s: %w", id, instance.ID, err)
				}
			}
			instances[instance.ID] = current
			compiled.Instances = append(compiled.Instances, project.CompiledModInstance{
				ID: instance.ID, Mod: mod, Parent: parent, PlacementParent: spatial, Placement: placement, Slots: slots,
				Enabled: instance.Enabled == nil || *instance.Enabled, Visible: instance.Visible == nil || *instance.Visible,
			})
			if len(instance.Children) > 0 {
				if err := appendInstances(instance.Children, current, nextSpatial, matrix); err != nil {
					return err
				}
			}
			indices = indices[:len(indices)-1]
		}
		return nil
	}
	if err := appendInstances(spec.Modules, -1, -1, modWorldMatrix(compiled.Transform)); err != nil {
		return compiled, err
	}
	if len(spec.Connections) != 0 {
		compiled.Connections = make([]project.CompiledConnection, len(spec.Connections))
		seen := make(map[ConnectionSpec]bool, len(spec.Connections))
		for i, link := range spec.Connections {
			if seen[link] {
				return compiled, fmt.Errorf("%s: connections[%d]: duplicate connection %q to %q", id, i, link.From, link.To)
			}
			seen[link] = true
			c := &compiled.Connections[i]
			c.Source, c.Output, err = compiler.endpoint(&compiled, instances, link.From, true)
			if err != nil {
				return compiled, fmt.Errorf("%s: connections[%d].from: %w", id, i, err)
			}
			c.Target, c.Input, err = compiler.endpoint(&compiled, instances, link.To, false)
			if err != nil {
				return compiled, fmt.Errorf("%s: connections[%d].to: %w", id, i, err)
			}
		}
	}
	return compiled, nil
}

func (compiler *modCompiler) endpoint(scene *project.CompiledScene, instances map[string]int32, name string, source bool) (int32, string, error) {
	if source && name == project.InputSource {
		return -1, name, nil
	}
	index, member, behavior := int32(-1), name, scene.Behavior
	if id, field, qualified := strings.Cut(name, "."); qualified {
		var ok bool
		index, ok = instances[id]
		if !ok {
			return 0, "", fmt.Errorf("unknown instance %q", id)
		}
		member = field
		behavior = compiler.build.Mods[scene.Instances[index].Mod].Behavior
	}
	if !token.IsIdentifier(member) || !ast.IsExported(member) {
		return 0, "", fmt.Errorf("expected an exported Go name in %q", name)
	}
	if behavior == "" {
		return 0, "", fmt.Errorf("%q requires a behavior", name)
	}
	return index, member, nil
}

func compileModTransform(spec ModTransformSpec) (project.ModTransform, error) {
	result := project.ModTransform{Scale: [3]float32{1, 1, 1}}
	for _, field := range []struct {
		dst  *[3]float32
		name string
		data []float32
	}{{name: "position", data: spec.Position, dst: &result.Position}, {name: "scale", data: spec.Scale, dst: &result.Scale}} {
		if len(field.data) != 0 && len(field.data) != 2 && len(field.data) != 3 || !finiteModValues(field.data) {
			return result, fmt.Errorf("%s must contain two or three finite numbers", field.name)
		}
		copy(field.dst[:], field.data)
	}
	if len(spec.Rotation) != 0 && len(spec.Rotation) != 1 && len(spec.Rotation) != 3 || !finiteModValues(spec.Rotation) {
		return result, fmt.Errorf("rotation must contain one or three finite numbers (radians)")
	}
	if len(spec.Rotation) == 1 {
		result.Rotation[2] = spec.Rotation[0]
	} else {
		copy(result.Rotation[:], spec.Rotation)
	}
	return result, nil
}

func validModName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && !strings.ContainsAny(name, "/\\:.")
}

func validModResourceKind(kind project.ResourceID) bool {
	switch kind {
	case "image", "atlas", project.ResourceFont, project.ResourceAudio, project.ResourceVideo, "animation", "model", "rigby2d", "shader", project.ResourceHTML, "tilemap", "data":
		return true
	}
	return false
}

func sortedModKeys[K ~string, V any](values map[K]V) []K {
	result := make([]K, 0, len(values))
	for name := range values {
		result = append(result, name)
	}
	slices.Sort(result)
	return result
}

func readModJSON[T any](source fs.FS, name string) (T, error) {
	var result T
	data, err := fs.ReadFile(source, name)
	if err != nil {
		return result, fmt.Errorf("%s: %w", name, err)
	}
	if err := strictjson.Decode(data, &result); err != nil {
		return result, fmt.Errorf("%s: %w", name, err)
	}
	return result, nil
}

func finiteModValues(values []float32) bool {
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	return true
}

func validateSpriteTrail(s project.SpriteTrailSpec) error {
	if !finiteModValues([]float32{s.Lifetime, s.Interval, s.MinDistance, s.AlphaStart, s.AlphaEnd}) {
		return errors.New("sprite trail values must be finite")
	}
	if s.Lifetime < 0 {
		return errors.New("lifetime must be non-negative")
	}
	if s.Interval < 0 {
		return errors.New("interval must be non-negative")
	}
	if s.MinDistance < 0 {
		return errors.New("minDistance must be non-negative")
	}
	if s.AlphaStart < 0 || s.AlphaStart > 1 {
		return errors.New("alphaStart must be between 0 and 1")
	}
	if s.AlphaEnd < 0 || s.AlphaEnd > 1 {
		return errors.New("alphaEnd must be between 0 and 1")
	}
	if s.MaxSamples < 0 {
		return errors.New("maxSamples must be non-negative")
	}
	return nil
}
