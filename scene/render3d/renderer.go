package render3d

import (
	"cmp"
	"errors"
	"math"
	"reflect"
	"strconv"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/internal/smallsort"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/scene"
)

// Mesh attaches asset-owned geometry to a scene entity.
type Mesh struct {
	Mesh *graphics.Mesh
}

// Deformation stores reusable deformation state. CPU renderers reuse
// vertices here, while GPU-capable renderers upload the joint and morph data
// without constructing dynamic vertex geometry.
type Deformation struct {
	MorphWeights  []float32
	JointEntities []ecs.Entity
	InverseBind   []mgl32.Mat4
	JointMatrices []mgl32.Mat4
	// NodeMatrices maps baked rigid geometry from its initial model space to
	// its animated model space. Skinned submeshes use JointMatrices instead.
	NodeEntities    []ecs.Entity
	NodeInverseBind []mgl32.Mat4
	NodeMatrices    []mgl32.Mat4
	vertices        []render.Vertex3D
}

// UpdateDeformationsSystem resolves optional joint and rigid node
// entities into model-space matrices before ExtractSystem runs.
func UpdateDeformationsSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "update_mesh_deformations_3d"
	}
	return ecs.SystemConfig{Name: name, System: updateMeshDeformations3D}
}

// A system can run in different query scopes. A changed owner, joint,
// binding, hierarchy or inherited activity invalidates the previous result.
type deformationRevision3D struct {
	scope                   *ecs.QueryScope
	scopeVersion, structure uint64
	transforms, bindings    uint64
	parents, activity       uint64
}

func updateMeshDeformations3D(context *ecs.SystemContext) error {
	world := context.World
	cached := world.FrameValue[deformationRevision3D, deformationRevision3D]()
	var next deformationRevision3D
	next.scope, next.scopeVersion = world.QueryScopeKey()
	next.structure = world.StructureVersion()
	next.transforms, _ = world.ComponentValueRevision[scene.GlobalTransform]()
	next.parents, _ = world.ComponentValueRevision[scene.Parent]()
	next.activity, _ = world.ComponentValueRevision[scene.Activity]()
	next.bindings, _ = world.ComponentValueRevision[Deformation]()
	if next == *cached {
		return nil
	}
	var hierarchy *scene.Hierarchy
	for entity, access := range context.World.Query[Deformation]().All {
		deformation := access.Ref()
		if len(deformation.JointEntities) == 0 && len(deformation.NodeEntities) == 0 {
			continue
		}
		if hierarchy == nil {
			hierarchy = scene.HierarchyFor(context.World)
		}
		if !hierarchy.IsActive(entity) {
			continue
		}
		if len(deformation.JointEntities) != 0 && len(deformation.JointEntities) != len(deformation.InverseBind) {
			return errors.New("ecs: mesh deformation joint entity and inverse bind counts differ")
		}
		if len(deformation.NodeEntities) != 0 && len(deformation.NodeEntities) != len(deformation.NodeInverseBind) {
			return errors.New("ecs: mesh deformation node entity and inverse bind counts differ")
		}
		meshFromWorld := mgl32.Ident4()
		if global, ok := context.World.Get[scene.GlobalTransform](entity); ok {
			determinant := global.Matrix.Det()
			if math.IsNaN(float64(determinant)) || math.IsInf(float64(determinant), 0) || math.Abs(float64(determinant)) < 1e-12 {
				return errors.New("ecs: mesh deformation owner transform is singular")
			}
			meshFromWorld = global.Matrix.Inv()
		}
		deformation = access.Mut()
		if len(deformation.JointEntities) != 0 {
			deformation.JointMatrices = deformationMatrices(context.World, meshFromWorld, deformation.JointEntities, deformation.InverseBind, deformation.JointMatrices)
		}
		if len(deformation.NodeEntities) != 0 {
			deformation.NodeMatrices = deformationMatrices(context.World, meshFromWorld, deformation.NodeEntities, deformation.NodeInverseBind, deformation.NodeMatrices)
		}
	}
	next.bindings, _ = world.ComponentValueRevision[Deformation]()
	*cached = next
	return nil
}

func deformationMatrices(world *ecs.World, meshFromWorld mgl32.Mat4, entities []ecs.Entity, inverseBind, matrices []mgl32.Mat4) []mgl32.Mat4 {
	matrices = reuse.Resize(matrices, len(entities))
	for i, entity := range entities {
		if global := world.GetRef[scene.GlobalTransform](entity); global != nil {
			matrices[i] = meshFromWorld.Mul4(global.Matrix).Mul4(inverseBind[i])
		} else {
			matrices[i] = mgl32.Ident4()
		}
	}
	return matrices
}

// Material binds typed material data to a mesh and its optional submeshes.
type Material[T graphics.Material3D] struct {
	// Materials uses the indices in Mesh.Submeshes. Material supplies the
	// material for unpartitioned geometry or a slot without an entry.
	Material  *T
	Materials []T
}

type extractedView3D struct {
	viewProjection   mgl32.Mat4
	screenProjection mgl32.Mat4
	skyScale         float32
	skyDirection     mgl32.Vec3
	position         mgl32.Vec3
	viewport         scene.CameraViewport
}

// Views keep only a shared snapshot reference and their CPU geometry choice.
// Fixed blocks keep references valid while later cameras add snapshots.
type extractedMesh3D struct {
	*meshSnapshot3D
	vertices []render.Vertex3D
	distance float32
}

type meshSnapshot3D struct {
	*materialSnapshot3D
	deformation                         *Deformation
	mesh                                *graphics.Mesh
	entity                              ecs.Entity
	transform                           mgl32.Mat4
	meshHandle                          render.MeshHandle
	meshPrepared                        uint64
	meshKey, firstIndex, indexCount     uint32
	noReflection, noShadow, noOcclusion bool
}

type materialSnapshot3D struct {
	material                       graphics.Material3DData
	surfaceTextures                [render.MeshSurfaceTextureSlots]render.TextureHandle
	prepared                       uint64
	normalTextureHandle            render.TextureHandle
	textureHandle                  render.TextureHandle
	metallicRoughnessTextureHandle render.TextureHandle
	shaderHandle                   render.MeshShaderHandle
	surfaceTextureFlags            uint32
}

type extractedMeshCandidate3D struct {
	mesh                                *graphics.Mesh
	deformation                         *Deformation
	cpuVertices                         []render.Vertex3D
	layers                              scene.RenderLayers
	scene                               uint64
	entity                              ecs.Entity
	transform                           mgl32.Mat4
	cpuBounds, localBounds, worldBounds graphics.BoundingSphere
	cpuReady                            bool
	customShader                        bool
	noShadow, noOcclusion, noReflection bool
	first                               int
	count                               int
}

type material3DReader func(*ecs.World, ecs.Entity, int) (graphics.Material3DData, bool)

type meshGeometryKey3D struct {
	mesh        *graphics.Mesh
	deformation *Deformation
}

type meshGeometry3D struct {
	firstIndex       uint32
	deformationIndex uint32
	cpu              bool
}

type renderPhase3D struct {
	items []extractedMesh3D
}

type renderView3D struct {
	occlusion          *renderView3D
	fxaa               *antialiasing3D
	geometry           map[meshGeometryKey3D]meshGeometry3D
	reflection         *screenReflection3D
	shadow             *shadowAtlas3D
	environment        Environment
	vertices           []render.Vertex3D
	opaque             renderPhase3D
	deformations       []render.MeshDeformationData
	indices            []uint32
	draws              []render.MeshDraw3D
	instances          []render.Instance3D
	transparent        renderPhase3D
	extracted          []extractedMesh3D
	lights             []render.Light3D
	frame              render.RenderView[extractedView3D]
	budget             qualityBudget3D
	deformRetention    reuse.Retention
	indexRetention     reuse.Retention
	vertexRetention    reuse.Retention
	drawRetention      reuse.Retention
	instanceRetention  reuse.Retention
	extractedRetention reuse.Retention
	geometryRetention  reuse.MapRetention
	scene              uint64
	extraction         uint64
	previousExtracted  int
	lighting           render.MeshLighting
	selectedLights     [render.MaxMeshLights]render.Light3D
	overrideLights     [2]render.Light3D
	frustum            frustum3D
	ground             GroundPlane
	ambient            [4]float32
	fxaaActive         bool
	occlusionActive    bool
	reflectionActive   bool
	shadowActive       bool
}

func (view *renderView3D) resetExtracted() {
	view.trimDrawBuffers()
	view.previousExtracted = max(view.previousExtracted, len(view.extracted))
	view.extracted = view.extracted[:0]
	view.opaque.items, view.transparent.items = nil, nil
	if view.occlusion != nil {
		view.occlusion.trimDrawBuffers()
		view.occlusion.opaque.items = nil
	}
	if s := view.reflection; s != nil {
		for _, pass := range [...]*renderView3D{&s.depth, &s.radiance, &s.occlusion, &s.resolve} {
			pass.trimDrawBuffers()
			pass.opaque.items = nil
		}
	}
}

func (view *renderView3D) trimDrawBuffers() {
	view.instances = view.instanceRetention.Trim(view.instances, 64)
	view.draws = view.drawRetention.Trim(view.draws, 64)
	view.vertices = view.vertexRetention.Trim(view.vertices, 256)
	view.indices = view.indexRetention.Trim(view.indices, 384)
	view.deformations = view.deformRetention.Trim(view.deformations, 16)
}

func (view *renderView3D) releaseUnusedExtracted() {
	if view.previousExtracted > len(view.extracted) {
		clear(view.extracted[len(view.extracted):view.previousExtracted])
	}
	view.extracted = view.extractedRetention.Trim(view.extracted, 64)
	view.previousExtracted = len(view.extracted)
	if view.shadow != nil {
		for _, shadow := range view.shadow.views[:view.shadow.count] {
			if shadow != nil {
				shadow.releaseUnusedExtracted()
			}
		}
	}
}

// World stores per-camera frame snapshots. Simulation components are
// read only during Extract; prepare, queue, sort, and draw use these snapshots.
type World struct {
	groundMesh        *graphics.Mesh
	skyMesh           *graphics.Mesh
	registered        map[reflect.Type]struct{}
	views             map[ecs.Entity]*renderView3D
	meshKeys          map[*graphics.Mesh]uint32
	white             *graphics.Texture
	fxaaMesh          *graphics.Mesh
	recentMaterials   [2]*materialSnapshot3D
	materials         []material3DReader
	lights            []extractedLight3D
	viewOrder         []ecs.Entity
	snapshotBlocks    [][]meshSnapshot3D
	materialSlots     []*materialSnapshot3D
	materialCount     int
	materialRetention reuse.Retention
	candidateRevision uint64
	meshKeyRetention  reuse.MapRetention
	snapshotRetention reuse.Retention
	previousSnapshots int
	snapshotCount     int
	preparation       uint64
	extraction        uint64
	ambient           [4]float32
}

type extractedMeshes3DScratch struct{}
type preparedMeshHandles3DScratch struct{}
type preparedShaderHandles3DScratch struct{}
type preparedTextureHandles3DScratch struct{}

type resourceHandle3D interface {
	render.MeshHandle | render.MeshShaderHandle | render.TextureHandle
}

type renderResource3D[H resourceHandle3D] interface {
	comparable
	RenderHandleFor(*render.Device) (H, error)
}

func prepareRenderResource3D[A renderResource3D[H], H resourceHandle3D](cache map[A]H, resource A, device *render.Device) (H, error) {
	if handle, ok := cache[resource]; ok {
		return handle, nil
	}
	handle, err := resource.RenderHandleFor(device)
	if err != nil {
		return handle, err
	}
	cache[resource] = handle
	return handle, nil
}

// NewWorld creates renderer-owned storage with the built-in standard material.
// Register installs this resource automatically when it is absent.
func NewWorld() *World {
	state := &World{
		white:      graphics.CreateTextureByColor(graphics.White),
		views:      make(map[ecs.Entity]*renderView3D),
		lights:     make([]extractedLight3D, 0, render.MaxMeshLights),
		registered: make(map[reflect.Type]struct{}),
	}
	state.RegisterMaterial[graphics.StandardMaterial]()
	return state
}

// Dispose releases render-owned view caches. Scene meshes and camera targets
// remain owned by their respective assets and callers.
func (state *World) Dispose() error {
	if state == nil {
		return nil
	}
	var first error
	for _, view := range state.views {
		if err := disposeViewTargets3D(view); err != nil && first == nil {
			first = err
		}
	}
	for _, mesh := range [...]*graphics.Mesh{state.skyMesh, state.groundMesh, state.fxaaMesh} {
		if mesh != nil {
			if err := mesh.Dispose(); err != nil && first == nil {
				first = err
			}
		}
	}
	clear(state.views)
	state.snapshotBlocks = nil
	state.materialSlots, state.recentMaterials, state.materialCount = nil, [2]*materialSnapshot3D{}, 0
	state.snapshotCount, state.previousSnapshots = 0, 0
	state.meshKeys = nil
	state.viewOrder = state.viewOrder[:0]

	state.skyMesh, state.groundMesh = nil, nil
	state.fxaaMesh = nil
	return first
}

// RegisterMaterial enables extraction of Material[T] components. Like
// Bevy's MaterialPlugin<T>, each custom material type is registered once.
func (state *World) RegisterMaterial[T graphics.Material3D]() {
	typ := reflect.TypeFor[T]()
	if _, ok := state.registered[typ]; ok {
		return
	}
	state.registered[typ] = struct{}{}
	state.materials = append(state.materials, readMaterial3D[T])
}

func readMaterial3D[T graphics.Material3D](world *ecs.World, entity ecs.Entity, slot int) (graphics.Material3DData, bool) {
	component := world.GetRef[Material[T]](entity)
	if component != nil {
		if slot >= 0 && slot < len(component.Materials) {
			return component.Materials[slot].Material3D(), true
		}
		if component.Material != nil {
			return (*component.Material).Material3D(), true
		}
	}
	return graphics.Material3DData{}, false
}

func (state *World) materialFor(world *ecs.World, entity ecs.Entity, slot int) graphics.Material3DData {
	return state.readMaterial(world, entity, slot, world.GetRef[scene.Shader[graphics.MeshShader]](entity))
}

func (state *World) readMaterial(world *ecs.World, entity ecs.Entity, slot int, shader *scene.Shader[graphics.MeshShader]) graphics.Material3DData {
	readers := []material3DReader{readMaterial3D[graphics.StandardMaterial]}
	if state != nil {
		readers = state.materials
	}
	var result graphics.Material3DData
	var found bool
	for index := len(readers) - 1; index >= 0; index-- {
		if result, found = readers[index](world, entity, slot); found {
			break
		}
	}
	if !found {
		result = graphics.NewStandardMaterial(graphics.White).Material3D()
	}
	if shader != nil {
		result.Shader, result.Custom = shader.Program, shader.Custom
	}
	return result
}

func (state *World) viewFor(entity ecs.Entity) *renderView3D {
	view := state.views[entity]
	if view == nil {
		view = &renderView3D{
			geometry: make(map[meshGeometryKey3D]meshGeometry3D),
		}
		state.views[entity] = view
	}
	return view
}

// ExtractSystem consumes the current camera snapshot. Schedule it after scene.ExtractCamerasSystem.
func ExtractSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "extract_render_3d"
	}
	return ecs.SystemConfig{Name: name, System: extractRender3D}
}

// PrepareSystem prepares GPU resources and queues main-view
// meshes into opaque and transparent phases in the same traversal.
func PrepareSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "prepare_render_resources_3d"
	}
	return ecs.SystemConfig{Name: name, System: prepareRenderResources3D}
}

func SortSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "sort_render_phases_3d"
	}
	return ecs.SystemConfig{Name: name, System: sortRenderPhases3D}
}

// WorldFor returns the world's 3D render state, creating it on first use.
func WorldFor(world *ecs.World) *World {
	state, ok := world.GetResource[*World]()
	if ok && state != nil {
		return state
	}
	state = NewWorld()
	world.InsertResource(state)
	return state
}

func extractRender3D(context *ecs.SystemContext) (err error) {
	world := context.World
	state := WorldFor(world)
	defer func() {
		if err != nil {
			for _, view := range state.views {
				view.releaseUnusedExtracted()
			}
		}
	}()
	state.viewOrder = state.viewOrder[:0]
	state.extraction++
	state.previousSnapshots, state.snapshotCount = state.snapshotCount, 0
	state.materialCount, state.recentMaterials = 0, [2]*materialSnapshot3D{}
	state.meshKeys = state.meshKeyRetention.Trim(state.meshKeys, 64)
	clear(state.meshKeys)
	if state.meshKeys == nil {
		state.meshKeys = make(map[*graphics.Mesh]uint32)
	}
	defer state.releaseSnapshots()
	renderState, _ := world.GetResource[*scene.RenderWorld]()
	if renderState == nil {
		return errors.New("render3d: camera renderer has not been registered")
	}

	cameras := renderState.Cameras
	for len(cameras) > 0 && cameras[0].Pipeline != scene.CameraPipeline3D {
		cameras = cameras[1:]
	}
	state.lights = state.lights[:0]
	if len(cameras) == 0 {
		return state.releaseUnusedViews()
	}

	visibilityBinding := world.BindComponent[scene.Visibility]()
	shaders := world.BindComponent[scene.Shader[graphics.MeshShader]]()
	ambient := NewAmbientLight()
	if value, ok := world.GetResource[*AmbientLight](); ok && value != nil {
		ambient = value
	}
	state.ambient = [4]float32{ambient.Color.R * ambient.Brightness, ambient.Color.G * ambient.Brightness, ambient.Color.B * ambient.Brightness, 1}
	state.lights = append(state.lights, extractedLight3D{Light3D: render.Light3D{Kind: render.Light3DAmbient, Color: state.ambient}})
	for entity, access := range world.Query2[AmbientLight, scene.GlobalTransform]().All {
		light := access.A.Get()

		if visibility, ok := visibilityBinding.Get(world.Row(entity)); ok && !visibility.Visible {
			continue
		}
		color := [4]float32{light.Color.R * light.Brightness, light.Color.G * light.Brightness, light.Color.B * light.Brightness, 1}
		layer := scene.LayerForEntity(world, entity)
		if layer.ID == 0 {
			state.ambient, state.lights[0].Color = color, color
		} else {
			state.lights = append(state.lights, extractedLight3D{entity: entity, scene: layer.ID, Light3D: render.Light3D{Kind: render.Light3DAmbient, Color: color}})
		}
	}
	for entity, access := range world.Query2[DirectionalLight, scene.GlobalTransform]().All {
		light := access.A.Get()
		transform := access.B.Get()

		if light.Validate() != nil {
			continue
		}
		if visibility, ok := visibilityBinding.Get(world.Row(entity)); ok && !visibility.Visible {
			continue
		}
		direction := transform.Matrix.Mul4x1(mgl32.Vec4{0, 0, -1, 0}).Vec3().Normalize()
		strength := light.Illuminance
		directionalColor := [4]float32{light.Color.R * strength, light.Color.G * strength, light.Color.B * strength, 1}
		state.lights = append(state.lights, extractedLight3D{entity: entity, scene: scene.LayerForEntity(world, entity).ID, layers: scene.LayersForEntity(world, entity), shadows: extractedShadowLight3D{directional: light.Shadows}, Light3D: render.Light3D{Kind: render.Light3DDirectional,
			PositionDirection: [4]float32{direction.X(), direction.Y(), direction.Z(), 0},
			Direction:         [4]float32{direction.X(), direction.Y(), direction.Z(), 0},
			Color:             directionalColor, Params: [4]float32{0, strength}}})
	}
	state.extractLocalLights[PointLight](world)
	state.extractLocalLights[SpotLight](world)
	state.extractLocalLights[AreaLight](world)

	meshScratch := world.FrameScratch[extractedMeshes3DScratch, extractedMeshCandidate3D]()
	// A structural change invalidates marker components and table rows.
	// Layer and parent writes can also change inherited routing in place.
	revision := world.StructureVersion()
	for _, t := range [...]ecs.ComponentType{ecs.Type[scene.SceneLayer](), ecs.Type[scene.RenderLayers](), ecs.Type[scene.Parent]()} {
		value, _ := t.ValueRevision(world)
		revision += value
	}
	reuseCandidates := state.candidateRevision == revision
	state.candidateRevision = 0
	var deformationErr error
	for entity, access := range world.Query2[Mesh, scene.GlobalTransform]().All {
		mesh := access.A.Get()
		transform := access.B.Get()

		if mesh.Mesh == nil || len(mesh.Mesh.Vertices) == 0 || len(mesh.Mesh.Indices) == 0 {
			continue
		}
		if visibility, ok := visibilityBinding.Get(world.Row(entity)); ok && !visibility.Visible {
			continue
		}
		// Check the row identity even with unchanged revisions: query scopes
		// and visibility can change the compacted order.
		if n := len(meshScratch.Values); reuseCandidates && n < cap(meshScratch.Values) {
			prev := &meshScratch.Values[:n+1][n]
			if prev.entity == entity && prev.mesh == mesh.Mesh && prev.deformation == nil {
				prev.first, prev.count = -1, max(1, len(mesh.Mesh.Submeshes))
				if prev.transform != transform.Matrix || prev.localBounds != mesh.Mesh.Bounds {
					prev.transform, prev.localBounds = transform.Matrix, mesh.Mesh.Bounds
					prev.worldBounds = worldSphere3D(&prev.transform, prev.localBounds)
				}
				meshScratch.Values = meshScratch.Values[:n+1]
				continue
			}
		}
		deformation := world.GetRef[Deformation](entity)
		customShader := false
		deformed := deformation != nil && (len(mesh.Mesh.Skin) != 0 || len(mesh.Mesh.MorphTargets) != 0)
		if deformed {
			customShader = state.materialFor(world, entity, -1).Shader != nil
		}
		for _, part := range mesh.Mesh.Submeshes {
			if part.Node >= 0 && deformation != nil && len(deformation.NodeMatrices) != 0 && int(part.Node) >= len(deformation.NodeMatrices) {
				return errors.New("ecs: submesh node " + strconv.Itoa(int(part.Node)) + " exceeds deformation nodes")
			}
			if deformed && !customShader {
				customShader = state.materialFor(world, entity, int(part.Material)).Shader != nil
			}
		}
		_, noShadow := world.Get[NoShadow](entity)
		_, noOcclusion := world.Get[NoAmbientOcclusion](entity)
		_, noReflection := world.Get[NoScreenReflection](entity)
		meshScratch.Values = append(meshScratch.Values, extractedMeshCandidate3D{
			entity: entity, scene: scene.LayerForEntity(world, entity).ID,
			mesh: mesh.Mesh, layers: scene.LayersForEntity(world, entity), deformation: deformation,
			transform: transform.Matrix, localBounds: mesh.Mesh.Bounds, worldBounds: worldSphere3D(&transform.Matrix, mesh.Mesh.Bounds),
			customShader: customShader, first: -1, count: max(1, len(mesh.Mesh.Submeshes)),
			noShadow: noShadow, noOcclusion: noOcclusion, noReflection: noReflection,
		})
	}
	state.candidateRevision = revision
	meshScratch.ReleaseUnused()
	for _, camera := range cameras {
		if camera.Pipeline != scene.CameraPipeline3D {
			continue
		}
		view := state.viewFor(camera.Entity)
		view.extraction = state.extraction
		view.resetExtracted()
		viewport := camera.Camera.ResolvedViewport()
		local := camera.Camera.ClipFromWorld(camera.Transform, camera.Projection)
		projection := local
		// Offscreen draws use a GPU viewport. Swapchain draws use a clip rect.
		if camera.Target == nil {
			projection = camera.PlaceInOutput(local)
		}
		view.frame = render.NewRenderView(extractedView3D{
			viewProjection: projection, screenProjection: local,
			position: camera.Transform.Matrix.Col(3).Vec3(), viewport: viewport,
		})
		if camera.Projection.Kind == scene.ProjectionOrthographic {
			p := camera.Projection.Orthographic
			p.Update(viewport.Width, viewport.Height)
			view.frame.Camera.skyScale = max(p.Area.MaxX-p.Area.MinX, p.Area.MaxY-p.Area.MinY) * 2
			view.frame.Camera.skyDirection = camera.Transform.Matrix.Col(2).Vec3().Mul(-1).Normalize()
		}
		view.frame.Target = camera.Target
		view.frame.Viewport = render.Rect{X: int32(viewport.X), Y: int32(viewport.Y), Width: int32(viewport.Width), Height: int32(viewport.Height)}
		view.frame.Mode = camera.ViewMode
		view.frame.Clear = render.RenderTargetClear{
			Color: render.Color(camera.Camera.ClearColor), Depth: camera.DepthClear,
			ClearColor: camera.Camera.Clear, ClearDepth: true,
		}
		if err := setupViewLighting3D(world, state, view, camera.Entity); err != nil {
			return err
		}
		_, gpuDeformation := graphics.DeviceFor(world).Driver().(render.MeshGPUDeformationDriver)
		gpuDeformation = gpuDeformation && view.frame.Mode != render.RenderViewPicking
		for baseIndex := range meshScratch.Values {
			base := &meshScratch.Values[baseIndex]
			if camera.Scene.ID != 0 && base.scene != 0 && camera.Scene.ID != base.scene {
				continue
			}
			if !camera.RenderLayers.Intersects(base.layers) {
				continue
			}
			bounds := base.worldBounds
			var vertices []render.Vertex3D
			if deformation := base.deformation; deformation != nil && (len(base.mesh.Skin) != 0 || len(base.mesh.MorphTargets) != 0) {
				needsCPU := !gpuDeformation || base.customShader
				if needsCPU {
					if !base.cpuReady {
						// CPU fallback is the only extraction path that writes geometry.
						deformation = world.GetMut[Deformation](base.entity)
						deformation.vertices, deformationErr = base.mesh.DeformVertices(deformation.vertices, deformation.MorphWeights, deformation.JointMatrices)
						if deformationErr != nil {
							break
						}
						base.cpuVertices = deformation.vertices
						base.localBounds = meshVertexBounds3D(base.cpuVertices)
						base.cpuBounds = worldSphere3D(&base.transform, base.localBounds)
						base.cpuReady = true
					}
					vertices = base.cpuVertices
					bounds = base.cpuBounds
				}
			}
			gpuDeformed := base.deformation != nil && len(vertices) == 0 && (len(base.mesh.Skin) != 0 || len(base.mesh.MorphTargets) != 0)
			for partIndex := 0; partIndex < base.count; partIndex++ {
				sphere := bounds
				if base.deformation != nil && len(base.deformation.NodeMatrices) != 0 && len(base.mesh.Submeshes) != 0 && base.mesh.Submeshes[partIndex].Node >= 0 {
					transform := base.partTransform(partIndex)
					local := base.mesh.Bounds
					if len(vertices) != 0 {
						local = base.localBounds
					}
					sphere = worldSphere3D(&transform, local)
				}
				position := sphere.Center
				visible := gpuDeformed || view.frustum.containsSphere(position, sphere.Radius)
				var shadows uint32
				if view.shadowActive && !base.noShadow {
					for index, shadow := range view.shadow.views[:view.shadow.count] {
						if gpuDeformed || shadow.frustum.containsSphere(position, sphere.Radius) {
							shadows |= 1 << index
						}
					}
				}
				if !visible && shadows == 0 {
					continue
				}
				if base.first < 0 {
					state.captureMesh(world, base, shaders.Access(world.Row(base.entity)).Ref())
				}
				snapshot := state.snapshotAt(base.first + partIndex)
				delta := position.Sub(view.frame.Camera.position)
				item := extractedMesh3D{meshSnapshot3D: snapshot, distance: delta.Dot(delta), vertices: vertices}
				if visible {
					view.extracted = append(view.extracted, item)
				}
				material := &snapshot.material
				if shadows != 0 && material.AlphaMode != graphics.AlphaBlend && !material.Surface.Unlit && material.Shader == nil {
					for index, shadow := range view.shadow.views[:view.shadow.count] {
						if shadows&(1<<index) != 0 {
							shadow.extracted = append(shadow.extracted, item)
						}
					}
				}
			}
		}
		if deformationErr != nil {
			return errutil.Wrap("ecs: deform 3D mesh: ", deformationErr)
		}
		state.viewOrder = append(state.viewOrder, camera.Entity)
	}
	return state.releaseUnusedViews()
}

func (state *World) releaseUnusedViews() error {
	for entity, view := range state.views {
		view.releaseUnusedExtracted()
		if view.extraction != state.extraction {
			if err := disposeViewTargets3D(view); err != nil {
				return err
			}
			delete(state.views, entity)
		}
	}
	return nil
}

func prepareRenderResources3D(context *ecs.SystemContext) (err error) {
	state := WorldFor(context.World)
	state.preparation++
	// A failed preparation must not leave partially queued views available.
	defer func() {
		if err != nil {
			for _, entity := range state.viewOrder {
				view := state.views[entity]
				view.opaque.items, view.transparent.items = nil, nil
			}
		}
	}()
	if len(state.viewOrder) == 0 {
		return nil
	}
	meshHandles := context.World.FrameScratchMap[preparedMeshHandles3DScratch, *graphics.Mesh, render.MeshHandle]()
	shaderHandles := context.World.FrameScratchMap[preparedShaderHandles3DScratch, *graphics.MeshShader, render.MeshShaderHandle]()
	textureHandles := context.World.FrameScratchMap[preparedTextureHandles3DScratch, *graphics.Texture, render.TextureHandle]()
	defer func() {
		clear(meshHandles)
		clear(shaderHandles)
		clear(textureHandles)
	}()
	device := graphics.DeviceFor(context.World)
	whiteHandle, err := prepareRenderResource3D(textureHandles, state.white, device)
	if err != nil {
		return err
	}
	for _, entity := range state.viewOrder {
		main := state.views[entity]
		viewCount := 1
		if main.shadowActive {
			viewCount += main.shadow.count
		}
		for viewIndex := 0; viewIndex < viewCount; viewIndex++ {
			view := main
			if viewIndex > 0 {
				view = main.shadow.views[viewIndex-1]
			}
			opaqueCount := 0
			for index := range view.extracted {
				item := &view.extracted[index]
				slot := item.materialSnapshot3D
				if slot.prepared != state.preparation {
					material := &slot.material
					slot.surfaceTextureFlags = 0
					for textureIndex, texture := range material.Surface.Textures() {
						slot.surfaceTextures[textureIndex] = render.TextureHandle{}
						if texture != nil {
							slot.surfaceTextureFlags |= render.MeshSurfaceTextureFlag(textureIndex)
							slot.surfaceTextures[textureIndex], err = prepareRenderResource3D(textureHandles, texture, device)
							if err != nil {
								return errutil.Wrap("ecs: prepare surface texture: ", err)
							}
						}
					}
					if material.Shader != nil {
						slot.shaderHandle, err = prepareRenderResource3D(shaderHandles, material.Shader, device)
						if err != nil {
							return errutil.Wrap("ecs: prepare 3D material shader: ", err)
						}
					} else {
						slot.shaderHandle = render.MeshShaderHandle{}
					}
					slot.textureHandle = whiteHandle
					if material.BaseColorTexture != nil {
						slot.textureHandle, err = prepareRenderResource3D(textureHandles, material.BaseColorTexture, device)
						if err != nil {
							return errutil.Wrap("ecs: prepare 3D material texture: ", err)
						}
					}
					slot.normalTextureHandle = render.TextureHandle{}
					if material.NormalTexture != nil {
						slot.normalTextureHandle, err = prepareRenderResource3D(textureHandles, material.NormalTexture, device)
						if err != nil {
							return errutil.Wrap("ecs: prepare 3D normal texture: ", err)
						}
					}
					slot.metallicRoughnessTextureHandle = render.TextureHandle{}
					if material.MetallicRoughnessTexture != nil {
						slot.metallicRoughnessTextureHandle, err = prepareRenderResource3D(textureHandles, material.MetallicRoughnessTexture, device)
						if err != nil {
							return errutil.Wrap("ecs: prepare 3D metallic roughness texture: ", err)
						}
					}
					slot.prepared = state.preparation
				}
				// A CPU picking view can visit the shared snapshot before a GPU view.
				if len(item.vertices) == 0 && item.meshPrepared != state.preparation {
					item.meshHandle, err = prepareRenderResource3D(meshHandles, item.mesh, device)
					if err != nil {
						return errutil.Wrap("ecs: prepare 3D mesh: ", err)
					}
					item.meshPrepared = state.preparation
				}
				// Partition prepared snapshots in place. The two phases borrow
				// disjoint ranges instead of retaining duplicate material records.
				if view == main && (view.frame.Mode == render.RenderViewPicking || item.material.AlphaMode != graphics.AlphaBlend) {
					if opaqueCount != index {
						view.extracted[opaqueCount], view.extracted[index] = *item, view.extracted[opaqueCount]
					}
					opaqueCount++
				}
			}
			if view == main {
				view.opaque.items = view.extracted[:opaqueCount:opaqueCount]
				view.transparent.items = view.extracted[opaqueCount:len(view.extracted):len(view.extracted)]
			}
		}
	}
	return nil
}

func sortRenderPhases3D(context *ecs.SystemContext) error {
	state := WorldFor(context.World)
	for _, entity := range state.viewOrder {
		view := state.views[entity]
		smallsort.SortFunc(view.opaque.items, compareOpaque3D)
		smallsort.SortFunc(view.transparent.items, func(a, b extractedMesh3D) int {
			if a.distance > b.distance {
				return -1
			}
			if a.distance < b.distance {
				return 1
			}
			return cmp.Compare(a.entity, b.entity)
		})
	}
	return nil
}

func compareOpaque3D(a, b extractedMesh3D) int {
	if aKey, bKey := a.material.Shader.BatchKey(), b.material.Shader.BatchKey(); aKey != bKey {
		if aKey < bKey {
			return -1
		}
		return 1
	}
	if aKey, bKey := a.material.BaseColorTexture.BatchKey(), b.material.BaseColorTexture.BatchKey(); aKey != bKey {
		if aKey < bKey {
			return -1
		}
		return 1
	}
	if aKey, bKey := a.material.NormalTexture.BatchKey(), b.material.NormalTexture.BatchKey(); aKey != bKey {
		if aKey < bKey {
			return -1
		}
		return 1
	}
	if aKey, bKey := a.material.MetallicRoughnessTexture.BatchKey(), b.material.MetallicRoughnessTexture.BatchKey(); aKey != bKey {
		if aKey < bKey {
			return -1
		}
		return 1
	}
	if a.meshKey != b.meshKey {
		if a.meshKey < b.meshKey {
			return -1
		}
		return 1
	}
	if a.firstIndex != b.firstIndex {
		return cmp.Compare(a.firstIndex, b.firstIndex)
	}
	return cmp.Compare(a.entity, b.entity)
}

func render3DView(c *graphics.Canvas2D, state *World, view *renderView3D) error {
	if c == nil || state == nil || view == nil {
		return nil
	}
	if view.shadowActive {
		for _, shadow := range view.shadow.views[:view.shadow.count] {
			shadow.opaque.items = shadow.extracted
			if err := render3DView(c, state, shadow); err != nil {
				return err
			}
		}
		texture, err := view.shadow.target.DepthTextureFor(c.Device())
		if err != nil {
			return err
		}
		view.lighting.ShadowTexture = texture
	}
	if view.occlusionActive {
		if err := renderViewSSAO3D(c, state, view); err != nil {
			return err
		}
	}
	if view.reflectionActive {
		if err := renderViewSSR3D(c, state, view); err != nil {
			return err
		}
	}
	viewport := view.frame.Camera.viewport
	if view.frame.Mode == render.RenderViewPicking {
		if view.frame.Target == nil {
			return errors.New("ecs: 3D picking view requires a render target")
		}
		descriptor := view.frame.Target.Descriptor()
		if descriptor.ColorFormat != render.RenderTargetUint32 || !descriptor.Depth {
			return errors.New("ecs: 3D picking view requires an R32Uint target with depth")
		}
	}
	if view.frame.Target == nil {
		c.PushClipRect(viewport.X, viewport.Y, viewport.Width, viewport.Height)
		defer c.PopClipRect()
	}
	view.instances = view.instances[:0]
	view.draws = view.draws[:0]
	view.vertices = view.vertices[:0]
	view.indices = view.indices[:0]
	previousDeformations := len(view.deformations)
	view.deformations = view.deformations[:0]
	defer func() {
		view.instanceRetention.Record(len(view.instances))
		view.drawRetention.Record(len(view.draws))
		view.vertexRetention.Record(len(view.vertices))
		view.indexRetention.Record(len(view.indices))
		view.deformRetention.Record(len(view.deformations))
		if len(view.deformations) < previousDeformations {
			clear(view.deformations[len(view.deformations):previousDeformations])
		}
	}()
	view.geometry = view.geometryRetention.Trim(view.geometry, 64)
	clear(view.geometry)
	picking := view.frame.Mode == render.RenderViewPicking
	if !picking && view.environment.Atlas != nil {
		var err error
		view.lighting.EnvironmentTexture, err = view.environment.Atlas.RenderHandleFor(c.Device())
		if err != nil {
			return err
		}
	}
	pass := view.lighting.Params[1]
	if !picking && !view.reflectionActive && (pass == render.MeshPassLit || pass == render.MeshPassReflectionCapture || pass == render.MeshPassReflectionResolve) && view.environment.Background && (view.environment.Panorama != nil || view.environment.Atlas != nil || view.environment.Sky != nil) {
		if err := appendSky3D(state, view, c.Device()); err != nil {
			return err
		}
	}
	if !picking && !view.reflectionActive && view.ground.Size > 0 {
		if err := appendGround3D(state, view, c.Device()); err != nil {
			return err
		}
	}
	view.appendPhase(view.opaque.items, picking)
	view.appendPhase(view.transparent.items, picking)
	if len(view.draws) == 0 && view.frame.Target == nil {
		return nil
	}
	batch := render.MeshBatch3D{
		Lighting:       view.lighting,
		ViewProjection: [16]float32(view.frame.Camera.viewProjection),
		CameraPosition: [4]float32{view.frame.Camera.position.X(), view.frame.Camera.position.Y(), view.frame.Camera.position.Z(), 1},
		AmbientLight:   view.ambient,
		Lights:         view.lights,
		Vertices:       view.vertices,
		Indices:        view.indices,
		Instances:      view.instances,
		Draws:          view.draws,
		Deformations:   view.deformations,
	}
	if view.frame.Camera.skyScale > 0 {
		batch.CameraPosition[3] = -1
	}
	if view.frame.Target != nil {
		if picking {
			return c.DrawMeshPickingTo(view.frame.Target, view.frame.Viewport, view.frame.Clear, batch)
		}
		clear := view.frame.Clear
		if view.reflectionActive {
			clear = render.RenderTargetClear{}
		}
		return c.DrawMeshesTo(view.frame.Target, view.frame.Viewport, clear, batch)
	}
	return c.DrawMeshes(batch)
}

func (view *renderView3D) appendPhase(items []extractedMesh3D, picking bool) {
	pass := view.lighting.Params[1]
	for _, item := range items {
		material := &item.material
		if pass == render.MeshPassOcclusionDepth && (item.noOcclusion || material.Surface.Unlit || material.Shader != nil || material.AlphaMode == graphics.AlphaBlend) {
			continue
		}
		if view.reflectionActive && material.Shader == nil && material.AlphaMode != graphics.AlphaBlend || pass == render.MeshPassReflectionResolve && material.Shader != nil {
			continue
		}
		if pass >= render.MeshPassReflectionCapture && material.AlphaMode == graphics.AlphaBlend {
			continue
		}
		shader := item.shaderHandle
		customShader := material.Shader != nil
		if pass == render.MeshPassReflectionCapture || pass == render.MeshPassReflectionDepth || pass == render.MeshPassReflectionOcclusion {
			// Custom stages cannot encode radiance or depth. Their standard
			// geometry blocks rays, with an invalid color for IBL fallback.
			customShader = false
			shader = render.MeshShaderHandle{}
		}
		uv := [4]float32{1, 1, 0, 0}
		if material.BaseColorTexture != nil {
			texture := material.BaseColorTexture
			uv = [4]float32{texture.MaxU, texture.MaxV, texture.U, texture.V}
		}
		materialMode := float32(material.AlphaMode)
		if material.NormalTexture != nil {
			materialMode += 4
		}
		if material.MetallicRoughnessTexture != nil {
			materialMode += 8
		}
		materialMode += float32(item.surfaceTextureFlags)
		if material.Surface.Unlit {
			materialMode += 256
		}
		if item.noOcclusion {
			materialMode += 32768
		}
		if item.noReflection {
			materialMode += render.MeshFlagNoReflection
		}
		if material.Surface.DoubleSided {
			materialMode += 512
		}
		if item.transform.Col(0).Vec3().Cross(item.transform.Col(1).Vec3()).Dot(item.transform.Col(2).Vec3()) < 0 {
			materialMode += 1024
		}
		if item.noShadow {
			materialMode += 4096
		}
		custom := material.Custom
		if !customShader {
			s := &material.Surface
			sinRotation, cosRotation := float64(0), float64(1)
			if s.AnisotropyStrength > 0 {
				sinRotation, cosRotation = math.Sincos(float64(s.AnisotropyRotation))
			}
			custom[0] = [4]float32{s.NormalScale, s.OcclusionStrength, s.SpecularFactor, s.ClearcoatFactor}
			custom[1] = [4]float32{s.SpecularColor.R, s.SpecularColor.G, s.SpecularColor.B, s.ClearcoatRoughness}
			custom[2] = [4]float32{s.SheenColor.R, s.SheenColor.G, s.SheenColor.B, s.SheenRoughness}
			custom[3] = [4]float32{s.AnisotropyStrength, float32(cosRotation), float32(sinRotation), s.ClearcoatNormalScale}
		}
		metallic := min(max(material.Metallic, 0), 1)
		roughness := min(max(material.PerceptualRoughness, 0.045), 1)
		instance := render.Instance3D{
			Model:            [16]float32(item.transform),
			BaseColor:        [4]float32{material.BaseColor.R, material.BaseColor.G, material.BaseColor.B, material.BaseColor.A},
			EmissiveMetallic: [4]float32{material.Emissive.R * material.EmissiveStrength, material.Emissive.G * material.EmissiveStrength, material.Emissive.B * material.EmissiveStrength, metallic},
			Material:         [4]float32{roughness, material.IOR, material.AlphaCutoff, materialMode},
			UVTransform:      uv,
			Custom:           custom,
		}
		if item.material.Shader != nil && pass == render.MeshPassReflectionCapture {
			instance.Material[1] = -1
		}
		if picking {
			instance.Custom = [4][4]float32{}
			instance.SetPickingID(item.entity.PickingID())
		}
		view.instances = append(view.instances, instance)
		draw := render.MeshDraw3D{
			SurfaceTextures:          item.surfaceTextures,
			Mesh:                     item.meshHandle,
			Shader:                   shader,
			Texture:                  item.textureHandle,
			NormalTexture:            item.normalTextureHandle,
			MetallicRoughnessTexture: item.metallicRoughnessTextureHandle,
			FirstIndex:               item.firstIndex,
			IndexCount:               item.indexCount,
			BaseVertex:               0,
			FirstInstance:            uint32(len(view.instances) - 1),
			InstanceCount:            1,
			AlphaMode:                uint32(material.AlphaMode),
		}
		key := meshGeometryKey3D{mesh: item.mesh, deformation: item.deformation}
		if item.deformation != nil && len(item.vertices) == 0 && (len(item.mesh.Skin) != 0 || len(item.mesh.MorphTargets) != 0) {
			geometry := view.geometry[key]
			if geometry.deformationIndex == 0 {
				view.deformations = append(view.deformations, render.MeshDeformationData{
					Mesh: item.meshHandle, JointMatrices: item.deformation.JointMatrices,
					MorphWeights: item.deformation.MorphWeights,
				})
				geometry.deformationIndex = uint32(len(view.deformations))
				view.geometry[key] = geometry
			}
			draw.DeformationIndex = geometry.deformationIndex
		}
		if len(item.vertices) != 0 {
			draw.Mesh = render.MeshHandle{}
			geometry := view.geometry[key]
			if !geometry.cpu {
				vertexBase := uint32(len(view.vertices))
				geometry.firstIndex, geometry.cpu = uint32(len(view.indices)), true
				view.vertices = append(view.vertices, item.vertices...)
				for _, index := range item.mesh.Indices {
					view.indices = append(view.indices, vertexBase+index)
				}
				view.geometry[key] = geometry
			}
			draw.FirstIndex += geometry.firstIndex
		}
		if len(view.draws) != 0 {
			previous := &view.draws[len(view.draws)-1]
			if previous.Mesh == draw.Mesh && previous.Shader == draw.Shader && previous.Texture == draw.Texture && previous.NormalTexture == draw.NormalTexture &&
				previous.MetallicRoughnessTexture == draw.MetallicRoughnessTexture && previous.SurfaceTextures == draw.SurfaceTextures &&
				previous.FirstIndex == draw.FirstIndex && previous.IndexCount == draw.IndexCount &&
				previous.BaseVertex == draw.BaseVertex && (previous.AlphaMode == uint32(graphics.AlphaBlend)) == (draw.AlphaMode == uint32(graphics.AlphaBlend)) &&
				previous.BlendMode == draw.BlendMode && previous.DeformationIndex == draw.DeformationIndex && previous.FirstInstance+previous.InstanceCount == draw.FirstInstance {
				previous.InstanceCount++
				continue
			}
		}
		view.draws = append(view.draws, draw)
	}
}

func worldSphere3D(transform *mgl32.Mat4, local graphics.BoundingSphere) graphics.BoundingSphere {
	// Only the longest basis vector contributes to the radius.
	var squared float32
	for i := 0; i < 12; i += 4 {
		x, y, z := transform[i], transform[i+1], transform[i+2]
		squared = max(squared, x*x+y*y+z*z)
	}
	scale := float32(math.Sqrt(float64(squared)))
	return graphics.BoundingSphere{Center: transform.Mul4x1(local.Center.Vec4(1)).Vec3(), Radius: local.Radius * scale}
}

func meshVertexBounds3D(vertices []render.Vertex3D) graphics.BoundingSphere {
	if len(vertices) == 0 {
		return graphics.BoundingSphere{}
	}
	center := mgl32.Vec3{}
	for _, vertex := range vertices {
		center = center.Add(mgl32.Vec3(vertex.Position))
	}
	center = center.Mul(1 / float32(len(vertices)))
	radiusSquared := float32(0)
	for _, vertex := range vertices {
		delta := mgl32.Vec3(vertex.Position).Sub(center)
		radiusSquared = max(radiusSquared, delta.Dot(delta))
	}
	return graphics.BoundingSphere{Center: center, Radius: float32(math.Sqrt(float64(radiusSquared)))}
}

type frustum3D struct {
	planes  [6]mgl32.Vec4
	lengths [6]float32
}

func newFrustum3D(clipFromWorld mgl32.Mat4) frustum3D {
	rows := [4]mgl32.Vec4{
		{clipFromWorld[0], clipFromWorld[4], clipFromWorld[8], clipFromWorld[12]},
		{clipFromWorld[1], clipFromWorld[5], clipFromWorld[9], clipFromWorld[13]},
		{clipFromWorld[2], clipFromWorld[6], clipFromWorld[10], clipFromWorld[14]},
		{clipFromWorld[3], clipFromWorld[7], clipFromWorld[11], clipFromWorld[15]},
	}
	frustum := frustum3D{planes: [6]mgl32.Vec4{
		rows[3].Add(rows[0]), rows[3].Sub(rows[0]),
		rows[3].Add(rows[1]), rows[3].Sub(rows[1]),
		rows[2], rows[3].Sub(rows[2]),
	}}
	for i, plane := range frustum.planes {
		frustum.lengths[i] = plane.Vec3().Len()
	}
	return frustum
}

func (frustum *frustum3D) containsSphere(center mgl32.Vec3, radius float32) bool {
	for i := range frustum.planes {
		plane := frustum.planes[i]
		if plane.Vec3().Dot(center)+plane.W() < -radius*frustum.lengths[i] {
			return false
		}
	}
	return true
}

func (state *World) snapshotAt(index int) *meshSnapshot3D {
	return &state.snapshotBlocks[index/64][index%64]
}
func (state *World) appendSnapshot() *meshSnapshot3D {
	if state.snapshotCount == len(state.snapshotBlocks)*64 {
		state.snapshotBlocks = append(state.snapshotBlocks, make([]meshSnapshot3D, 64))
	}
	snapshot := state.snapshotAt(state.snapshotCount)
	state.snapshotCount++
	return snapshot
}

// Two recent values also cover alternating material slots. Keep the cache
// frame-local: a caller may edit a material pointer without an ECS write.
func (state *World) captureMaterial(value graphics.Material3DData) *materialSnapshot3D {
	for _, m := range state.recentMaterials {
		if m != nil && m.material == value {
			return m
		}
	}
	i := state.materialCount
	if i == len(state.materialSlots) {
		if i < cap(state.materialSlots) {
			state.materialSlots = state.materialSlots[:i+1]
		} else {
			state.materialSlots = append(state.materialSlots, nil)
		}
	}
	m := state.materialSlots[i]
	if m == nil {
		m = new(materialSnapshot3D)
		state.materialSlots[i] = m
	}
	m.material = value
	state.recentMaterials[i&1] = m
	state.materialCount++
	return m
}

func (state *World) releaseSnapshots() {
	for _, slot := range state.materialSlots[state.materialCount:] {
		*slot = materialSnapshot3D{}
	}
	state.materialSlots = state.materialRetention.Trim(state.materialSlots[:state.materialCount], 2)
	for i := state.snapshotCount; i < state.previousSnapshots; i++ {
		*state.snapshotAt(i) = meshSnapshot3D{}
	}
	minimum := 64
	if state.snapshotCount == 0 {
		minimum = 0
	}
	target := state.snapshotRetention.TrimCapacity(len(state.snapshotBlocks)*64, state.snapshotCount, minimum)
	if target != 0 {
		blocks := 0
		if target > 0 {
			blocks = (target + 63) / 64
		}
		clear(state.snapshotBlocks[blocks:])
		state.snapshotBlocks = append([][]meshSnapshot3D(nil), state.snapshotBlocks[:blocks]...)
	}
}

// Capture one immutable payload per entity/submesh only after a camera or shadow
// needs it. Fully culled candidates retain no material snapshots.
func (state *World) meshKey(mesh *graphics.Mesh) uint32 {
	// Consecutive instances commonly share geometry. The previous snapshot
	// already has the key and belongs to this extraction.
	if state.snapshotCount != 0 {
		if previous := state.snapshotAt(state.snapshotCount - 1); previous.mesh == mesh {
			return previous.meshKey
		}
	}
	if key := state.meshKeys[mesh]; key != 0 {
		return key
	}
	key := uint32(len(state.meshKeys) + 1)
	state.meshKeys[mesh] = key
	return key
}

func (state *World) captureMesh(world *ecs.World, base *extractedMeshCandidate3D, shader *scene.Shader[graphics.MeshShader]) {
	base.first = state.snapshotCount
	meshKey := state.meshKey(base.mesh)
	for index := 0; index < base.count; index++ {
		part := graphics.Submesh{IndexCount: uint32(len(base.mesh.Indices)), Node: -1}
		slot := -1
		if len(base.mesh.Submeshes) != 0 {
			part = base.mesh.Submeshes[index]
			slot = int(part.Material)
		}
		*state.appendSnapshot() = meshSnapshot3D{
			entity: base.entity, mesh: base.mesh, meshKey: meshKey,
			materialSnapshot3D: state.captureMaterial(state.readMaterial(world, base.entity, slot, shader)), transform: base.partTransform(index),
			deformation: base.deformation, firstIndex: part.FirstIndex, indexCount: part.IndexCount,
			noShadow: base.noShadow, noOcclusion: base.noOcclusion, noReflection: base.noReflection,
		}
	}
}

func (base *extractedMeshCandidate3D) partTransform(index int) mgl32.Mat4 {
	transform := base.transform
	if len(base.mesh.Submeshes) != 0 && base.deformation != nil {
		part := base.mesh.Submeshes[index]
		if part.Node >= 0 && len(base.deformation.NodeMatrices) != 0 {
			transform = transform.Mul4(base.deformation.NodeMatrices[part.Node])
		}
	}
	return transform
}
