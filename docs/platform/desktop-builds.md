# Desktop builds and installers

The Build Project panel supports Linux, Windows and macOS. Output lives under
`dist/<project-name>/<platform>/`, excluding the project's parent directories.
Every format includes binary `catalog.bin` and `.dat` resource packages. Staging,
generated Go source and `overlay.json` are removed after building. Release adds `onix_release` and reads preprocessed binary resources.
The builder selects the renderer and generates project-specific Go constants
and imports in the build overlay. The editor and authoring tools use
`github.com/onix-engine/onix/project/compiler` to compile source documents.

## Graphics backends

The Renderer row selects exactly one backend for the build. Defaults also apply
to direct `go build` commands without a renderer tag:

| Platform | Default | Other choices |
| --- | --- | --- |
| macOS | Metal | Vulkan, OpenGL |
| Linux | OpenGL | Vulkan |
| Windows | DirectX 11 | Vulkan, OpenGL |
| HarmonyOS | Vulkan (native ARM64) | WebGL 2 (ArkWeb) |
| Web | WebGPU | WebGL 2 |
| WeChat | WebGL 2 | — |

For direct builds, select one of `onix_metal`, `onix_vulkan`, `onix_directx`,
`onix_opengl`, `onix_webgpu`, or `onix_webgl`. For example:

```sh
go build -tags onix_vulkan ./path/to/app
go build -tags onix_opengl ./path/to/app
GOOS=js GOARCH=wasm go build -tags onix_webgl ./path/to/app
GOOS=js GOARCH=wasm go build -tags wechat,onix_webgl ./path/to/app
```

`editor.BuildOptions.Backend` accepts the corresponding `render.Backend` constant;
an empty value uses the platform default. `render.CompiledBackend` identifies the
compiled renderer. Conflicting or unsupported renderer tags fail compilation.
Only the selected implementation, native link libraries and builtin shaders are
compiled; custom shader packages and resource caches also use the selected
backend. Initialization errors are reported without loading another backend.
WebGL output excludes the WebGPU JavaScript bridge.

The Vulkan backend requires a Vulkan 1.1 device and loader. On macOS it requires MoltenVK; OpenGL uses the system OpenGL framework.
Linux OpenGL uses GLX through X11/XWayland and requires OpenGL development
libraries. Windows OpenGL uses WGL. Android defaults to Vulkan and can select
OpenGL ES with `onix_opengl`. The Metal backend requires a Metal 3 GPU with
Tier 2 argument buffers on macOS 13.3+ or iOS 16+. Built-in and project shaders
target Metal Shading Language 3.0.

DirectX embeds precompiled DXBC. The driver creates mesh and picking programs
independently on first use, so 2D-only applications can omit both shader sets.
After editing the WGSL sources, regenerate HLSL with
`go run ./render/internal/hlslgen`, then compile the bytecode on Windows with
`go run ./render/internal/dxbcgen`. Run `go generate ./render`
after changing any built-in mesh shader source or bytecode to refresh the
lossless shader packs. Custom shaders compile from their packaged HLSL when loaded.

## Application icon

Set App Icon in Project Settings to a PNG or SVG relative to the project's
`resources/` directory. The default is the editor's
`resources/images/logo.svg`. SVG is rasterized directly at each target size for
ICO, ICNS or PNG packaging on Windows, macOS, Android, iOS and WeChat. Linux and
Web retain SVG. Web additionally generates an Apple touch PNG.

## WeChat Mini Game startup

The launcher draws the app icon and a progress bar on the project's clear
color before loading packages and WebAssembly. It passes the visible canvas
and its WebGL 2 context to the game. Deploy the entire `dist/wechat/` folder
together so the launcher, runtime and game agree on the canvas handoff.

`editor.DefaultBuildOptions` sets `WeChatInitialMemoryMiB` to 96 and
`WeChatMemoryLimitMiB` to 72. The first setting requests a single Wasm
memory growth before Go starts. If the host rejects it, startup continues
with the original memory. The second sets Go's soft GC target. Set either
field to zero to disable that hint. Filter the console for `[Onix]` to see
startup stages, elapsed time and Wasm memory on memory warnings. The reported
size excludes host and GPU allocations.

For large static WebP textures needed on the first screen, set
`BuildOptions.WeChatStartupImages` to their packed paths, such as
`resources/game/art/board.webp`. Keep this list small. The launcher decodes
these files concurrently with Wasm compilation, using byte ranges in the
existing required packages. GPU-only module sprites can upload the resulting
images directly. Missing host support, invalid dimensions, a 1.2 second
timeout or an unsuccessful upload leaves the regular Go decoder available.
CPU-readable textures still use the configured decoder.

In the console, `native WebP` reports how many images decoded successfully.
The `total` value on `first frame` measures elapsed time from the game entry
point through the first successful present. The preceding stage times separate
Go and project initialization, WebGL setup, resource loading and module setup.

## Linux

Portable output is `<AppName>-linux-<arch>.tar.gz`, containing the executable and
adjacent `resources/`. Directories and executables use mode `0755`, resources
`0644`. A project-root `THIRD_PARTY_NOTICES.md` is copied to the application root.

Linux builds require a Linux host and CGO development libraries for X11, Xext,
Xrender, Xi, Wayland including wayland-cursor, and xkbcommon. Output dynamically
links the target's graphics and C runtime libraries.

Native Wayland file drops require `wl_data_device_manager` v3. Clipboard transfers also work with v1 and v2.

## macOS

Applications target macOS 13.3 or later. Build with the macOS 13.3 SDK or a newer SDK.

App Bundle produces `<AppName>.app`. DMG first builds the app and uses `hdiutil`
to create `<AppName>.dmg` with an `/Applications` link, then removes the temporary
app. Executables live in `Contents/MacOS`, resources and third-party notices in
`Contents/Resources`, with a generated `Info.plist`.

The default Universal architecture includes Intel amd64 and Apple Silicon arm64;
select either separately to reduce size. Universal requires Xcode Command Line
Tools or osxcross `lipo`. App bundles can build on macOS or Linux with osxcross;
DMG requires macOS. Native macOS builds use ad-hoc signing. Developer ID signing,
notarization and stapling remain distribution/CI steps.

Linux cross-compilation also requires `VCPKG_ROOT` and static target `aom`,
`libvpx` and `libyuv` libraries. Default triplets are `x64-osx` / `arm64-osx`;
override with `ONIX_VCPKG_MACOS_TRIPLET`. Target include/lib directories pass to
CGO; codecs link into the app without extra codec dynamic libraries. For example:

```sh
vcpkg install --triplet x64-osx aom libvpx libyuv
```

An osxcross setup generally needs a custom triplet and chainload toolchain;
point `ONIX_VCPKG_MACOS_TRIPLET` at that triplet after installation.

## Windows

Portable produces `<AppName>-windows-<arch>.zip` with `<AppName>.exe`. MSI produces
`<AppName>.msi`, installs to 64-bit Program Files and creates a Start menu shortcut.
MSI packaging requires the WiX CLI. Windows desktop applications require Windows 10 version 1703 or later.
Missing tooling produces an installation error.

Windows builds and Play use MinGW-w64 on both Windows and Linux hosts. When
`VCPKG_ROOT` is set, default codec triplets are `x64-mingw-static` /
`arm64-mingw-static`; override with `ONIX_VCPKG_WINDOWS_TRIPLET`. These must match
the MinGW toolchain; MSVC `*-windows-static` libraries are not suitable. Linux
cross-compilation requires `VCPKG_ROOT` and static target codecs. For amd64:

```sh
vcpkg install --triplet x64-mingw-static aom libvpx libyuv
```

Codecs link statically, so ZIP/MSI packages need no extra codec DLLs. Both copy
the project's `THIRD_PARTY_NOTICES.md` when present.
