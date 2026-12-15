package ui

import "github.com/onix-engine/onix/ecs"

// RuntimeFeature is a statically selected UI subsystem. Only feature types
// passed to RegisterRuntimeFeature are retained by the linker.
type RuntimeFeature interface {
	registerRuntime(*runtimeSystems)
}

type runtimeSystems struct {
	layoutScope    *ecs.QueryScope
	variants       func(*ecs.World)
	html           htmlControlHandlers
	widgets        widgetSystems
	update         [runtimeSystemCapacity]runtimeStep
	sync           [runtimeSystemCapacity]runtimeStep
	afterLayout    [runtimeSystemCapacity]runtimeStep
	layoutVersion  uint64
	layoutMutation uint64
	layoutPending  bool
	features       uint8
}

// The form and widget profiles share one control pass at the same position
// in each stage. Installing Widgets upgrades that pass in place.
type runtimeStep struct {
	run      ecs.System
	controls bool
}

const (
	runtimeFeatureAuthoredControls uint8 = 1 << iota
	runtimeFeatureWidgets
	runtimeFeatureHTML
	runtimeSystemCapacity = 4
)

// AuthoredControls enables state variants for controls whose visuals
// are authored directly in a scene.
type AuthoredControls struct{}

func (AuthoredControls) registerRuntime(systems *runtimeSystems) {
	if systems.features&runtimeFeatureAuthoredControls != 0 {
		return
	}
	systems.features |= runtimeFeatureAuthoredControls
	systems.variants = syncControlVariants
	if systems.features&(runtimeFeatureHTML|runtimeFeatureWidgets) == 0 {
		addRuntimeSystem(&systems.sync, runtimeStep{run: syncControlSizes, controls: true})
	}
}

// Widgets runs one shared control pass. Spawn and Bind helpers select optional
// behaviors on each world, before or after Widgets is registered. Use
// AllWidgets when building controls directly from ECS components.
type Widgets struct{}

func (Widgets) registerRuntime(systems *runtimeSystems) {
	if systems.features&runtimeFeatureWidgets != 0 {
		return
	}
	systems.features |= runtimeFeatureWidgets
	systems.variants = syncControlVariants
	systems.setControls(update, syncWidgets, syncAfterLayout)
}

// HTMLRenderer enables synchronization of html.Surface components into UI
// entities. It is kept separate so tools can opt into HTML without enabling
// Markdown parsing.
type HTMLRenderer struct{}

func (HTMLRenderer) registerRuntime(systems *runtimeSystems) {
	if systems.features&runtimeFeatureHTML != 0 {
		return
	}
	if systems.features&runtimeFeatureWidgets == 0 {
		systems.setControls(updateForms, syncForms, syncFormsAfterLayout)
	}
	systems.features |= runtimeFeatureHTML
	systems.bindHTMLControls()
	addRuntimeSystem(&systems.update, runtimeStep{run: updateHTMLRuntime})
	prependRuntimeSystem(&systems.sync, syncHTMLRuntime)
}

// FullRuntime selects HTML and all native widgets for editor and tool worlds.
// Optional feature packages can add their own synchronizers with
// RegisterRuntimeExtension. Widgets also synchronize authored control
// compositions.
type FullRuntime struct{}

func (FullRuntime) registerRuntime(systems *runtimeSystems) {
	HTMLRenderer{}.registerRuntime(systems)
	AllWidgets{}.registerRuntime(systems)
}

// RuntimeExtension adds an optional synchronizer to an existing UI runtime.
// Feature packages use this boundary so unused implementations stay out of
// the core UI binary.
type RuntimeExtension struct {
	Sync ecs.System
}

func RegisterRuntimeExtension(world *ecs.World, extension RuntimeExtension) {
	if world == nil || extension.Sync == nil {
		return
	}
	prependRuntimeSystem(&runtimeSystemsFor(world).sync, extension.Sync)
}

func (systems *runtimeSystems) setControls(update, sync, afterLayout ecs.System) {
	systems.layoutPending = false
	addRuntimeSystem(&systems.update, runtimeStep{run: update, controls: true})
	addRuntimeSystem(&systems.sync, runtimeStep{run: sync, controls: true})
	addRuntimeSystem(&systems.afterLayout, runtimeStep{run: afterLayout, controls: true})
}

func addRuntimeSystem(systems *[runtimeSystemCapacity]runtimeStep, system runtimeStep) {
	for index := range systems {
		if systems[index].run == nil || system.controls && systems[index].controls {
			systems[index] = system
			return
		}
	}
	panic("ui: runtime system capacity exceeded")
}

func prependRuntimeSystem(systems *[runtimeSystemCapacity]runtimeStep, system ecs.System) {
	if systems[len(systems)-1].run != nil {
		panic("ui: runtime system capacity exceeded")
	}
	for index := len(systems) - 1; index > 0; index-- {
		systems[index] = systems[index-1]
	}
	systems[0] = runtimeStep{run: system}
}

func RegisterRuntimeFeature[T RuntimeFeature](world *ecs.World) {
	if world == nil {
		return
	}
	systems := runtimeSystemsFor(world)
	var feature T
	feature.registerRuntime(systems)
}

func runtimeSystemsFor(world *ecs.World) *runtimeSystems {
	if systems, ok := world.GetResource[*runtimeSystems](); ok && systems != nil {
		return systems
	}
	systems := &runtimeSystems{}
	world.InsertResource(systems)
	return systems
}

func UpdateSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "ui_update"
	}
	return ecs.SystemConfig{Name: name, System: runRuntimeSystems[runtimeUpdateStage]}
}

func SyncSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "ui_sync"
	}
	return ecs.SystemConfig{Name: name, System: runRuntimeSystems[runtimeSyncStage]}
}

func SyncAfterLayoutSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "ui_sync_after_layout"
	}
	return ecs.SystemConfig{Name: name, System: runRuntimeSystems[runtimeAfterLayoutStage]}
}

// Sync runs the registered UI synchronization stages for a world.
func Sync(world *ecs.World) error {
	return SyncSystem("").Run(world)
}

// SyncAfterLayout runs registered UI synchronization after layout.
func SyncAfterLayout(world *ecs.World) error {
	return SyncAfterLayoutSystem("").Run(world)
}

type runtimeStage interface {
	systems(*runtimeSystems) *[runtimeSystemCapacity]runtimeStep
}

type runtimeUpdateStage struct{}
type runtimeSyncStage struct{}
type runtimeAfterLayoutStage struct{}

func (runtimeUpdateStage) systems(runtime *runtimeSystems) *[runtimeSystemCapacity]runtimeStep {
	return &runtime.update
}

func (runtimeSyncStage) systems(runtime *runtimeSystems) *[runtimeSystemCapacity]runtimeStep {
	return &runtime.sync
}

func (runtimeAfterLayoutStage) systems(runtime *runtimeSystems) *[runtimeSystemCapacity]runtimeStep {
	return &runtime.afterLayout
}

func runRuntimeSystems[S runtimeStage](context *ecs.SystemContext) error {
	if context == nil || context.World == nil {
		return nil
	}
	systems, ok := context.World.GetResource[*runtimeSystems]()
	if !ok || systems == nil {
		return nil
	}
	var stage S
	steps := stage.systems(systems)
	for _, system := range steps {
		if system.run == nil {
			break
		}
		before := system.controls && steps == &systems.sync
		if before && systems.variants != nil {
			systems.variants(context.World)
		}
		if system.controls && steps == &systems.afterLayout {
			// Scroll offsets may have changed even when layout did no work.
			finalizeScrollAreas(context.World)
			scope, version := context.World.QueryScopeKey()
			stable := systems.layoutPending && systems.layoutScope == scope &&
				systems.layoutVersion == version && systems.layoutMutation == context.World.MutationVersion()
			systems.layoutPending, systems.layoutScope = false, nil
			if stable {
				continue
			}
		}
		if err := system.run(context); err != nil {
			return err
		}
		if before && systems.afterLayout[0].run != nil {
			systems.layoutScope, systems.layoutVersion = context.World.QueryScopeKey()
			systems.layoutMutation, systems.layoutPending = context.World.MutationVersion(), true
		}
	}
	return nil
}

func syncControlSizes(context *ecs.SystemContext) error {
	syncControls(context.World)
	return nil
}
