# Build and load resource packages

[简体中文](resource-packages.zh-CN.md) · [Documentation](../README.md)

Run the builder from the engine checkout. Replace the platform and project path for your target.

```sh
go run ./editor/cmd/onix build -platform linux -mode release ./examples/2048
```

The default output is `resources/catalog.bin` and `resources/base.dat`. The base package contains `resources/modules.bin` and resources outside named packages. A direct `go build -tags onix_release` expects a mounted binary project and skips automatic preprocessing and trimming.

## Build resources only

In **Build Project**, select **Resources Only**. Match the platform, Debug or Release mode, and renderer of the existing app, then click **Build Resources**. The equivalent CLI command for a WebGL release is

```sh
go run ./editor/cmd/onix build -resources-only -platform web -mode release -backend webgl ./examples/2048
```

This mode reuses resource preprocessing and the incremental cache. It skips Go source generation, app compilation, and platform packaging. Find `catalog.bin` and local `*.dat` files under the project's `dist/resources/<platform>-<mode>/`. Remote packages still go to `dist/remote/<platform>-<mode>/`. Changing the renderer updates the same output directory.

For desktop and Web apps, deploy the new `catalog.bin` and changed `.dat` files together to the app's resource directory, then restart the app or reload the page. Use **Full Project** to update embedded native mobile resources or to change module data structures, Go behavior, or required engine features.

## Paths and configuration

Edit **Project Settings → Resource Packages** or `resources/packages.json`. This example bundles shared assets and downloads chapter 1 on demand.

```json
{
  "keep": ["game/resources/runtime/**"],
  "packages": [
    {
      "name": "common",
      "include": ["game/resources/common/**"],
      "required": true
    },
    {
      "name": "chapter-1",
      "url": "https://cdn.example.com/web/v1/chapter-1.dat",
      "include": ["game/resources/chapters/01/**"],
      "exclude": ["game/resources/chapters/01/source/**"],
      "dependencies": ["common"]
    }
  ]
}
```

- Use project-relative logical paths with `/`. Scene list entries are relative to `resources/`. References inside atlases, glTF and other assets resolve relative to the referring file. Keep files inside the owning module. glTF dependencies come from buffer and image URIs.
- `keep` retains dynamic files the scanner cannot find. `include` collects and assigns files. Each include must match. `exclude` removes matches. A file can belong to only one named package. Use `*`, `?` and character classes within a segment, `**` across directories.
- Names accept lowercase letters, digits, hyphens and underscores. Every package depends on `base`. Startup loads `base`, required packages and their transitive dependencies. Mark entry assets `required`. Other packages are optional by default.

```text
resources/
  catalog.bin
  base.dat
  common.dat

dist/remote/web-release/
  chapter-1.dat
```

## Local and remote delivery

Leave `url` empty to bundle a package. For remote delivery set the complete HTTPS URL of the target `.dat` file. Catalog URLs are public. Keep credentials out of them. Publish matching files from `dist/remote/<platform>-<mode>/` before shipping the build. Use distinct URLs for different content. Required remote dependencies must be cached or accessible at startup.

| Target | Optional bundled package | Download cache |
| --- | --- | --- |
| Desktop | Resource directory | OS user cache under `onix/packages` |
| Native mobile | Embedded bytes | App cache under `onix/packages` |
| Web | Fetch `resources/<name>.dat` | IndexedDB |
| WeChat | Game filesystem | `wx.env.USER_DATA_PATH` |

Configure browser CORS for other origins and allow the request domain for `wx.request`. Keep WeChat startup images in bundled startup packages.

`Preload` downloads and verifies the package and dependencies. `Load` mounts them, downloading missing bytes. Load before scene preparation to avoid `resource.ErrPackageNotLoaded`. Both calls wait. From a JavaScript callback use a goroutine so network and IndexedDB operations can complete. Use `PreloadContext` or `LoadContext` for cancellation.

```go
manager, ok := resource.DefaultManager()
if !ok {
	return errors.New("package manager unavailable")
}
// While the player is in the lobby
if err := manager.Preload("chapter-1"); err != nil {
	return err
}
// Before entering chapter 1
if err := manager.Load("chapter-1"); err != nil {
	return err
}
blob, err := manager.OpenBlob("game/resources/chapters/01/map.bin")
if err != nil {
	return err
}
defer blob.Close()
data, err := blob.Bytes() // Immutable borrowed view; mmap does not copy
```

The generated native entry adds `remote.Fetch` when needed. Hand-written entries use `resource.OpenManager` or `resource.NewMemoryManager` for bundled files. For remote packages pass `remote.Fetch` or a `resource.PackageFetcher` to `resource.OpenRemoteManager` or `resource.NewRemoteMemoryManager`. The manager owns the stream. Global helpers include `resource.PreloadDefaultPackage` and `resource.LoadDefaultPackage`.

Downloads and first cache reads verify size and SHA-256. Invalid cached files trigger a fresh download. Preload reports storage failures. On Web and WeChat a direct load can still use verified bytes if caching fails. Unloading leaves cached files available until eviction.

## Build preprocessing

The builder validates definitions and paths, packages modules reachable from registered scenes, resolves scene and animation indices, and selects systems and decoders. Declare extra named `font`, `video`, `html` and `audio` loaders used by Go in `resources/project.json` under `engine.resources`. Declared model files must exist even with separate collision data. For collision-only models omit render paths and meshes.

Rigby2D skeletons and atlas metadata share a binary. TexturePacker atlases retain their logical paths. The builder uses smaller encodings for tilemaps, indices and lossless PNGs when possible. [Custom shaders](../rendering/custom-shaders.md) target the selected backend.

Keep the defaults for dynamic content. Use these keys in `resources/packages.json` only when their assumptions hold.

| Option | Release behavior |
| --- | --- |
| `dynamicPackages` | Keep the full manager for a base-only build that needs dynamic loading, the default manager or `ONIX_RESOURCE_DIR` catalog replacement. |
| `staticHTML` | Select capabilities from packaged markup and CSS. Keep dynamic mode for new runtime features or direct Web text input without declared controls. |
| `precompileHTML` | Ship a mutable DOM and parsed stylesheets alongside source. |
| `omitHTMLSource` | With precompilation, ship only the `.onix-dom` companion. Keep source for `Resources.HTML` or direct file reads. |
| `omitUnusedCSSParser` | With static and precompiled HTML, allow trimming if Go never supplies new styles. Packaged selectors still match class and attribute changes. |
| `omitMarkdownHighlighting` | Render fenced code as plain code while preserving whitespace and language classes. |

## Static scene rendering

`"staticScene": {}` allows release builds to omit unused cached text outputs and UI paint lists. The builder scans all registered scenes. Declare uses from Go inside `staticScene`.

| Field | When to set it to true |
| --- | --- |
| `renderOutputs`, `paintLists` | Keep a custom output consumer, font service or hand-built UI paint lists. |
| `ultraHDR` | Go supplies JPEG environments at runtime. Authored JPEG environments already retain the importer. |
| `omitPNGGlyphs` | All fonts and fallbacks work without PNG strikes, including color emoji. |
| `omitUnusedCFFGlyphs` | Fonts loaded by Go and system fallbacks do not need CFF/CFF2 outlines. |
| `omitUnusedTextLayout` | Static HTML provides all glyph positions. Leave off for Go-created text, custom controls and font services. |
| `omitUnusedUILayout` | Go creates no `ui.Layout` or `ui.Widget` components that need automatic layout. HTML and CSS layout remain available. |
| `omitUnusedUIScroll` | Go uses no `scene.UIScroll`, `SetNodeScroll` or `HTMLSetScroll`, and no system depends on `ui_scroll`. HTML projects also require `staticHTML` and no scrolling styles, select controls or editable text. |
| `omitUnusedSpriteLayers` | All layered sprites are declared. For Go-created layers keep the default or call `scene.RegisterSpriteLayersRenderer2D(world)`. |
| `omitUnusedEffectSnapshots` | No particles, tilemaps or Rigby2D are needed. Declare features used from Go. |

The two UI options work independently. The builder keeps both systems when a project enables `dynamicPackages`, native UI controls, Markdown or WebView, or when any registered scene declares a native layout.

## Incremental builds and file formats

The cache at `dist/.onix-resource-cache/<platform>-<mode>/` tracks reachable content, rules, target, mode and format versions. Reuse checks size and SHA-256. Cache metadata stays out of published builds.

`ONIXCAT3` maps paths to packages, URLs, dependencies and checksums. `ONIXDAT5` indexes byte ranges and aliases for direct reads. Matching 128-bit ContentID and size share a blob. SHA-256 verifies package integrity. Lazy asset checks use CRC32 and ContentID. Packages provide no encryption or signatures. Wasm Brotli compression is independent.

## Runtime ownership

Desktop readers use read-only mmap. Other targets use `ReaderAt`. Web and WeChat fetch whole packages into JavaScript and copy requested ranges into Wasm. Concurrent loads of the same package share I/O.

`Blob.Bytes` lends immutable bytes until close. `ReadAll` returns an owned copy. `Blob.Open` streams a bounded range. Close blobs before `Unload` or expect `ErrPackageInUse`. Required packages and dependencies of loaded packages stay mounted.

Textures share decoding and uploads by ContentID and `TextureOptions`. Fonts and Vulkan shaders can pin blobs until `Resources.Dispose`. Streaming clips retain sources through the last reader. Check `Manager.Statistics` for pins, bytes and load times and `Resources.Statistics` for cache activity. Retry a failed optional asset read after loading its package.
