# 2D and 3D rendering pipeline

[简体中文](render-path.zh-CN.md) · [Documentation](../README.md)

## From a frame to the screen

```mermaid
flowchart TD
    W["Window event, redraw request or deadline"] --> S["App.Step binds device and canvas, syncs viewport"]
    S --> I{"Can sleep on demand?"}
    I -->|Yes| WAIT["Wait for event or deadline"]
    I -->|No| U["Input, fixed ticks and frame update"]
    U --> G{"Draw due and requested?"}
    G -->|No| SKIP["End step without Present"]
    G -->|Yes| CAM["StageRender syncs transforms and orders active cameras"]
    CAM --> TWO["2D extracts or reuses ordered draws"]
    CAM --> THREE["3D extracts views, prepares resources and sorts queues"]
    TWO --> LOOP["Iterate by scene order, camera order and entity ID"]
    THREE --> LOOP
    LOOP --> R["Run registered camera renderer, such as 3D"]
    R --> L["Draw matching 2D world or UI content"]
    L --> NEXT{"More cameras?"}
    NEXT -->|Yes| R
    NEXT -->|No| F["Canvas.FinishFrame submits remaining batches"]
    F --> P["Window calls Device.Present"]
```

The optional 2D and 3D systems share an ordered camera list. Native HTML computes styles and layout during updates and publishes UI entities or `UIPaintList2D` for 2D extraction. Later draws can sample offscreen targets. A change of target, state or primitive can flush the canvas mid-frame. See the [frame loop](../../app_ecs.go), [system dependencies](../../app_systems.go), [HTML paint lists](../../ui/html/paint_list.go), [camera extraction](../../scene/render_world.go), [camera execution](../../scene/render_registered.go), [canvas](../../graphics/canvas2d.go) and [presentation](../../window/event_loop.go).

Sprites and shapes use separate instance batches. 3D merges consecutive compatible mesh instances. For textures and static meshes, `RenderHandleFor(device)` returns the device handle and upload error. `DrawMeshes` submits ordinary and deformed geometry. GPU deformation uses `SetMeshDeformation` for static data and `MeshBatch3D.Deformations` for animation parameters. Other drivers use dynamic CPU geometry. Vulkan submits command buffers before presenting the swapchain image. See the [device interface](../../render/device.go), [mesh batching](../../scene/render3d/renderer.go) and [Vulkan submission](../../render/vulkan_native.c).

[Offscreen targets](../../render/target.go) keep attachments per device. Pair `BeginFor(device, clear)` with `End()` on the same device. End the current draw before switching devices. A new device can use the target after the old device is destroyed. After resize, each device updates its attachments on next use.

Read pixels using `ReadFor(device, region, dst)`. Both readback and upload use `render.TextureRegion` with the origin at top left. Allocate exactly width × height × bytes per pixel. R8 uses one byte, RGBA8 and Uint32 use four.

### 2D drawing and composition

| Change | CPU work | Output |
| --- | --- | --- |
| Static cacheable UI, redraw requested | Reuse retained tree and tiles | Sample the cached texture with one fullscreen quad if slots have stayed in place. |
| Local color, movement or visibility change | Track old and new bounds and occlusion. Membership or order changes can force a rebuild. | Redraw dirty tiles with clipping and composite. Fully occluded changes may need no redraw. |
| Small single-axis scroll | Track a shared clip and displacement for consecutive draws. | Shift the sampling window for whole pixels. Redraw at the buffer edge or reuse geometry for fractional moves. |
| Static UI above 3D or a changing background | Select an independently compositable sequence. | Blend the premultiplied layer in its original draw order. |
| Dense or uncacheable changes | Collect and sort when necessary. Reuse valid retained items. | Filter by camera and submit sprite, shape and mesh batches in order. |

For a single sprite or shape driven directly by its entity transform, fractional translation can update bounds and position in place. Text may need a new glyph raster phase and rotation can require geometry extraction. Sparse changes re-extract affected nodes. A change in draw count or sort keys triggers a rebuild. See the [retained tree](../../scene/render_retained2d.go).

Already ordered items stay in place. Otherwise the renderer checks the previous index order against current keys before sorting again. Sparse updates mark damage by draw position. After snapshot growth, fragments bind to the new storage. `UIPaintList2D` allocates glyph layout and raster caches only for text slots. See [sorting](../../scene/render_phase2d.go), [snapshots](../../scene/render_storage2d.go) and [UI paint lists](../../scene/ui_paint_list2d.go).

Composition uses premultiplied alpha. Each camera/scene pair retains at most one RGBA8 target. All targets share `CompositeSettings2D.MaxCacheBytes`, default 64 MiB. When space runs out, use tiles or direct drawing. Removing a camera, switching devices or disabling composition releases the target.

- **Physical tiles.** The first 2D camera with an opaque clear can split pure UI into 128 × 128 physical pixels. Layout, projection and glyph positions stay logical. Keep slots fixed when relocation would change glyph sampling. Draw a single small item directly.
- **[Scroll layers](../../scene/render_scroll2d.go).** At least 64 consecutive draws must share a fixed rectangular clip and move by at most 32 logical units along one axis. Prepaint up to 128 physical pixels at each end as budget allows. Cached sampling needs integer viewport scale and pixel-aligned offsets and clips. Odd pixel steps can require two alignments for derivative-based antialiasing. Ordinary single-level sprites need one. Fractional moves can redraw directly until motion stops. Input and layout use live transforms.
- **[Transparent UI layers](../../scene/render_layer2d.go).** Cache the longest eligible sequence over a background. World content, dynamic textures, custom shaders and background-dependent LCD text keep their places. Clear and redraw the whole layer on changes to prevent stale pixels.

Ordinary tiles can reuse translated pixels. When more than half the tiles cannot be reused for two consecutive frames, preparation can pause for up to eight frames. Motion stopping or a view change triggers immediate reevaluation. Direct drawing keeps hashes for estimation and refreshes invalidated pixels when composition resumes. See [fallback](../../scene/render_composite2d.go) and [local damage](../../scene/render_composite_damage2d.go).

### Geometry and effects for a 3D camera

```mermaid
flowchart TD
    M["Light and mesh candidates"] --> V["Cull submeshes for camera and shadow views"]
    V --> B["Prepare resources and sort opaque and transparent queues"]
    B --> H["Render shadow atlas if enabled"]
    H --> AO["Render SSAO depth if enabled"]
    AO --> SSR{"SSR enabled?"}
    SSR -->|No| MAIN["Draw opaque and transparent geometry"]
    SSR -->|Yes| REF["Depth, radiance, optional AO and reflection resolve"]
    REF --> T["Draw remaining custom and transparent geometry"]
    MAIN --> AA["Apply FXAA to camera target if enabled"]
    T --> AA
```

Draw transparent objects back to front. Offscreen objects can cast visible shadows. A point light needs six shadow views and a directional light one per cascade. FXAA processes the camera color before UI. See [extraction and drawing](../../scene/render3d/renderer.go), [shadows](../../scene/render3d/shadows.go), [SSAO](../../scene/render3d/ssao.go), [SSR](../../scene/render3d/ssr.go) and [FXAA](../../scene/render3d/fxaa.go).

Cameras share world bounding spheres for static meshes but cull separately. Extraction checks entity, mesh, transform and local bounds. Layer, parent and structural changes invalidate candidates. The last two material slots can share snapshots and prepared handles. Mesh handles remain separate so picking and main views can use different deformation paths. Joint updates skip unchanged scopes, structures, transforms, bindings, parents and activity. See [multiview tests](../../scene/render3d/snapshot_test.go).

## Performance measurement

```sh
go test ./scene -run '^$' -bench '^BenchmarkIncrementalRender2D$/^10000$' -benchtime=300ms -benchmem -count=3
go test ./scene -run '^$' -bench '^BenchmarkCompositeScrollLayer2D$' -benchtime=300ms -benchmem -count=3
go test ./scene/render3d -run '^$' -bench '^BenchmarkRender3DPreparedFrame$/^1000$' -benchtime=300ms -benchmem -count=3
go test ./scene/render3d -run '^$' -bench '^Benchmark(MeshDeformationUpdate|PreparedSnapshotMemory)$' -benchtime=300ms -benchmem -count=3
```

`allMixed` recolors all items with stable sort keys and a collection order different from drawing order. `half` moves the list by half a physical pixel. Skeletal benchmarks separate `static` frames from `moving` frames with one shared joint changing. `snapshot-reserved-B` measures reserved storage for snapshots, material slots and view lists. Mock-driver timings exclude GPU execution and Present waits.

Keep scene, resolution, backend and quality fixed. Report median and p95 CPU time, Go allocations, draw calls, uploaded bytes and dirty tile pixels. Measure GPU passes and Present waits separately. Compare static, sparse, dense and multicamera cases. Check ordering, pixels and device recreation with [submission statistics](../../render/statistics.go), [composition tests](../../scene/render_composite_damage2d_test.go) and [3D tests](../../scene/render3d/renderer_test.go).
