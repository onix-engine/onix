# Onix documentation

[简体中文](README.zh-CN.md) · [Quick start](../README.md#quick-start) · [Examples](../README.md#examples)

## Build an application

1. [Create and validate a project](project/module-system-authoring.md). Edit a scene, place module instances and connect typed inputs and outputs.
2. [Implement module behavior](project/module-runtime.md). Choose between fixed updates and frame updates, send requests and switch scenes.
3. [Package resources](project/resource-packages.md). Decide which assets ship with the app and which load on demand.

## Add features

| Task | Guide |
| --- | --- |
| Draw a UI or embed a browser | [Native HTML and scrolling](ui/html.md) · [WebView and JavaScript](ui/webview.md) |
| Style text and animate controls | [System fonts](ui/system-fonts.md) · [CSS animations and transitions](ui/html-css-animations.md) |
| Handle touch movement | [Virtual joystick](ui/virtual-joystick.md) |
| Simulate collisions and rigid bodies | [2D physics](physics/physics2d.md) · [3D physics](physics/physics3d.md) |
| Light a scene or customize shading | [3D lighting and materials](rendering/render-lighting.md) · [Custom shaders](rendering/custom-shaders.md) |

## Build for a platform

Check the [release targets](../README.md#release-platforms) and [graphics backends](platform/desktop-builds.md#graphics-backends) before packaging.

- [Linux, Windows and macOS installers](platform/desktop-builds.md) · [Linux DRM/KMS direct display](platform/linux-drm.md)
- [Android APKs](platform/android-builds.md) · [HarmonyOS HAPs](platform/harmonyos-builds.md) · [iOS host integration](../editor/templates/ios/host/README.md)
- [WeChat Mini Game startup](platform/wechat.md) · [Web package delivery](project/resource-packages.md#local-and-remote-delivery)

## Develop the engine

| Question | Guide |
| --- | --- |
| Which code runs in a tick or a frame? | [Engine design and scheduling](engine/design.md) |
| When can I keep a reference or change an entity? | [ECS access and ownership](engine/ecs-api-design.md) |
| How do camera passes reach the screen? | [2D and 3D rendering pipeline](rendering/render-path.md) |
| How do I measure a change? | [Performance guide](engine/performance.md) · [Chromium compatibility fixtures](../tests/htmlcompat/README.md) |

See the [repository guidelines](../AGENTS.md) before contributing. Keep each English `name.md` beside its Simplified Chinese `name.zh-CN.md`. Update both pages, their examples and the two indexes together.
