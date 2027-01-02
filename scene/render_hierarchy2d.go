package scene

import (
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/internal/entitycache"
	"github.com/onix-engine/onix/internal/reuse"
)

type renderHierarchy2DInfo struct {
	layers   RenderLayers
	scene    SceneLayer
	group    uint64
	target   ecs.Entity
	stack    int
	hasStack bool
}

type renderEntity2DInfo struct {
	layers    RenderLayers
	scene     SceneLayer
	group     uint64
	target    ecs.Entity
	sortIndex int
}

type renderHierarchy2DCacheScratch struct{}

type renderHierarchy2DCache struct {
	hierarchy  *Hierarchy
	sparse     map[ecs.Entity]renderHierarchy2DInfo
	layers     ecs.ComponentBinding[RenderLayers]
	order      ecs.ComponentBinding[RenderOrder2D]
	layer      ecs.ComponentBinding[SceneLayer]
	group      ecs.ComponentBinding[PainterGroup2D]
	target     ecs.ComponentBinding[UITargetCamera]
	stack      ecs.ComponentBinding[UIStackIndex]
	anchor     ecs.ComponentBinding[Anchor]
	values     entitycache.Store[renderHierarchy2DInfo]
	retention  reuse.MapRetention
	population int
	highest    uint32
	denseWait  uint8
	versions   [6]uint64
	structure  uint64
}

func (c *renderHierarchy2DCache) MaintainCache() {
	// Decide density after a complete population, so a high ID visited first
	// cannot repeatedly discard and rebuild warm dense storage.
	if c.sparse != nil {
		switch {
		case len(c.sparse) <= 64 || uint64(c.highest) >= uint64(len(c.sparse))*4:
			c.denseWait = reuse.RetentionFrames
		case c.denseWait > 0:
			c.denseWait--
		default:
			for entity, value := range c.sparse {
				*c.values.Ensure(entity) = value
			}
			c.sparse, c.retention = nil, reuse.MapRetention{}
		}
	} else if uint64(c.highest) >= uint64(max(128, c.values.Len()*8)) {
		c.useSparse()
	}
	if c.sparse != nil {
		c.population = len(c.sparse)
		c.sparse = c.retention.Trim(c.sparse, 64)
	} else {
		c.population = c.values.Len()
		c.values.Trim()
	}
}

// frameRenderHierarchy2DCachePtr retains inherited state until its inputs change.
func frameRenderHierarchy2DCachePtr(world *ecs.World) *renderHierarchy2DCache {
	cache := world.FrameValue[renderHierarchy2DCacheScratch, renderHierarchy2DCache]()
	if cache.hierarchy == nil {
		cache.layers = world.BindComponent[RenderLayers]()
		cache.order = world.BindComponent[RenderOrder2D]()
		cache.layer = world.BindComponent[SceneLayer]()
		cache.group = world.BindComponent[PainterGroup2D]()
		cache.target = world.BindComponent[UITargetCamera]()
		cache.stack = world.BindComponent[UIStackIndex]()
		cache.anchor = world.BindComponent[Anchor]()
	}
	cache.hierarchy = HierarchyFor(world)
	versions := [6]uint64{
		componentValueVersion[Parent](world), componentValueVersion[SceneLayer](world),
		componentValueVersion[RenderLayers](world), componentValueVersion[UITargetCamera](world),
		componentValueVersion[UIStackIndex](world), componentValueVersion[PainterGroup2D](world),
	}
	if cache.versions != versions || cache.structure != world.EntityVersion() {
		cache.resetValues()
		cache.versions, cache.structure = versions, world.EntityVersion()
	}
	return cache
}

func renderEntityInfo2D(world *ecs.World, entity ecs.Entity, ui bool, fallback int, cache *renderHierarchy2DCache) renderEntity2DInfo {
	resolved := cache.resolve(world, entity)
	if !ui {
		row := world.Row(entity)
		layers, _ := cache.layers.Get(row)
		if order, ok := cache.order.Get(row); ok {
			fallback = int(order)
		}
		return renderEntity2DInfo{scene: resolved.scene, group: resolved.group, layers: layers, sortIndex: fallback}
	}
	if resolved.hasStack {
		fallback = resolved.stack
	}
	return renderEntity2DInfo{scene: resolved.scene, group: resolved.group, layers: resolved.layers, target: resolved.target, sortIndex: fallback}
}

func (c *renderHierarchy2DCache) resolve(world *ecs.World, entity ecs.Entity) renderHierarchy2DInfo {
	if entity == 0 {
		return renderHierarchy2DInfo{}
	}
	if c.sparse != nil {
		if info, ok := c.sparse[entity]; ok {
			return info
		}
	} else if info := c.values.Get(entity); info != nil {
		return *info
	}
	// A provisional default also terminates cycles, without a second map.
	c.setValue(entity, renderHierarchy2DInfo{})
	info := renderHierarchy2DInfo{layers: RenderLayers{}}
	if parent := c.hierarchy.Parent(entity); parent != 0 {
		info = c.resolve(world, parent)
	}
	row := world.Row(entity)
	if layers, ok := c.layers.Get(row); ok {
		info.layers = layers
	}
	if layer, ok := c.layer.Get(row); ok {
		info.scene = layer
	}
	if group, ok := c.group.Get(row); ok {
		info.group = uint64(group)
	}
	if target, ok := c.target.Get(row); ok {
		info.target = target.Entity
	}
	if stack, ok := c.stack.Get(row); ok {
		info.stack, info.hasStack = int(stack), true
	}
	c.setValue(entity, info)
	return info
}

// Bound provisional dense growth using the previous complete population.
// Widely separated IDs use a map before reserving a large World index.
func (c *renderHierarchy2DCache) setValue(entity ecs.Entity, value renderHierarchy2DInfo) {
	index, _ := entity.Index()
	c.highest = max(c.highest, index)
	if c.sparse == nil && uint64(c.highest) >= uint64(max(128, max(c.population, c.values.Len()+1)*8)) {
		c.useSparse()
	}
	if c.sparse != nil {
		c.sparse[entity] = value
	} else {
		*c.values.Ensure(entity) = value
	}
}

func (c *renderHierarchy2DCache) useSparse() {
	// A full traversal after a sparse phase can be temporary. Delay
	// re-promoting an established cache, including after a mid-frame reset.
	if c.population != 0 {
		c.denseWait = reuse.RetentionFrames
	}
	c.sparse = make(map[ecs.Entity]renderHierarchy2DInfo, c.values.Len()+1)
	for entity, value := range c.values.All {
		c.sparse[entity] = *value
	}
	c.values = entitycache.Store[renderHierarchy2DInfo]{}
}

func (c *renderHierarchy2DCache) resetValues() {
	c.highest = 0
	if c.sparse != nil {
		c.retention.Record(len(c.sparse))
		clear(c.sparse)
	} else {
		c.values.Reset()
	}
}

func componentValueVersion[T any](world *ecs.World) uint64 {
	version, _ := world.ComponentValueRevision[T]()
	return version
}
