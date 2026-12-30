# WeChat Mini Game startup

[简体中文](wechat.zh-CN.md) · [Documentation](../README.md)

The launcher uses the project's [launch screen settings](../project/module-system-authoring.md#launch-screen)
to draw the background, logo and loading animation before loading packages
and WebAssembly. It passes the visible canvas
and its WebGL 2 context to the game. Deploy the entire `dist/wechat/` folder
together so the launcher, runtime and game agree on the canvas handoff.

With `launch.enabled` set to `false`, the build omits the launch script.
The loader starts compiling Wasm immediately and Go creates the canvas.
Release builds merge nearby active Wasm data segments to improve Brotli
compression. The uncompressed module can grow slightly while the initial
memory contents stay the same.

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
point through the first successful game presentation. Launch frames do not
trigger this marker. The preceding stage times separate
Go and project initialization, WebGL setup, resource loading and module setup.
