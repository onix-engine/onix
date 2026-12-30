# Module runtime and scene lifecycle

[简体中文](module-runtime.zh-CN.md) · [Documentation](../README.md)

Start with [project setup and typed connections](module-system-authoring.md). A runtime has one foreground scene and a private preparation queue. Each mount creates independent behaviors, slots and private entities.

## Mounting and scheduling

The default `OnixRun(app)` entry opens the window before preparing the project and entry scene. Game time and simulation pause during loading. After the first successful game presentation, the engine releases launch textures, binds game input and invokes an optional callback once on the host thread. Customize the callback in `main`.

```go
app := onix.NewApp()
launch := OnixLaunch()
launch.FirstGameFrame = func() { println("first game frame") }
if err := app.RunModules[OnixContentProfile](launch); err != nil {
    panic(err)
}
```

With `launch.enabled` set to `false`, regenerate the project to make `OnixRun` load the entry synchronously via `LoadModules`. The linker can then drop unused preload code. Calling `RunModules` directly as above always selects asynchronous loading, even with the screen disabled.

Workers mount packages and prepare scene content. The host thread runs `Install` and `Enter`. The `BeginEntry` preloader spreads uploads across frames before activation. Each advance budgets 4 ms, 4 MiB and 16 resources. Individual callbacks and uploads can exceed the budget. On Web and WeChat, Wasm tasks also share execution time with the host.

To preload another scene synchronously before running, follow the [manual entry point](../../examples/flappybird/main.go). The first call to `onix.OpenModuleProject()` mounts the binary project or, in development, reads the source directory. Keep the compiled project immutable and pass the same source root to `OnixModuleOptions`. Call `OnixInstallSystems(app)` before `app.LoadModules[OnixContentProfile]`. The host opens the window. Loading checks `compiled.Systems` and starts the entry scene.

Headless hosts can use `module.New[P]` and call `runtime.Manager().StartEntry()` once. Compose capabilities with `module.WithContent[P, F]` or use `module.FullContent`. Mount and preload fail on missing capabilities. Call `scene.RegisterTextLayout2D(world)` if creating `scene.Text2D` with only a base profile. Tools compile sources with `project/compiler`. Games load runtime data through `project`.

Each awake frame processes input, runs zero or more fixed ticks, then calls `FrameUpdate` once before drawing. The first frame and a viewport resize always run at least one tick. All callbacks use one world on the window thread. See the [scheduling order](../engine/design.md#fixed-ticks-and-drawing).

Inside each tick, `ModuleEvents` freezes one batch and `FixedUpdate` calls registered module updates. `Tick.Delta` is the fixed step in seconds for `Update` and the frame interval for `FrameUpdate`. Services without `Update` receive no empty callback. Updates, queued messages and pending requests keep the app awake. A slow update delays drawing. Send expensive CPU work to a worker and apply the results from a system callback.

Implement only the callbacks your behavior needs. Scene behaviors in the root package use the same signatures.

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

## Private entities and prefabs

`Context` and `Content` enforce instance ownership. Use `Reparent` for the hierarchy. Activity, layers, input handlers and visual mounts are engine-managed. Check errors returned by `Each`. Existing components are replaced in place. Adding components, spawning, reparenting and destroying are deferred to the outer query or callback batch boundary. New entities can receive initial writes immediately and join queries after commit.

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

`PreparePrefab` copies static values. Use `bundle.PutEntity` for values computed from the new entity. The default parent is the module root. An explicit parent must be a live, static entity of the same instance. Invalid spawns and exhausted command capacity panic. Destruction runs once and includes lifecycle descendants, even under logical modules.

`module.HTML` handles expire on replacement or destruction. `SetSelectedIndex(-1)` clears the live selection without changing defaults or emitting a user event. Input preserves element and HTML identifiers. Collision messages carry private names and contact data.

## Messages and requests

Use `c.Send("status", "setText", "Ready")` for a known instance or `module.SceneTarget` for the scene. Bind frequent senders with `BindEmitter[T]` during `Install`. Deliveries stay within the scene. A missing or destroyed target returns `ErrUnavailable`. Disabled receivers skip delivery.

Without an explicit `$input` connection the scene can route input by sender. An empty sender identifies untargeted keyboard input here.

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

Only forward inside `OnMessage`. Scene `Forward` transfers the current borrow directly and preserves `From`. `ForwardAs` changes the topic. Module forwarding queues the next batch. Forward requests to at most one target. Copy data you need beyond the callback and keep referenced payloads immutable through delivery.

```go
// In the requester’s Install method
requester, err := c.BindRequester[string, int64]("length")
if err != nil { return err }
id, err := requester.SendTo("service", "hello", module.RequestOptions{TimeoutTicks: 120})
if err != nil { return err }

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

`SendTo` selects a service and `Send` routes through the scene. `Reply` and `Fail` queue completion under the original topic. A direct round trip takes at least two batches. The default timeout is 120 ticks. Use `Cancel` for owned requests. Destroying a service cancels unanswered requests. A queued reply may still arrive.

Default limits are 256 events, 128 requests and 128 structural commands. Handle `ErrQueueFull`, `ErrPendingFull` and `ErrCommandFull`. A failed reply keeps ownership and can be retried before timeout. Guard up to four slots of one requester against stale replies with revision checks. Handle `ErrStaleRevision` before applying results.

## Slots and visual output

Declare each slot's type in `mod.json`. Use `string`, `bool`, `number`, `int`, `color`, `vec2`, `vec3`, a project structure or top-level `visual`. `writable` defaults to true. Visual defaults must be absent or null. Data slots have revisions and no entity. Visual slots own a private mount.

```go
type Mod struct { text module.Slot }

func (m *Mod) Install(c *module.Context) error {
    var err error
    m.text, err = c.Slot("text")
    return err
}
// Update and Destroy are optional. onix_generated.go registers the behavior.
```

Use `Slot.Read[T]` and `Set`. Treat `SlotValue.Fields` as borrowed. The application's `SlotWriter` queues validated writes for the next batch. `OnSlotsChange` coalesces changes so services can avoid polling.

`FontService.Load` opens the service's named font. `FontService.Render` returns immutable output with logical dimensions. Width controls wrapping, positive dimensions clip and zero leaves that axis unbounded. In the reply handler, store the output in a visual slot.

```go
// Reply handles are borrowed; SetVisual retains an independent slot lease.
if result.Err != nil { return result.Err }
return label.SetVisual(result.Value.Output)
```

`SetVisual` takes its own lease and releases the previous output. An empty handle clears the slot. A successful `Reply` or `Out.Emit` transfers ownership of a `RenderOutputHandle` or `TextRenderResult`. Failure leaves it with the sender. Receivers borrow the output. Use `Retain` and `Release` for longer use. Unconnected, expired and cancelled deliveries release queued leases. The defaults are 512 leases and 128 cached entries per font. Handle `scene.ErrOutputCapacity`.

## Scene preparation, retention and overlays

```go
manager := app.Modules().Manager()
ready, err := manager.Preload(module.ScenePreloadRequest{Scene: "game.json"})
if err != nil { return err }
// Commit activation at a safe application boundary, reusing loaded entities.
return manager.Activate(ready, module.SceneActivationOptions{})
// The current scene can also call c.Switch; matching Ready instances are reused.
```

- Use `Manager.Switch` to queue a transition or `c.Switch` from a scene handler. Module calls return `ErrOwnership`. Preparation moves through Loading and Ready before activation. Its clock, queue and requests are independent. Startup defaults to 32 batches and 4096 events. Ready scenes skip normal updates and drawing.
- `Preload` blocks. For a loading screen, keep the result of `BeginPreload` and call `Advance(budget)` on the owning thread at safe frame boundaries. Installation, callbacks and layout may exceed the budget. Once ready, pass `preloader.Scene()` to `Activate`. Use `Discard` to cancel or release an unused scene.
- `Enter` precedes first activation. The default exit policy destroys the departing scene. Set `"exitPolicy":"retain"` to keep behaviors, slots and leases through `Exit` and `Suspend`. `Resume` skips installation and startup. Overlays keep the background visible while pausing its input, simulation, animation and managed resources.
- A committed departure discards undelivered events, writes and requests. Live scenes still receive `scene.switch.result`. Each switch reserves two notifications within `CommandCapacity`. Dispatch pending results before retrying `ErrCommandFull`. Nested switches or reentrant dispatch can return `ErrBusy`.
- Before commit, failure keeps the source active. After commit the destination remains active even on cleanup errors. The host and live scenes receive the error through the step result and `SceneSwitchResult.Err`. Check `Manager.Active()` before retrying. `App.Destroy` closes the runtime.

## Verification

```sh
go test . ./module ./project ./editor/cmd/onix -count=1
go test ./scene -run 'Test(RenderOutput|Text2D|DrawScreenText2D)' -count=1
go test ./editor -run '^(TestWorkspace|TestModuleBuild)' -count=1
go test ./module -run '^$' -bench 'Benchmark(TypedPorts|Prefab|Dispatch|SlotUpdate|StructuredSlotEvent|RequestReply|VisualReply|CachedFontRequest)$' -benchtime=200ms -benchmem
```
