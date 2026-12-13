# 3D viewport

The module editor has a grid, world axes, gradient sky, studio environment and
orientation widget. Its independent camera keeps navigation and display settings
separate from module data and scene cameras.

- Middle or right drag: orbit. Shift + middle drag: pan. Wheel: zoom.
- F: focus the selected module. O: toggle perspective and orthographic projection.
- Click the positive or negative X/Y/Z widget to align an orthographic view.
  Clicking the facing direction flips it. Drag to orbit; Esc cancels the rotation.
- Q selects modules or local elements. W moves along a world axis or freely
  in the view plane by dragging the center, model or selected box edge.
- E rotates around the colored Euler rings. R scales along a local axis.
  Drag the center square for uniform scale. Esc cancels a drag. Releasing
  commits a single undo step to the instance or edited definition.
- Ctrl+G toggles snapping. Axis moves snap to the world grid. Free moves
  snap to placement coordinates. Rotation snaps in 15° increments and
  scaling in tenths of the starting scale.
- Cameras show a wireframe frustum and an up-direction triangle. Lights show rings,
  sun rays, spot cones or area outlines. Selected outlines turn orange and support
  dragging, snapping, undo and focus. Local editing moves individual lights/cameras.

The upper-left toolbar groups selection, transforms and framing, followed by
snapping, grid, camera and light helpers, scene lighting and view settings.
Hiding helpers also disables stroke picking. The settings button opens two tabs.

| Tab | Settings |
| --- | --- |
| Display | Gradient sky, gray, environment or source-default background; automatic or fixed snap step; 1x/2x supersampling; projection; preview ground; automatic/XZ/XY/YZ grid plane |
| Lighting | Studio/scene lighting; environment source camera; environment intensity, rotation and exposure; shadows off/1024/2048 |

A four-vertex grid computes antialiasing, decimal scale transitions, distance and
view-angle fading in the shader. Infinite positive/negative world axes use a fixed
pixel width and share scene depth. Automatic orthographic grids align to the view.

The studio environment uses prebaked `resources/environment/studio.png`. Empty
canvases skip module resource initialization. Vulkan pipelines are created lazily;
grid, axes, sky and unlit content use lightweight shaders. Switching canvases retains
resources; stable draws reuse caches and fixed arrays.

Visual acceptance is manual. Automated tests cover switching, orientation,
orthographic dragging, depth, resource isolation and zero allocations in warm frames.
