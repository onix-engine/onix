# Project data, creation and module runtime

The project tools create, validate, and compile project, scene, and module documents. This guide covers the editor workflow, generated registration, and the module runtime. [Example projects](../../examples/)

## Create and validate an independent project

From the engine checkout, use `go run ./editor/cmd/onix new -width 750 -height 1624 ../my-game`, followed by `check ../my-game`. Creation generates main.go, onix_generated.go and resources/project.json with resources/scenes/main.json containing an empty modules array. Entry and optional scene ordering live in project configuration; the compiler/editor discover additional JSON scenes in resources/scenes. Scene IDs are filenames such as main.json.

Existing entry files cause failure rather than overwriting user main.go. An independent project gets go.mod with a local engine replace and engine sums when no parent module exists. Set `-module example.com/game -engine-dir /path/to/onix` explicitly or select a published dependency with `-engine-version VERSION`. Projects inside a Go module use that module. Generated entry code opens module data, obtains OnixRegistry, installs systems, opens a window and loads modules. Generation, Save, Play and Build maintain the registration file while leaving user main.go alone.

## Editor workflow

Launch the editor manually with an external project directory, or without arguments for New/Open. New defaults to 750×1624. Scenes displays scene→instance→child trees, supports create/reuse definitions, instance placement parenting/reordering and Ctrl+S. Clicking an already-selected scene toggles expansion. Module rows show definition names; file views show private module files or project files when nothing is selected. Refresh discovers files/definitions and clears image caches; external document changes report save conflicts and reload on reopening.

Mod separates instance placement, enabled/visible flags and slot overrides (scene file) from definition dimensions, slots, identity, transform, content, resources, references and behavior (module mod.json). Blank overrides inherit defaults. Only visual slots offer placement controls, including Reset placement.

Select a scene, open **Connections** and choose **Add connection**. Select a source in **From**. **To** then lists receiver methods that accept the same Go type. Select a summary row to edit another connection. The editor preserves all rows as one draft, including mismatches that need correction. **Edit names** lets you enter endpoints directly. **Refresh ports** reloads Go declarations without clearing the draft. With incomplete Go sources, the editor keeps the names editable and checks the document structure. Run `onix check` after completing the declarations.

Renaming an instance through `EditInstance` updates both ends of its connections. Moving an instance keeps its connections. Duplicating a subtree copies only connections with both ends inside that subtree. Deleting instances removes connections to and from the deleted subtree. Each operation can be undone together with its wiring changes.

Scene preview combines scene root and placement without applying a parent's module-local transform to child placements. Local preview uses module coordinates. Dragging changes placement and commits one undo on release. Data previews support solid colors and private images; text/atlas/animation/visual service output can be placeholders and do not execute module code or font requests.

Empty definitions are valid. Copying an instance reuses its definition; copying as a new module duplicates the private directory. Instance deletion edits only the scene. Definition deletion refuses dangling references and lists locations; committed deletion moves files into resources/.editor-trash for undo restoration. Save writes changed documents only; Ctrl+Z/Y undo/redo applied commands. Selection/preview/closing prompts for pending forms and project changes.

Play saves, validates code/resource boundaries and method signatures, regenerates registration, builds and runs with project-root working directory. Errors appear in status; Stop terminates build/game processes. Build adds target/mode/name/toolchain settings and performs collection, preprocessing, packaging and export in the background, pausing document operations until completion.

EditScene, EditMod, EditInstance and PatchDocuments expose document edits. DocumentID is always the owning project-relative JSON path. Multi-file patches commit after whole-project validation. CompileCache.Compile validates opened but unreferenced definitions. Automated checks inspect documents, control state and headless preview data; visual acceptance stays manual.

## Module resources and data

Only mod.json is mandatory; `{}` defines an empty module. Top-level definitions are discovered/validated and referenced definitions compile once. Resource declarations are module-relative and must exist. Absolute paths, parent traversal, backslashes, symlink/embed escapes and cross-module file access are rejected. Modules organize private directories themselves; keep authored JSON under resources/ according to repository conventions.

Resource kinds are image, atlas, font, audio, video, animation, model, rigby2d, shader, html, tilemap and data. Registered scenes determine collection, including local dependencies. Content installers support text/animation, particles, trails, tilemaps, rigs/poses, HTML, cameras, lights and physics. Audio players belong to modules. Configure custom WGSL on private elements' components.shader; roots do not expose shader components and there is no module-level shader list. See [custom shaders](../rendering/custom-shaders.md).

Use `components.rigby2d` for skeletal animation. Its `source` groups a module-local `id`, `skeleton`, `atlas` and `texture` for a single atlas page. Set `animation`, `loop`, `skin` and `speed` on the component. The generated profile installs `onix.Rigby2D` and `module.Rigby2DContent`. Each entity has an independent `scene.Rigby2D.Player`. See the [Rigby2D gallery](../../examples/rigby2d_gallery/gallery/mod.json).

Use `components.sprite.texture` for each sprite source. Set exactly one of `color`, `image`, or `atlas`. An atlas also requires a `frame`. A solid sprite can use `{"sprite":{"texture":{"color":"#3264d9"}}}`. Omitting the texture produces a white sprite.

Set `components.size` to a width and height in logical units. Sprite rendering, layout and pointer bounds use these dimensions. A sprite with no explicit size uses its intrinsic dimensions.

Module-local transform and scene placement are independent. Position and scale accept two or three finite values. Rotation is one Z angle or three Euler angles in radians. Defaults are zero translation/rotation and unit scale. Space defaults to `ui`. Use `world` for world-space content. A spatial child uses the coordinate space of its closest spatial ancestor.

Use `{"space":"none","behavior":"Mod"}` for logic such as a simulation or an event coordinator. It has its own lifetime, enabled flag, resources, data slots and ports. It creates no placement or content entities. `c.Root()` is zero and `c.Content()` returns nil. Omit components, elements, transforms, visual slots, instance placement and visibility. A spatial child of a logical module attaches to the closest spatial ancestor or the scene root, and is still destroyed with its logical parent. See the [Flappy simulation](../../examples/flappybird/simulation/mod.json).

Public slots declare string/bool/number/int/color/vec2/vec3/visual or project-defined structures. Every slot requires a type. `writable` defaults to true. Data slots store per-instance values and revisions. They have no ECS entity, placement or animation target. A `visual` handle is valid only as a top-level slot. Omit its default or set it to `null`. Its optional placement positions a private mount. Project types declare exact fields and types. Instances declare id/mod/placement/slots/children. IDs are scene-wide unique but may repeat across scenes. Overrides target declared slots and own mutable storage independent from defaults and other instances. Compilation flattens instances in stable depth-first order.

## Choosing a boundary

| Need | Use |
| --- | --- |
| Application-wide scheduling or platform integration | Install systems with `app.InstallSystems[T]()`. Supply platform operations through `module.Host` and application dependencies through registry factories. |
| Scene composition, switching or overlays | Keep the instance tree and connections in the scene document. Add scene behavior for orchestration. |
| Independently mounted behavior, data, resources or presentation | Declare a module and give each instance its own Go state. |
| Many private objects sharing the same behavior and lifetime | Prepare an ECS bundle once with `Content.PreparePrefab` and spawn it within the owner. |
| Editable initial values or external parameter changes | Declare slots and observe them with `OnSlotsChange`. |
| An ordered sequence of actions | Connect a `module.Out[T]` field to one or more typed methods. |
| The latest snapshot, such as a simulated frame | Connect a `module.State[T]` field. |
| A destination chosen at runtime or a request requiring a reply | Use `Send`, `BindEmitter` or `BindRequester` with `OnMessage`. |

## Typed connections

The [Flappy scene](../../examples/flappybird/resources/scenes/main.json) wires input, simulation and presentation. A smaller scene can omit scene behavior altogether.

```json
{
  "modules": [
    {"id":"input","mod":"input"},
    {"id":"simulation","mod":"simulation"},
    {"id":"presentation","mod":"resources/presentation"}
  ],
  "connections": [
    {"from":"$input","to":"input.Input"},
    {"from":"input.Action","to":"simulation.OnAction"},
    {"from":"simulation.Frame","to":"presentation.OnFrame"}
  ]
}
```

An endpoint is an instance ID and an exported Go member separated by a dot. A bare name refers to the scene's behavior, as in `{"from":"simulation.GameOver","to":"OnGameOver"}`. Each destination is a method on a pointer receiver with signature `func(*module.Context, T) error`. The sender and receiver use the same Go payload type. Keep shared protocols in `contracts`. A Go-only payload needs no JSON schema or `RegisterValue`.

```go
// In the input module
type Mod struct { Action module.Out[module.Signal] }

func (m *Mod) Input(_ *module.Context, value module.Input) error {
    if value.Event.Kind == scene.InputEventPress {
        return m.Action.Emit(module.Signal{})
    }
    return nil
}

// In the simulation module
type Mod struct {
    Frame module.State[contracts.FlappyFrame]
    score int64
}

func (m *Mod) OnAction(_ *module.Context, _ module.Signal) error {
    m.score++
    return m.Frame.Set(contracts.FlappyFrame{Score: m.score})
}

// In the presentation module
func (m *Mod) OnFrame(c *module.Context, frame contracts.FlappyFrame) error {
    return m.showScore(c, frame.Score)
}
```

The engine binds output fields and receiver methods before each `Install`. After all installations it connects the instances in scene declaration order. Initial events and snapshots can be sent in `Install`, including to a receiver installed later. A hand-written registry can supply `Lifecycle[T].Ports` and call `p.Out("Action", &m.Action)`, `p.State("Frame", &m.Frame)` or `p.In("OnAction", m.OnAction)` on the corresponding behavior.

The generated registry uses `p.HasInput("OnAction")` before capturing `m.OnAction`. Handwritten bindings can use the same guard to skip creating unused method values. Unconnected outputs still check the lifetime of their owner. They allocate no receiver lists, payload buffers or snapshot copies.

- `$input` is a synchronous source of `module.Input`. An explicit connection sends it only to the declared receivers. Without one, the scene's `OnMessage` can route `InputTopic` dynamically. `value.Source()` gives the owning instance ID or an empty string for untargeted keyboard input.
- `Out.Emit` reserves one entry in the next batch for all receivers. Each enabled receiver borrows the payload in connection order. Events emitted while dispatching wait for the following batch. An unconnected output consumes no queue capacity and wakes no idle application.
- `State.Set` coalesces writes until the current callback batch completes. Receivers run before structural changes commit. A set outside a batch publishes immediately. The first write publishes even a zero value. Equal snapshots and a batch that returns to the last published value are skipped. A receiver error permits a later retry.
- The runtime orders state publishers by their declared dependencies at mount. For a chain A → B → C, A publishes before B, even when B wrote its initial value first. Each layer retains first-write order. Publishers in a feedback loop share a layer. Changing an already delivered state in that pass returns `module.ErrStateCycle`. Use `Out` for feedback that should run in a later batch.
- State values must support safe equality. Interfaces, render output handles and text render results are rejected as state values, including inside arrays and structs. Use immutable values. Use events for render leases and retain any borrowed output needed after the callback.

With this wiring, input can enqueue an action, the next dispatch can run the simulation, and presentation sees that dispatch's final snapshot before it returns. The [Rigby2D gallery](../../examples/rigby2d_gallery/resources/scenes/main.json) uses events for each individual option and the subsequent selection.

## Generation and release

The project compiler resolves connection endpoints to instance indices and member names. It rejects duplicates, missing instances, missing behaviors and invalid member names. `onix check` and `onix generate` also inspect the Go declarations, validate connected fields and method signatures, and report the scene and connection index on failure. Use named payload types from the same package at both ends. The scanner normalizes import aliases, project-local non-generic type aliases and common composite types. A new defined type retains its own identity. The scanner also checks exported state fields for known invalid values, including nested arrays and structures. The Go compiler checks generated bindings and the runtime checks concrete types such as external and instantiated generic snapshots before activation. Module implementations cannot import each other.

`onix generate` scans Mod lifecycle methods and emits generic bindings in onix_generated.go. Set behavior to Mod in mod.json; packages may reuse that type name through stable import aliases. Scene behavior types live in the project root package and use identical optional lifecycle signatures. Install resolves private elements, slots and high-frequency handles. Source updates preserve user main.go; failed validation preserves previous generated files. Generated image decoders call only the selected codecs. Packed texture signatures take precedence over source extensions. SVG projects can supply their own raster scale with `OnixScaledImageDecoder[S]`.

Project types generate stable field-ordered structs, JSON names and SlotValue decoders in contracts/onix_generated.go. Contracts contain data protocols, not handwritten initialization, methods or package variables. Registry factories and engine-feature/image-format selection are generic and do not reflectively discover runtime methods. Unused systems/decoders stay unregistered.

Mount the project root with `resource.SetDefault(source)`. All packaged paths are relative to this root. The editor keeps the original scene and module documents in its compilation cache. The compiled schema includes connection indices, separate lifecycle and placement parents, and visual slot mounts. **Regenerate registration and rebuild resource packages when migrating to this schema.** Previously built `resources/modules.bin` files use a different schema fingerprint.

Release builds write the compiled project to `resources/modules.bin` in `base.dat`. It contains every registered scene, reachable module definitions, flattened instances, defaults and behavior identities. The release runtime reads this binary directly and never falls back to source JSON or Go files. Collection follows declared resources, inline sprite/animation references and local atlas/glTF/HTML/CSS dependencies. Data stays raw without guessing strings as paths. Dynamically opened files must appear in resources/packages.json keep/include and remain module-owned. Package dependencies for all registered scenes load at startup and stay loaded across scene changes. Changes to content or the compiled project invalidate build caches.

Desktop uses resource directories plus compile overlays; Web preloads catalogs/packages; Android/iOS embed the same packages in staged entry points. Project imports use its own module path; engine imports remain github.com/onix-engine/onix. Targets require their platform toolchains. Gradle 8.9 validation accepts JDK 17–22. Historical validation built Windows Release ZIP, Web Wasm/Brotli and Android libonix.so; APK packaging was blocked by Java 26 and device connection timeout, so those records do not establish installed mobile or visual validation.

## Mounting and scheduling

Game entry points call `onix.OpenModuleProject()`. This reads the mounted binary project. In development, an unmounted game loads the source directory. When updating an existing game, change the receiver of `OpenModuleProject` from `project` to `onix` in the hand-written entry point.

Authoring tools import `github.com/onix-engine/onix/project/compiler` for source documents, `CompileCache` and compilation. The `project` package owns runtime types and binary loading. Release games can use the generated registry without importing the compiler.

`compiler.CompileProject` and `editor.CreateModuleProject` return a `*project.CompiledProject` containing `CompiledScene` and `CompiledMod` values. Compilation validates JSON, types and defaults and resolves indexes. Keep the compiled project immutable for the lifetime of the runtime. Pass the same source root to `app.LoadModules[P]` that you used for compilation. This call leaves window creation to the host. Headless logic can use `module.New[P]` directly. Windowed applications use `OnixOpenWindow` to apply window settings and `OnixModuleOptions` to supply private resources and static decoders before calling `Run`.

Generated projects use one `OnixContentProfile` for mounting and preloading all registered scenes. The generator scans the used module definitions and their elements. `module.BaseContent` handles dimensions, pointer input and 2D uploads. Projects using sprites, materials, sprite shaders, text or 2D cameras get a writer for the selected families. An explicit `render2d` in `engine.features` selects the full `module.Render2D` writer for behavior-created content. HTML can render its own text with just the base writer.

Declare systems needed by Go-created ECS content in `engine.features` and regenerate the bindings. `render3d` selects models, cameras, lighting, deformation and GPU uploads. `physics3d` selects rigid bodies, collider construction and collision events. Projects using both share the model mesh when cooking colliders. Standalone library calls such as a private physics world can run independently.

The compiler collects system requirements from every registered scene in `CompiledProject.Systems`. `compiler.CompileBuildInputs` returns `*compiler.BuildInputs` with the compiled project, module selection, content families and decoder requirements. `BuildInputs.PackageInputs()` selects the definitions needed for a target. Only the embedded `CompiledProject` is serialized. Call `OnixInstallSystems(app)` before `app.LoadModules`. A host that supplies its own entry must install the systems listed in `compiled.Systems`. Loading rejects missing systems before mounting the entry. Regenerate the entry when a new scene or replacement catalog needs more systems.

Text renderers, text-capable module profiles and HTML register text layout on their ECS world. A headless host that creates `scene.Text2D` directly with a base profile should call `scene.RegisterTextLayout2D(world)` before loading scenes.

Load the generated profile with `app.LoadModules[OnixContentProfile](...)`. Direct hosts use `module.New[P](...)` and can compose capabilities with `module.WithContent[P, F]`, for example `module.WithContent[module.BaseContent, module.Physics3DContent]`. `module.FullContent` supports every authored family. Mount and preload report an error if a component needs a missing capability.

App.Modules exposes the orchestration Runtime. LoadModules starts the entry through Manager.StartEntry, completing budgeted startup before Active. Manager.Switch queues work for the next structural boundary, including dispatch, update, frame update or input. Direct hosts call `runtime.Manager().StartEntry()` once. Use `Preload` and `Activate` for prepared scenes or `Switch` for a queued transition. Independent foreground scenes require separate runtimes. `Dispose` destroys instances and `App.Destroy` closes the runtime.

Fixed scheduling is FixedFirst→ModuleEvents→FixedPreUpdate→FixedUpdate→FixedPostUpdate→FixedLast. ModuleEvents freezes one batch per logical tick; FixedUpdate invokes registered updates. Rendering may contain zero or multiple ticks without duplicate delivery. Tick.Delta is seconds. Services without Update get no empty callback. Updates, queued messages and pending requests keep logic advancing so idle scheduling cannot stall timeouts.

module.HTML returns an ownership-limited surface handle for node lookup/text/attributes/visibility, invalid after replacement/destruction. node.SetSelectedIndex changes live selection (`-1` clears), preserves authored defaults, updates labels/selectors on sync and emits no user change event; it works before first rendering. HTML events are routed with HTMLID/HTMLKind/Value. Collision2D/3D messages contain private element names, stage/type/normal/point/penetration, not ECS/body/collider handles. Module cameras are private; fallback Camera2D is active only without a custom 2D camera.

## Behavior ownership and deferred structure

Each mount creates independent behavior, slots and private entities. Context exposes no World or foreign module/scene objects. Root and Spawn handles are instance-owned. `Context` and `Content` apply the same ownership and component checks. Only private parents can be read. Use `Reparent` to update hierarchy. Activity, scene layers, visual handles, sibling order and input handlers remain engine-managed. Procedural entities can supply explicit local draw order in their bundle. Check errors from `Each`.

Entity creation, new component structure, subtree deletion and module destruction commit after callback/query traversal. Destroying a module also destroys its lifecycle descendants, including children beneath logical modules. Destroy runs at most once. Child placements attach to parent placement proxies independently from module-local roots. Local animation does not move scene child placements.

For repeated objects inside one spatial module, keep the prepared bundle in that instance. Each spawn creates a new private entity. The following example gives each object its own position and velocity.

```go
type velocity struct{ X, Y float32 }
type Mod struct{ projectile module.Prefab }

func (m *Mod) Install(c *module.Context) error {
    bundle := ecs.NewBundle(5)
    bundle.Put(scene.UITransformFromXY(0, 0))
    bundle.Put(velocity{Y: -150})
    m.projectile = c.Content().PreparePrefab(bundle)
    return nil
}

func (m *Mod) Fire(c *module.Context, _ module.Signal) error {
    c.Content().SpawnPrefab(m.projectile)
    return nil
}
```

`PreparePrefab` validates component declarations without invoking entity builders. Static component values are copied. Use `bundle.PutEntity` for values computed from the new entity. The default parent is the module root. Any explicit parent must be a static owned entity and stay alive. The prefab stays bound to this instance. Like `Content.Spawn`, an invalid spawn or exhausted command capacity panics. Deferred spawns reserve their command capacity before creating the entity. They can receive initial writes immediately and enter queries after the boundary.

OpenResource accepts a declared private resource name; OpenFile accepts a private inline/file path with the same compiler boundary. Visual sharing uses RenderOutputHandle requests instead of exposing provider paths/fonts/entities.

## Dynamic messages and input

Send/Emit/request/Reply always queue. Dispatch freezes a batch and callback-generated messages enter the next batch. BindEmitter[T] resolves reusable typed storage during Install. Topic names the message and From is the original instance ID, empty for scenes/untargeted keyboard input. Addressing stays within the current scene instance; unknown/destroyed targets return ErrUnavailable, disabled targets ignore delivery. Receivers handle unknown topics/type mismatches explicitly.

Scene Forward directly transfers the current borrowed payload during delivery, preserving From; ForwardAs additionally renames the topic. Module Forward queues for the next batch. Forward is valid only inside current OnMessage, and requests forward to at most one target. Message/Value borrows expire with the callback. Pointer/slice payloads must remain immutable until delivery finishes. No message JSON codec or reflective dispatch is involved. Applications send via Scene.Emitter[T].

In scenes without an explicit `$input` connection, the scene receives `module.Input` under `module.InputTopic` and can forward keyboard input or translate clicks into domain messages. Merely naming a method `Input` does not subscribe it. Both input paths clear raw Entity and Path. Target retains ownership and Element/HTML fields preserve semantics. Collision emit names route to the scene for orchestration.

## Slots and requests

Slot.Read[T] decodes registered values. Set mutates only owned slots, increments revisions and notifies only when data values change. SlotValue.Fields is an immutable borrow. Write with Set. For data slots `Slot.Root()` returns a zero handle. For a visual slot it returns the same private entity as `c.Element(slotName)`. A visual mount cannot be reparented or despawned independently. UI content and visual mounts default to top-left anchors independently from placement.

Application SlotWriter queues built-in writes for the next ModuleEvents batch, validating writable/type/liveness/capacity. Structured payloads copy into type-reserved storage, so later caller mutation cannot change queued data; alternating structure types stays warm allocation-free. Modules cannot obtain foreign writers and must ask receivers through messages.

BindRequester[Request,Result] binds types; SendTo addresses a service, Send routes through the scene. RequestValue exposes typed requests; Reply or Fail queues completion. ResultValue exposes ID/value/error through the requester's OnMessage under the original topic, even after scene ForwardAs renaming. Direct requests/replies require at least two batches. Timeout ticks default to 120; zero selects default. Cancel affects owned requests; orchestration can Runtime.Cancel. Destroying requesters releases pending records; destroying services cancels unanswered requests while already queued replies can still arrive.

Stale IDs/addresses, duplicate replies, timed-out tokens and stale revisions fail safely. Revision guards combine up to four slots belonging to one requester; ErrStaleRevision prevents overwriting newer input. Default capacities are 256 queued messages, 128 pending requests and 128 structural commands. ErrQueueFull/ErrPendingFull/ErrCommandFull require handling. Failed Reply retains reply ownership and can retry before timeout.

## Font services and visual leases

Built-in TextRenderRequest/Result, SceneSwitchRequest/Result and SceneStartup protocols need no project type/RegisterValue declarations. Visual messages carry RenderOutputHandle; JSON starts null. FontService.Load opens the service's own named font; OnMessage reads typed render requests and FontService.Render returns immutable output, and Destroy releases service state. Content-keyed caches share decoded fonts, glyph atlases and geometry. Keys include text/size/color/constraints/alignment. Width controls wrapping; positive width/height also clip output and zero is unbounded. Results include logical dimensions.

OnSlotsChange coalesces multi-slot writes to one next-batch callback, avoiding Update polling. Up to four revision guards protect font replies. SetVisual retains an independent slot lease and releases previous output. An empty handle clears it. Visual returns a borrow. A successful Reply or Out.Emit of a RenderOutputHandle or TextRenderResult transfers sender ownership. Failure leaves it with the sender. An unconnected output releases the lease immediately. Connected receivers share a borrow until delivery finishes. Unused, cancelled, expired, stale and unhandled queued outputs release automatically. Copying a handle borrows it. Retain creates an owned lease requiring Release.

Slots/modules release leases on destruction. Consumers supply transform, anchor, clip and scene paint order; outputs contain no provider transform/mutable callback. Delivered output survives provider exit until its last lease releases font/atlas resources; GPU retirement remains deferred. OutputCapacity defaults to 512 leases and TextCacheCapacity to 128 entries per font with LRU eviction of the cache's own lease. Live consumers remain valid. Exhaustion returns scene.ErrOutputCapacity. New glyphs/text are cold paths.

## Scene preparation, retention and overlays

Only scene handlers may call c.Switch. Module calls return ErrOwnership. Applications use Manager.Switch. Targets progress Loading→Ready→Active. Preparation uses a separate clock, event queue, state changes, request table and payload buffers. It handles scene.startup, typed connections and service requests/replies without running target Update. Default startup budgets are 32 batches and 4096 events. Install, handler and budget failures cancel switching and leave the source Active.

Implement scene `OnMessage` to observe `scene.switch.result`. Before a switch commits, failures go to the source. After commit, the destination and any retained source receive the same result. If resource activation, suspension or cleanup fails after commit, the host step returns the error and both scenes receive it in `SceneSwitchResult.Err`. The destination stays active. Check `runtime.Manager().Active()` before retrying.

`EventCapacity` limits application events. Engine switch results share their delivery order and have separate capacity. Each accepted switch reserves space for two notifications. Pending switches and undelivered result pairs share the `CommandCapacity` limit. If there is no room for a new pair, `Switch` or `Activate` returns `module.ErrCommandFull` before accepting the request. Dispatch pending results before retrying. Scenes without a handler consume no result entry. `runtime.Queued()` counts both kinds of event and can exceed `EventCapacity`.

The departing scene controls its lifetime. An omitted `exitPolicy` or `"exitPolicy": "destroy"` destroys the scene. Set `"exitPolicy": "retain"` in the scene document to keep behavior, slots and leases. A retained scene hides its content, stops logic, input and messages, and cancels pending requests. Resume reuses generation without repeating Install/startup; failed resumes remain Suspended and paused messages are not replayed. Overlay implies retention and keeps the old scene rendered while pausing updates, animation, physics, managed resources and input. Scene camera/light/order isolation remains; foreground swapchain cameras preserve background, offscreen targets keep their clear rules. Backgrounds remain live render content rather than frozen screenshots.

`Manager.Preload` waits for preparation to complete. It installs behaviors, dispatches startup, lays out HTML, updates transforms and warms static text. A Ready scene stays outside normal updates and rendering. The foreground keeps its own queues, requests and clock.

For a loading screen, call `Manager.BeginPreload` once and keep the returned preloader. Call `Advance(budget)` on the owning thread at a safe frame boundary. A worker can prepare CPU content while the foreground runs. Installation, lifecycle callbacks and layout run on the owning thread as one indivisible step and may exceed the budget. GPU uploads use the remaining time. When `Advance` returns true, pass `preloader.Scene()` to `Manager.Activate`. Use `preloader.Discard()` to cancel a pending load or release an unused scene. Disposing a mounted scene during upload also cancels its preload. Once disposal commits, the manager accepts a new load or switch and the old preloader's `Advance` returns `module.ErrDisposed`.

Activate works without a current scene. StartEntry reuses a preloaded entry. Enter runs before first activation and Resume before restoration. Preload startup has empty From, while Enter and Resume receive the actual source and activation data. Exit then Suspend run when leaving retained foreground. Their snapshots coalesce and their entity commands commit while the source is still active. Direct disposal and runtime shutdown also run Exit with a live context before Destroy.

Nested scene switches during preparation or a transition return `module.ErrBusy`. The same error protects host calls to `Dispatch`, `Update`, `UpdateFrame`, `PublishCollisions`, `HandleInput` and `HandleHTMLEvent` inside runtime callbacks. Only the scene manager advances the isolated startup queue.

A committed departure discards undelivered ordinary events, slot writes, slot notifications and requests. The queue releases its output leases immediately. Only engine switch results for live scenes survive a rapid return before the next dispatch. A failure before commit preserves the foreground queue and the target's previous lifecycle and overlay visibility. Failed lifecycle hooks discard snapshots still waiting to publish. Already applied edits and arbitrary hook side effects cannot be rolled back. Slot writes are allowed only while the owner runs in the foreground or in its own preparation batch.

The scene manager changes activity and visibility at the UI and world roots. Children keep their local `scene.Visibility` values, including the absence of that component. Engine systems can use `scene.IsVisible`, `scene.IsActive` and `scene.IsInteractive` to check the effective inherited state. Overlay backgrounds remain visible with simulation and input paused.

The runtime rebuilds scene and module ownership lists when entities, parent links or owners change. These lists include generated HTML and scroll descendants. Switching between retained scenes reuses the lists to select entities for simulation and rendering. Unowned engine entities participate in both scopes. Ready and hidden Suspended scenes leave ordinary queries. Overlay backgrounds enter render scope only. `Content.Query` and `Content.Query2` iterate owned lists. Cached ownership avoids repeated parent walks. Direct Get/Set and explicit Query.In access owned entities.

Existing component replacements are in-place. New components, Content.Spawn/SpawnNode variants, reparent/remove/destroy defer until traversal ends. Standalone queries commit on exit; nested queries share outer boundaries; queries inside Update/OnMessage commit at runtime batch boundaries. New entities can initialize within the batch but do not enter its active query. Typed command storage and prepared bundles reuse warm capacity. Command overflow returns ErrCommandFull; commit errors on query exit panic.

Foreground and preparation use independent double-buffered typed payload storage. Preparation clears its payloads and leases on success or failure without consuming foreground capacity or altering request time. RegisterValue registers slot decoders only. Connected event types share storage, and only used stores clear per batch. Unconnected outputs and state snapshots do not reserve event buffers.

## Validation scope

The selected content profile covers private authored components; `module.FullContent` includes sprites/text, images/atlases, animation, HTML, Rigby2D, particles, models, cameras and physics. Generated `Options.Resources` chooses decoders. Behaviors can create private components through the Content APIs; their selected profile must cover the required preparation and cleanup. Examples communicate through domain messages rather than implementation imports.

Recorded warm allocation tests cover typed event fan-out, state delivery, immediate and deferred prefab spawning and destruction, ordinary/structured slots, alternating structures, requests, updates, visual leases/replacement, cached font requests and complete font/button frame chains. Loading, first archetype creation, type registration, reservation, first glyphs and new capacity remain cold. Use explicit package lists for headless validation. Visual acceptance is manual.

## Examples and commands

```powershell
go run ./editor/cmd/onix new -width 750 -height 1624 ../my-game
go run ./editor/cmd/onix check ../my-game
```

```text
demo/
  main.go
  onix_generated.go
  resources/
    project.json
    scenes/
      main.json
```

```json
{
  "resources": {
    "ui": { "kind": "font", "path": "ui.ttf" },
    "metadata": { "kind": "data", "path": "custom/font-info.json" }
  }
}
```

```powershell
# check is read-only; generate, Play and Build update generated files.
go run ./editor/cmd/onix check ../my-game
go run ./editor/cmd/onix generate ../my-game
go run ./editor/cmd/onix build -platform windows -mode release ../my-game
go run ./editor/cmd/onix build -platform web -mode release ../my-game
go run ./editor/cmd/onix build -platform android -mode release ../my-game
```

```go
func (m *Mod) Install(*module.Context) error
func (m *Mod) Enter(*module.Context, module.SceneStartup) error
func (m *Mod) Exit(*module.Context) error
func (m *Mod) Suspend(*module.Context) error
func (m *Mod) Resume(*module.Context, module.SceneStartup) error
func (m *Mod) Update(*module.Context, module.Tick) error
func (m *Mod) FrameUpdate(*module.Context, module.Tick) error
func (m *Mod) OnMessage(*module.Context, module.Message) error
func (m *Mod) Destroy(*module.Context) error

```

```json
{"keep":["button/dynamic/**"],"packages":[{"name":"font","include":["font/**"]}]}
```

```go
compiled, err := compiler.CompileProject(os.DirFS(directory), ".")
```

For a new project, the editor also generates the typed registry.

```go
compiled, err := editor.CreateModuleProject(directory, editor.CreateProjectOptions{
    Width: 750, Height: 1624,
})
```

```go
app := onix.NewApp()
entry, err := app.LoadModules[module.FullContent](compiled, registry, module.Options{
    Source: os.DirFS("."),
    EventCapacity: 256,
    RequestCapacity: 128,
    CommandCapacity: 128,
    TimeoutTicks: 120,
})
```

```go
compiled, source, err := onix.OpenModuleProject()
registry, err := OnixRegistry()
app := onix.NewApp()
if err := OnixInstallSystems(app); err != nil { panic(err) }
if err := OnixOpenWindow(app, compiled.Spec, source); err != nil { panic(err) }
_, err = app.LoadModules[OnixContentProfile](compiled, registry, OnixModuleOptions(source))
```

```go
type Mod struct { text module.Slot }

func (m *Mod) Install(c *module.Context) error {
    var err error
    m.text, err = c.Slot("text")
    return err
}
// Update and Destroy are optional. onix_generated.go registers the behavior.
```

```go
// Send by instance ID from any callback; module.SceneTarget addresses the current scene.
err := c.Send("status", "setText", "Ready")

// Bind frequent emitters once in Install; generic double buffers store typed payloads.
changed, err := c.BindEmitter[int64]("changed")
err = changed.EmitTo("simulation", 1)
err = changed.Emit(1) // Deliver to the current scene.

func (m *Mod) OnMessage(c *module.Context, message module.Message) error {
    if message.Topic != "setText" { return nil }
    value, ok := message.Value[string]()
    if !ok { return module.ErrType }
    return m.text.Set(project.SlotValue{Type: project.StringValue, String: value})
}
```

```go
func (m *Main) OnMessage(c *module.Context, message module.Message) error {
    if message.Topic != module.InputTopic { return nil }
    value, ok := message.Value[module.Input]()
    if !ok { return module.ErrType }
    if message.From == "start" && value.Event.Kind == scene.InputEventTap {
        return c.Send("simulation", "start", module.Signal{})
    }
    // The scene explicitly chooses modules that receive keyboard input.
    if message.From == "" { return c.Forward("keyboard", message) }
    return nil
}
```

```go
// Bind types in requester Install; no port, reply callback or route configuration is needed.
requester, err := c.BindRequester[string, int64]("length")
id, err := requester.SendTo("service", "hello", module.RequestOptions{TimeoutTicks: 120})

// Inside the service OnMessage:
if message.IsRequest() && message.Topic == "length" {
    request, ok := message.RequestValue[string, int64]()
    if !ok { return module.ErrType }
    return request.Reply(c, int64(len(request.Value)))
}

// Inside the requester OnMessage:
if message.IsReply() && message.Topic == "length" {
    result, ok := message.ResultValue[int64]()
    if !ok { return module.ErrType }
    if result.Err != nil { return result.Err }
    // result.ID and result.Value belong to this request.
}
```

```go
// Reply handles are borrowed; SetVisual retains an independent slot lease.
if result.Err != nil { return result.Err }
return label.SetVisual(result.Value.Output)
```

```go
manager := app.Modules().Manager()
ready, err := manager.Preload(module.ScenePreloadRequest{Scene: "game.json"})
if err != nil { return err }
// Commit activation at a safe application boundary, reusing loaded entities.
return manager.Activate(ready, module.SceneActivationOptions{})
// The current scene can also call c.Switch; matching Ready instances are reused.
```

```powershell
# Validate without opening a window.
go run ./editor/cmd/onix check ../my-game
# Manual execution: run go run . from the application root.
```

```powershell
go test . ./module ./project ./editor/cmd/onix -count=1
go test ./scene -run 'Test(RenderOutput|Text2D|DrawScreenText2D)' -count=1
go test ./editor -run '^(TestWorkspace|TestModuleBuild)' -count=1
go test ./module -run '^$' -bench 'Benchmark(TypedPorts|Prefab|Dispatch|SlotUpdate|StructuredSlotEvent|RequestReply|VisualReply|CachedFontRequest)$' -benchtime=200ms -benchmem
```
