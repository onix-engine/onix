# Engine Design

[English](design.md) | [简体中文](design.zh-CN.md)

## Ownership and boundaries

- The application loop owns ECS mutation, scheduling and rendering. Worker
  goroutines may request a frame, but must not mutate ECS state.
- A `World` owns component storage, resources, change ticks and query state.
  Structural edits go through World APIs and are deferred while queries borrow
  storage; cached entity handles must be checked against lifetime and ownership.
- A scene owns the instance tree, typed connections and prepared scene content.
  Each module owns its behavior, slots and private entities. Logic modules can
  use `"space":"none"` to skip spatial entities. Spatial modules can reuse a
  private `Prefab` to create many entities within one instance.
- `Out[T]` queues each event for the next dispatch. `State[T]` publishes the
  final changed value before structural edits commit. At mount the runtime
  orders state publishers by dependency and allocates snapshot storage only
  for connected outputs. Dynamic messages and requests handle destinations
  selected at runtime.
- A window owns its render device and canvas. GPU resources keep residency per
  device; CPU-backed resources can be prepared before upload. GPU-only and
  external resources cannot be recreated on a different device without an
  importer or CPU data.

## Scheduling and preparation

Continuous updates are the default. On-demand scheduling is opt-in and requires
all time-dependent work to report activity or schedule a deadline. Input,
explicit render requests, tracked ECS changes and active effects wake the loop.
CPU resource preparation may happen off the render thread; GPU upload is queued
to the owning device and is bounded by the caller's upload budget.

Each module runtime has one foreground scene. Preparation uses a separate
queue and clock. Exit and suspend hooks commit their state and entity changes
before the scene leaves the foreground. A successful transition cancels
undelivered work and releases queued output leases. Only engine switch results
for live scenes can cross that boundary. Each switch reserves room for both
notifications so a full application queue preserves delivery order and
results. Resource or cleanup errors after commit reach the host and the
scenes while the new foreground remains active.

Scenes control activity and visibility at their UI and world roots. Children
keep their local settings. An overlay background can render while simulation
and input are paused. Use `scene.IsVisible`, `scene.IsActive` and
`scene.IsInteractive` to read the effective flags inherited from the hierarchy.

## Rendering and HTML

Transforms are synchronized before camera extraction. Extraction determines
stable draw order; later camera filtering and drawing preserve that order.
Rendering APIs use an explicit window/device context rather than a process-wide
implicit device. Resource disposal runs through the owning driver.

The HTML subsystem keeps DOM/layout state separate from emitted UI/render state.
Local mutations should update affected nodes and ancestors while preserving
document order and browser behavior. CSS and HTML changes must follow W3C rules
and match Chromium fixtures; unsupported behavior should be explicit rather
than silently approximated.

## Further reading

- [ECS API design](ecs-api-design.md)
- [Module authoring and lifecycle](../project/module-system-authoring.md)
- [Resource package ownership](../project/resource-packages.md)
- [Rendering and lighting](../rendering/render-lighting.md)
- [Rendering pipeline (简体中文)](../rendering/render-path.zh-CN.md)
- [Native HTML and scrolling](../ui/html.md)
- [HTML compatibility fixtures](../../tests/htmlcompat/README.md)
- [Performance contracts](performance.md)
