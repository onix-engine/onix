# Create a project and connect modules

[简体中文](module-system-authoring.zh-CN.md) · [Documentation](../README.md)

## Create and validate an independent project

Run these commands from the engine checkout. The first creates a sibling project. The second validates it without opening a window or writing generated files.

```sh
go run ./editor/cmd/onix new -width 750 -height 1624 ../my-game
go run ./editor/cmd/onix check ../my-game
```

```text
my-game/
  go.mod
  go.sum
  main.go
  onix_generated.go
  resources/
    project.json
    launch/
      logo.png
    scenes/
      main.json
```

The scene ID is its filename, here `main.json`. The new scene starts with an empty `modules` array. Configure the entry and optional ordering in `resources/project.json`. The editor discovers additional JSON scenes in `resources/scenes/`.

Creation stops if entry files already exist. Outside a parent Go module, the tool creates `go.mod` with a local engine replacement. Use `-module example.com/game -engine-dir /path/to/onix` for explicit paths or `-engine-version VERSION` for a published dependency. Projects inside a Go module use it directly.

You own `main.go`. **Save**, **Play**, **Build** and `generate` maintain `onix_generated.go`.

## Launch screen

New projects use `OnixRun` to show a launch screen before mounting packages. Replace `resources/launch/logo.png`, open **Project Settings → Launch Screen**, or add the following fields to `resources/project.json`.

```json
{
  "launch": {
    "enabled": true,
    "background": "#14161b",
    "logo": "launch/logo.png",
    "logoScale": 0.24,
    "fit": "cover",
    "progress": {"style": "spinner", "delay": 500, "color": "#ffffff"}
  }
}
```

- The screen is enabled by default. The background defaults to `clearColor` and the logo to `window.icon`. The logo's longest side takes up a fraction of the shorter screen dimension, set by `logoScale`. Use a small logo to keep the first draw fast.
- Both `logo` and the optional `backgroundImage` accept PNG, WebP or SVG paths relative to `resources/`. For the background, `cover` crops to fill, `contain` fits the whole image and `stretch` scales each axis independently.
- Set `progress.style` to `spinner`, `bar` or `none`. Both animations indicate activity. Set their foreground and track colors with `color` and `trackColor`. The animation delay in milliseconds defaults to 500 with artwork and 0 otherwise. The game can take over before the delay expires.

Set `launch.enabled` to `false` and regenerate to skip the screen and load the scene synchronously through `OnixRun`. In desktop, WeChat and HarmonyOS Vulkan releases, the builder can omit the PNG decoder if only the logo needs it. For logos up to 512 × 512, it tries lossless compression of the premultiplied pixels and keeps the original PNG if the result is too large.

For an existing project, run `go run ./editor/cmd/onix generate ../my-game` from the engine checkout. Replace the window, loading and run calls in `main.go` with this entry point, preserving custom app settings. Regenerate after changing window or launch settings and rebuild the host before publishing.

```go
func main() {
    if err := OnixRun(onix.NewApp()); err != nil {
        panic(err)
    }
}
```

Use a [custom entry point](module-runtime.md#mounting-and-scheduling) to record the first game presentation.

## Show your first sprite

Create `resources/card/mod.json` in the new project. This module draws a blue rectangle measuring 160 × 96 logical units without an image or Go behavior.

```json
{
  "space": "ui",
  "components": {
    "size": [160, 96],
    "sprite": {"texture": {"color": "#3264d9"}}
  }
}
```

Add an instance to the new project’s `resources/scenes/main.json`. The `id` identifies this instance in the scene. The `mod` path locates the definition from the project root.

```json
{
  "modules": [
    {"id": "card", "mod": "resources/card"}
  ]
}
```

Run the following from the engine checkout. Validation should report one scene and one module definition. Regenerate after changing Go declarations or engine features. In a new independent project, `go mod tidy` records the generated code’s indirect dependencies before the first run.

```sh
go run ./editor/cmd/onix check ../my-game
go run ./editor/cmd/onix generate ../my-game
cd ../my-game
go mod tidy
go run .
```

## Editor workflow

1. From the engine checkout run `go run ./editor/cmd/onix ../my-game` and choose a scene in **Scenes**. Create a definition or reuse one, then position, reparent or reorder its instances. Dragging changes placement and produces one undo step on release.
2. In **Mod**, edit placement, enabled/visible flags and slot overrides for one instance. Blank overrides inherit defaults. Definition edits affect all instances. Only visual slots have placement controls.
3. Choose **Connections → Add connection**. Pick **From** first. **To** lists methods accepting the same Go type. **Edit names** lets you type endpoints. **Refresh ports** rereads Go declarations without losing the draft. Finish incomplete declarations before running `check`.
4. Save with Ctrl+S. Ctrl+Z/Y undo and redo edits together with affected wiring. **Play** saves, validates, regenerates and runs from the project root. **Stop** ends the build or game. **Build** preprocesses and exports for the selected target.

Renaming or moving an instance preserves connections. Duplicating a subtree copies internal connections only. Deleting an instance removes its connections and leaves the definition intact. Copy as a new module to duplicate private files. The editor blocks deletion of referenced definitions and moves deleted files to `resources/.editor-trash` for undo.

Refresh discovers files and clears image caches. Reopen after a conflicting external edit. Preview uses data only. Text, atlases, animation and service output can be placeholders. Use Play to check behavior.

## Module resources and data

A module needs only `mod.json`. Start with `{}` or declare named resources using paths relative to the module directory.

```json
{
  "resources": {
    "ui": { "kind": "font", "path": "ui.ttf" },
    "metadata": { "kind": "data", "path": "custom/font-info.json" }
  }
}
```

Use `OpenResource` for declared names and `OpenFile` for private paths. Files must exist within the module. Absolute paths, backslashes, parent traversal, symlink escapes and cross-module file access fail validation. Modules cannot import each other's implementations. Put shared protocols in `contracts`.

| What to configure | Where it belongs |
| --- | --- |
| Application systems and platform services | `engine.features`, `app.InstallSystems[T]()` and `module.Host` |
| Instances, placement and connections | Scene JSON. Each instance has a scene-wide unique `id`, a `mod` path and optional `placement`, `slots` and `children`. |
| Shared definition | `mod.json` contains `space`, local transform, `components`, private `elements`, named resources, slots and optional `"behavior":"Mod"`. |
| Repeated objects in one instance | Prepare a private [prefab](module-runtime.md#private-entities-and-prefabs). |

Use `ui` (default) or `world` for spatial content. Position and scale take two or three finite numbers. Rotation takes a Z angle or three Euler angles in radians. Placement is independent of the local transform, so local animation leaves child placements unchanged.

For logic only, use `{"space":"none","behavior":"Mod"}`. Omit placement, visibility, transforms, elements, components and visual slots. `c.Root()` is zero and `c.Content()` is nil. Spatial children attach to the nearest spatial ancestor or scene root but are destroyed with their logical parent.

- `components.sprite.texture` accepts one of `color`, `image` or `atlas`. An atlas needs `frame`. The default sprite is white. `components.size` sets logical width and height for drawing, layout and hit testing. Otherwise the sprite uses its intrinsic size.
- `components.rigby2d.source` groups `id`, `skeleton`, `atlas` and `texture` for one page. Set `animation`, `loop`, `skin` and `speed` on the component. Each instance gets its own player. See the [Rigby2D gallery](../../examples/rigby2d_gallery/gallery/mod.json).
- Attach [custom shaders](../rendering/custom-shaders.md) to private elements. See [resource packages](resource-packages.md) for dynamically opened files.

## Typed connections

The [Flappy scene](../../examples/flappybird/resources/scenes/main.json) routes input through simulation to presentation. This smaller example needs no scene behavior.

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

Write endpoints as `instance.ExportedMember`. A bare name refers to scene behavior. The destination must be a pointer-receiver method with signature `func(*module.Context, T) error`. Use the same Go type at both ends. Go-only messages need no JSON schema or `RegisterValue`. The three snippets belong in separate module packages. The presentation module supplies its own `showScore` method.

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

| Delivery | When to use it |
| --- | --- |
| `$input` | Synchronous `module.Input` to declared receivers. Without a connection, route `module.InputTopic` from the scene's `OnMessage`. |
| `module.Out[T]` | Preserve each action. `Emit` queues one record for all enabled receivers in connection order. Events emitted during delivery wait for the next batch. |
| `module.State[T]` | Publish the final changed snapshot before structural edits commit. The first write publishes even zero. Equal snapshots are skipped. Outside a batch, `Set` publishes immediately. |
| `Send` or `BindRequester` | Choose a destination at runtime or request a reply. See [messages and requests](module-runtime.md#messages-and-requests). |

The runtime binds ports before `Install` and connects instances after all installations. Initial events can target later instances. State publishers run in dependency order and preserve first-write order within a layer. Changing a state already delivered in that pass returns `module.ErrStateCycle`. Use events for feedback. States require immutable, safely comparable values. Interfaces, render handles and text results are invalid even in nested fields. Unconnected outputs allocate no payload buffers or snapshots.

## Generation and release

`check` and `generate` validate instance names, ports, signatures and payload types. Errors identify the scene and connection index. Validation failure preserves existing generated files. Project types generate field-ordered structs and slot decoders in `contracts/onix_generated.go`.

Declare systems needed by Go-created content in `engine.features`. The generator scans registered scenes for required content, systems and decoders. For example, `render2d` selects the full 2D writer, `render3d` enables models and lighting, and `physics3d` enables rigid bodies and collision events. Regenerate after changing these requirements.

From the engine checkout, choose the command for your target.

```sh
go run ./editor/cmd/onix build -platform windows -mode release ../my-game
go run ./editor/cmd/onix build -platform web -mode release ../my-game
go run ./editor/cmd/onix build -platform android -mode release ../my-game
```

Release builds read `resources/modules.bin` from `base.dat`. Rebuild registration and packages together after schema changes. See [runtime and scene lifecycle](module-runtime.md), [resource packaging](resource-packages.md) and [example projects](../../examples/).
