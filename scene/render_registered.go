package scene

import (
	"reflect"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/internal/reuse"
	"github.com/onix-engine/onix/render"
)

type renderCollector2D func(*graphics.Canvas2D, *ecs.World, *renderSnapshots2D, *renderHierarchy2DCache, []renderItem2D) []renderItem2D
type renderItemDrawer2D func(*graphics.Canvas2D, *renderItem2D, renderViewport2D)
type renderBatchDrawer2D func(*graphics.Canvas2D, *ecs.World, renderItemList2D, renderViewport2D)
type registeredCameraRenderer func(*graphics.Canvas2D, *ecs.World, *RenderWorld, *ExtractedCamera) error

type renderCollector2DKind uint8

const (
	renderCollectorSpriteTrail2D renderCollector2DKind = iota
	renderCollectorSprite2D
	renderCollectorSpriteLayers2D
	renderCollectorParticle2D
	renderCollectorTilemap2D
	renderCollectorRigby2D
	renderCollectorText2D
	renderCollectorUIVisual2D
	renderCollectorUIPaint2D
	renderCollectorUIPaintList2D
	renderCollector2DCount
)

func (state *RenderWorld) registerCollector(kind renderCollector2DKind, collect renderCollector2D) bool {
	if state.collectors2D[kind] != nil {
		return false
	}
	state.collectors2D[kind] = collect
	state.registry2D++
	return true
}

func RegisterSpriteRenderer2D(world *ecs.World) {
	state := RenderWorldFor(world)
	if !state.registerCollector(renderCollectorSprite2D, collectSprites2D) {
		return
	}
	state.collectors2D[renderCollectorUIPaint2D] = collectUIPaint2D
	if paintListsEnabled2D {
		state.collectors2D[renderCollectorUIPaintList2D] = collectUIPaintLists2D
		state.patchPaintLists2D = (*renderTree2D).patchPaintLists
	}
	state.drawers2D[renderItemSprite2D] = drawSpriteRenderItem2D
	state.drawers2D[renderItemShape2D] = drawShapeRenderItem2D
}

func RegisterTextRenderer2D(world *ecs.World) {
	RegisterTextLayout2D(world)
	state := RenderWorldFor(world)
	if !state.registerCollector(renderCollectorText2D, collectText2D) {
		return
	}
	state.drawers2D[renderItemTextLayer2D] = drawTextRenderItem2D
}

func RegisterUIRenderer2D(world *ecs.World) {
	RenderWorldFor(world).registerCollector(renderCollectorUIVisual2D, appendUIVisualRenderItems2D)
}

// Register the component change query with its collector so unused renderers
// and their ECS query instantiations can be removed by the linker.
func (state *RenderWorld) registerDynamicCollector[T any](kind renderCollector2DKind, collect renderCollector2D, drawable func(*T, *render.Device) bool) {
	if !state.registerCollector(kind, collect) {
		return
	}
	state.addDynamicInput(dynamicRetainedInput2D(drawable))
}

func RegisterSpriteTrailRenderer2D(world *ecs.World) {
	state := RenderWorldFor(world)
	state.registerDynamicCollector(renderCollectorSpriteTrail2D, collectSpriteTrails2D, func(t *SpriteTrail2D, device *render.Device) bool { return len(t.samples) != 0 })
}

func RegisterSpriteLayersRenderer2D(world *ecs.World) {
	state := RenderWorldFor(world)
	state.registerDynamicCollector(renderCollectorSpriteLayers2D, collectSpriteLayers2D, func(l *SpriteLayers2D, device *render.Device) bool {
		for i := range l.Layers {
			layer := &l.Layers[i]
			width, height := layer.Sprite.Size()
			if layer.Visible && spriteDrawable2D(&layer.Sprite, device) && width > 0 && height > 0 {
				return true
			}
		}
		return false
	})
}

func RegisterParticleRenderer2D(world *ecs.World) {
	if !effectSnapshots2D {
		panic("scene: Particle renderer requires effect snapshots")
	}
	state := RenderWorldFor(world)
	state.registerDynamicCollector(renderCollectorParticle2D, collectParticles2D, func(e *ParticleEmitter2D, device *render.Device) bool { return len(e.particles) != 0 })
	state.drawers2D[renderItemParticle2D] = drawParticleRenderItem2D
}

func RegisterTilemapRenderer2D(world *ecs.World) {
	if !effectSnapshots2D {
		panic("scene: Tilemap renderer requires effect snapshots")
	}
	state := RenderWorldFor(world)
	state.registerDynamicCollector(renderCollectorTilemap2D, collectTilemaps2D, func(t *Tilemap2D, device *render.Device) bool { return t.Alpha > 0 && t.ValidFor(device) })
	state.drawers2D[renderItemTilemap2D] = drawTilemapRenderItem2D
}

func RegisterRigby2DRenderer(world *ecs.World) {
	if !effectSnapshots2D {
		panic("scene: Rigby2D renderer requires effect snapshots")
	}
	state := RenderWorldFor(world)
	state.registerDynamicCollector(renderCollectorRigby2D, collectRigby2D, func(s *Rigby2D, device *render.Device) bool {
		return s.Player != nil && s.Player.Resource() != nil && s.Player.Alpha > 0
	})
	state.batchDrawers2D[renderItemRigby2D] = drawRigby2DBatch
}

func RegisterCameraRenderer2D(world *ecs.World) {
	RenderWorldFor(world).camera2DLayer = render2DLayer
}

// RegisterCameraRenderer binds a typed camera component to a render pipeline.
// Registration is idempotent for the same type and pipeline. Extraction borrows
// the component and stores only output settings; stable frames do not allocate.
func (state *RenderWorld) RegisterCameraRenderer[T any](pipeline CameraPipeline, describe func(*T) CameraRenderOptions, draw CameraRenderer) {
	if pipeline >= cameraPipelineCount {
		panic("scene: camera pipeline is out of range")
	}
	typ := reflect.TypeFor[T]()
	if state.cameraSettings[pipeline].typ == typ {
		return
	}
	state.cameraSettings[pipeline] = cameraSettingsReader{
		typ: typ,
		read: func(world *ecs.World, entity ecs.Entity) (CameraRenderOptions, bool) {
			component := world.GetRef[T](entity)
			if component == nil {
				return CameraRenderOptions{}, false
			}
			if describe == nil {
				return CameraRenderOptions{}, true
			}
			return describe(component), true
		},
		revision: componentValueVersion[T],
	}
	state.cameraRegistry++
	state.cameraRenderers[pipeline] = draw
}

// ExtractRender2DSystem extracts items for the renderers registered in world.
func ExtractRender2DSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "extract_render_2d"
	}
	return ecs.SystemConfig{Name: name, System: extractRender2D}
}

func extractRender2D(context *ecs.SystemContext) error {
	c := graphics.CanvasFor(context.World)
	if c == nil || context.World == nil {
		return nil
	}
	cache := context.World.ScopeValue[renderTree2D, renderTree2D]()
	state := RenderWorldFor(context.World)
	state.Items2D = cache.extract(c, context.World, state)
	state.Preparation2D = cache.stats
	return nil
}

func collectRenderSnapshots2D(c *graphics.Canvas2D, world *ecs.World, borrow bool, reserve int) []renderItem2D {
	scratch := world.FrameScratch[renderItems2DScratch, renderItem2D]()
	scratch.Values = collectRenderSnapshotsInto2D(c, world, scratch.Reserve(reserve), borrow)
	scratch.ReleaseUnused()
	return scratch.Values
}

func collectRenderSnapshotsInto2D(c *graphics.Canvas2D, world *ecs.World, items []renderItem2D, borrow bool) []renderItem2D {
	state := RenderWorldFor(world)
	snapshots := world.FrameValue[renderSnapshots2DScratch, renderSnapshots2D]()
	snapshots.reset()
	snapshots.borrow = borrow
	snapshots.readers = state.materials2D
	hierarchy := frameRenderHierarchy2DCachePtr(world)
	for _, collect := range state.collectors2D {
		if collect != nil {
			items = collect(c, world, snapshots, hierarchy, items)
		}
	}
	snapshots.readers = nil
	snapshots.sortItems(items)
	snapshots.releaseUnused()
	world.FrameValue[renderSnapshots2DScratch, reuse.Retention]().Record(snapshots.length())
	return items
}

// RenderCamerasSystem submits every registered camera pipeline in camera order.
func RenderCamerasSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "render_cameras"
	}
	return ecs.SystemConfig{Name: name, System: renderCameras}
}

func renderCameras(context *ecs.SystemContext) error {
	world := context.World
	c := graphics.CanvasFor(context.World)
	if world == nil || c == nil {
		return nil
	}
	state := RenderWorldFor(world)
	state.compositeFrame2D++
	state.Composite2D = CompositeStatistics2D{}
	defer func() {
		for key, view := range state.compositors2D {
			if view.seen != state.compositeFrame2D {
				_ = view.dispose()
				delete(state.compositors2D, key)
			}
		}
	}()
	swapchainStarted := false
	cameras := state.Cameras
	for i := range cameras {
		camera := &cameras[i]
		renderCamera := state.cameraRenderers[camera.Pipeline]
		if renderCamera == nil && state.camera2DLayer == nil {
			continue
		}
		state.opaqueBackground2D = !swapchainStarted && renderCamera == nil && camera.Pipeline == CameraPipeline2D && camera.Camera.Clear && camera.Camera.ClearColor.A == 1
		if camera.Target == nil && !swapchainStarted && camera.Camera.Clear {
			c.ClearColor(camera.Camera.ClearColor)
		}
		if camera.Target == nil {
			swapchainStarted = true
		}
		if renderCamera != nil {
			if err := renderCamera(c, world, *camera); err != nil {
				return err
			}
		}
		if state.camera2DLayer != nil {
			if err := state.camera2DLayer(c, world, state, camera); err != nil {
				return err
			}
		}
	}
	return nil
}

func render2DLayer(c *graphics.Canvas2D, world *ecs.World, state *RenderWorld, camera *ExtractedCamera) error {
	if camera.Pipeline == CameraPipeline2D {
		state.activeCamera2D = camera
	}
	cache := world.ScopeValue[renderTree2D, renderTree2D]()
	var items []uint32
	if camera.Target == nil && cache.initialized && !cache.direct && cache.shouldComposite(c) {
		budget := int64(defaultCompositeBudget2D)
		if settings, ok := world.GetResource[CompositeSettings2D](); ok && settings.MaxCacheBytes != 0 {
			budget = settings.MaxCacheBytes
		}
		key := compositeViewKey2D{camera.Entity, camera.Scene.ID}
		if state.compositors2D == nil {
			state.compositors2D = make(map[compositeViewKey2D]*compositor2D)
		}
		view := state.compositors2D[key]
		if view == nil {
			view = &compositor2D{}
			state.compositors2D[key] = view
		}
		view.seen = state.compositeFrame2D
		for otherKey, other := range state.compositors2D {
			if otherKey != key && other.target != nil {
				w, h := other.target.Size()
				budget -= int64(w) * int64(h) * 4
			}
		}
		drawn, err := view.draw(c, world, state, *camera, cache, budget)
		state.Composite2D.Tiles += view.stats.Tiles
		state.Composite2D.DirtyTiles += view.stats.DirtyTiles
		state.Composite2D.ReusedTiles += view.stats.ReusedTiles
		state.Composite2D.RasterPixels += view.stats.RasterPixels
		state.Composite2D.Submitted += view.stats.Submitted
		state.Composite2D.Occluded += view.stats.Occluded
		state.Composite2D.PreparedItems += view.stats.PreparedItems
		state.Composite2D.PreparedTiles += view.stats.PreparedTiles
		state.Composite2D.CacheBytes += view.stats.CacheBytes
		state.Composite2D.Direct = state.Composite2D.Direct || view.stats.Direct
		if drawn || err != nil {
			state.activeCamera2D = nil
			return err
		}
		// Direct frames can reuse the compositor's ordered camera selection.
		if view.tree == cache && view.routingRevision == cache.routingRevision {
			items = view.visiblePositions
		}
	}
	state.Composite2D.Direct = true
	drawItems := state.Items2D
	if cache.initialized && !cache.direct {
		cache.finishScroll()
		drawItems = cache.items
	}
	if items == nil {
		items = visibleRenderItems2D(world, drawItems, *camera)
	}
	if camera.Pipeline == CameraPipeline2D || len(items) > 0 {
		drawRenderItemList2D(c, world, renderItemList2D{items: drawItems, indices: items, count: len(items)}, DrawViews2D{}, true)
	}
	state.activeCamera2D = nil
	return nil
}

// Draw2D draws every registered 2D renderer using explicit world and UI views.
func Draw2D(c *graphics.Canvas2D, world *ecs.World, views DrawViews2D) {
	if c == nil || world == nil {
		return
	}
	items := collectRenderSnapshots2D(c, world, false, 0)
	drawRenderItemList2D(c, world, renderItemList2D{items: items, count: len(items)}, views, false)
}

func drawRenderItemList2D(c *graphics.Canvas2D, world *ecs.World, items renderItemList2D, views DrawViews2D, cull bool) {
	state := RenderWorldFor(world)
	drawRenderPhaseList2D(c, world, items, views, cull, func(item *renderItem2D) bool {
		return state.batchDrawers2D[item.kind] != nil
	}, func(batch renderBatch2D, viewport renderViewport2D, begin bool) {
		first := items.at(batch.start)
		if draw := state.batchDrawers2D[first.kind]; draw != nil {
			draw(c, world, items.slice(batch.start, batch.end), viewport)
			return
		}
		if state.drawers2D[first.kind] == nil {
			return
		}
		if begin && first.kind != renderItemShape2D {
			c.BindMaterial2D(first.materialData().Shader)
			c.BindTexture(first.texture)
		}
		state.drawers2D[first.kind](c, first, viewport)
	})
	// Scene materials must not carry into viewport compositing or editor overlays.
	c.BindMaterial2D(nil)
}
