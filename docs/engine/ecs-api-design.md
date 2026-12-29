# ECS API and ownership

[简体中文](ecs-api-design.zh-CN.md) · [Documentation](../README.md)

Use a world to create entities and manage their components. Keep each entity with its original world. Use [module content](../project/module-runtime.md) for entities owned by a module.

## Access and iteration

| Operation | Result and lifetime |
| --- | --- |
| `Get`, `GetResource` | Return a copy and a presence flag. |
| `GetRef`, `GetResourceRef` | Borrow a read-only `*T` by convention. A missing value returns nil. A stored nil pointer still has an address. |
| `GetMut`, `GetResourceMut` | Borrow for writing. Mutable component access records a change. `MustMut` diagnoses a missing component by entity and type. |
| `BindComponent[T]()` | Cache the binding for repeated lookups. Reacquire `Row(entity)` after structural edits. |

Iterate typed query views with `.All`. Use `Get` to copy, `Ref` to read and `Mut` to write. `CommitComponent` compares comparable values before writing. Keep borrows inside the iteration and queue structural changes.

`QueryEntities` and `ChangedEntities` return `EntityQuery`. Use `In` to borrow an ordered list of checked entities or `Unscoped` to bypass the current scope. `QueryScopeKey` returns the active scope and membership revision. The second result of `ComponentRevision[T]()` tracks storage changes.

`MessageReader.All` advances the cursor before each iteration and lends a message pointer. Breaking preserves unread messages. Copy any data you need to keep. `Discard` skips the reader's current messages in constant time and leaves other readers untouched.

## Frame maintenance and query scopes

`App.Step` calls `World.Maintain` after drawing. When driving a world directly, call it once per frame after finishing all iterators, rows, component references and drawing snapshots. Maintenance can move storage while preserving archetype and column identity.

`QueryScope.Reset(nil)` clears members and cached state. `ReleaseCache` keeps the borrowed member list but drops compiled membership and scoped values. An unused scope releases its cache after 30 maintenance calls. Reacquire scoped values after retirement.

## Typed creation and structural changes

Use `Bundle` for dynamic content. For repeated creation, reuse a `PreparedBundle` or typed spawner. `NodeSpawner[T]` binds the UI node layout once. Call `Reserve` for the expected burst and pass `NodeOptions` and content to `Spawn`. Nodes default to visible with a top-left anchor. Fixed component types must be unique.

`PrepareRemoval` and `NewPatch1` through `NewPatch8` bind to a world. Use `Apply` immediately or `Queue(world.Commands(), entity, ...)` during iteration. Removing a missing component or using a stale entity for pure removal returns false without advancing the change clock. Cleanup hooks see the complete source row. Retained components preserve their Added and Changed ticks.

`FlushCommands` runs commands in order, including commands appended by builders and cleanup hooks. Recursive flushes panic. Errors and panics release pending reservations and payloads. Completed operations and external hook effects remain visible.

## UI updates and lookup

Use `SetIfChanged` for comparable values. `SetText`, `SetPosition` and `SetSize` compare only the fields they update, preserving layout caches and unrelated transforms. Cache handles at installation, apply the first value and compare later values before formatting. Check for absence separately if it is an error.

`html.ControlByID` looks up the first matching ID in document order within a surface. A node may have no entity before synchronization. Recheck after DOM replacement, renaming or entity rebuild. Use control APIs for live text, selection and composition so edited values remain separate from attribute defaults. Use `FindPart` when template parts are unique.

## Package boundaries

```mermaid
flowchart TD
    App[onix / project] --> HTML[ui/html]
    App --> UI[ui]
    App --> Rendering[scene/render3d]
    HTML --> UI
    HTML --> Scene[scene shared geometry and basic 2D runtime]
    UI --> Scene
    Rendering --> Scene
    Scene --> ECS[ecs]
    HTML --> ECS
    UI --> ECS
    Rendering --> ECS
```

`ecs` owns storage, queries, commands, scheduling, resources and messages. `scene` owns hierarchy, transforms, visibility, cameras, shared geometry, input and animation. `ui` owns layout and controls, `ui/html` reconciles the DOM, and `scene/render3d` extracts 3D content and manages materials. `project` loads scenes and modules. `onix` assembles the systems.

## Verification

Cover early exit, panic cleanup, change filters, nested queries, queued changes, entity generation reuse and swapped rows. Run `go test ./ecs`. Measure initialization separately from [warm paths](performance.md).
