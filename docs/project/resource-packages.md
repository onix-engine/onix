# Resource packaging and named packages

The builder collects resources reachable from project manifests, preprocesses them for the target and writes encoded blobs into indexed `.dat` files. Packages are neither ZIP nor an additional compression layer: `ReaderAt` and read-only mmap can address individual ranges directly.

Default output is `resources/catalog.bin` plus `resources/base.dat`. `ONIXCAT2` owns logical paths and records package names, files, size, SHA-256, dependencies, startup flags and resource size, CRC32 and 128-bit ContentID. `ONIXDAT5` indexes entry order, data ranges and alias flags without repeating logical paths. Matching ContentID and size share one blob. Sorted inputs produce reproducible output.

## Build preprocessing

For model indices and other `uint32` slices the packer uses signed differences
between consecutive values when the entire block is smaller, including its
marker. Both encodings decode directly into the destination slice.

Manifest decoding rejects unknown fields and invalid paths. Statically compilable structures become typed Onix binaries, avoiding runtime JSON field scanning and normalization. The scene compiler resolves hierarchy, camera references and animation bindings to indexes and precomputes component presence, base transforms, UI layout, colors and static rendering parameters. Numeric animation tracks validate on bundle load; texture keys resolve on scene preload or first instantiation.

Tilemap RLE is used only if smaller. The builder stores each Rigby2D skeleton and its atlas in one typed binary, including the texture filter settings. The package omits the original atlas. TexturePacker metadata becomes `ONIXATL1`. Release PNG recompression must preserve pixels and reduce size. Pure Go `github.com/gogpu/naga` compiles WGSL into Vulkan, Metal or WebGL2 target forms without CGO or external tools. Android retains Vulkan and GLSL ES fallback artifacts; WebGPU retains WGSL. Package configuration is build-only. Encoded media and platform shaders retain their formats; Wasm Brotli compression is unrelated to `.dat`.

The compiler validates every module definition. The packaged project includes only definitions referenced by registered scenes, including nested instances. Adding an unused definition leaves `resources/modules.bin` unchanged. A declared render model must exist even when the model supplies a separate collision file. For collision-only models, omit the render path and mesh.

The compiled project stores the resolved scene instances, element hierarchy and typed slots once. Release builds select named font, video, HTML and audio loaders from the modules used by all registered scenes. Declare additional named resource families (`font`, `video`, `html`, `audio`) used from Go in `resources/project.json` under `engine.resources`. Explicit `audio` enables the built-in audio formats for dynamic use. Otherwise the builder selects decoders from declared audio paths. JSON TexturePacker atlases referenced by components or named as atlas resources are compiled at their original logical paths.

Set `"staticHTML": true` in `resources/packages.json` when the packaged pages and styles cover every HTML capability the project uses. The release builder scans their markup and CSS to select features such as text editing, select controls, grid layout, floats and animation. Pages that use `float` or `clear`, or styles whose declarations cannot be determined at build time, retain float layout. Static builds retain HTML group compositing for opacity, filters, transitions and styles that cannot be resolved during the scan. Projects that introduce additional HTML or CSS features from Go or downloaded content should use the default dynamic configuration.

Static HTML builds can also omit the module image provider, CSS `calc()` and CSS-wide keywords when no packaged page or stylesheet uses them. The scan includes inline styles and inactive selectors. Dynamic-package builds keep these runtime features.

On the Web, static HTML releases omit the hidden text input and IME listeners when the packaged documents have no editable controls and the project uses no native controls. Buttons, keyboard events and touch events remain available. Keep the default dynamic configuration if Go code requests text input directly without declaring a text control.

Set `"precompileHTML": true` in `resources/packages.json` to compile declared HTML pages into mutable DOM trees and parsed stylesheets for release. Source and compiled forms are published together by default. Add `"omitHTMLSource": true` to publish only the `.onix-dom` companion in the page's package. The module HTML component reads that companion. Projects that read markup with `Resources.HTML` or by file path should retain the source. Debug builds use the original pages.

With `staticHTML` and `precompileHTML` enabled, set `"omitUnusedCSSParser": true` when Go code never writes inline styles or supplies new CSS at runtime. Class, attribute and interaction changes still match the packaged selectors. The release builder checks all compiled sheets together with the default rules. It keeps the general declaration parser for inline styles, external stylesheets, dynamic packages, keyframes and declarations the smaller runtime cannot evaluate. The resource cache records this decision.

Markdown code fences use the built-in language rules in `internal/textmate`. Unrecognized language IDs render as plain code. Projects using `ui-markdown` can set `"omitMarkdownHighlighting": true` in `resources/packages.json` to render fenced code blocks as plain code in release builds. Language classes, escaped code and whitespace are preserved. This omits the built-in Onix tokenizer and syntax themes from the Markdown renderer. Debug builds use the standard highlighter. Standalone Go builds can select the same renderer with `-tags onix_no_markdown_highlighting`.

A release with only `base.dat` mounts a single indexed reader. Named packages and debug builds select the full manager. For single-package releases set `"dynamicPackages": true` in `resources/packages.json` if your code or a dependency uses the default manager, loads packages dynamically, or replaces the catalog via `ONIX_RESOURCE_DIR`. The build does not inspect Go dependencies to infer this setting.

## Incremental builds

Cache output is `<project>/dist/.onix-resource-cache/<platform>-<mode>/`. Fingerprints cover reachable input content, package rules, target, mode, pipeline version and catalog/package versions. Reuse verifies size and SHA-256 before skipping preprocessing and packaging. Cache metadata reports fingerprints, files and bytes per package, stored blobs, deduplication savings and format versions; it is excluded from published output.

## Paths and configuration

Logical paths use `/`. Absolute paths, backslashes and escapes outside the repository resource root are rejected. Project resource references use the project root. Permitted `../` references must remain inside that root boundary. Scene-list paths are relative to `resources/`. Internal atlas, glTF, OBJ, MTL and JSON references resolve only relative to the referring file. glTF/GLB dependencies come from `buffers[].uri` and `images[].uri`, never names, descriptions or extras.

Resources unmatched by named packages enter `base.dat`. Configure `resources/packages.json`, also editable through Project Settings → Resource Packages. `*`, `?` and character classes match one segment; `**` spans levels. Every include must match a file, and a file cannot belong to two named packages. Named packages automatically depend on `base`.

`keep` retains untraceable dynamic paths. `name` accepts lowercase letters, digits, `-` and `_`. `include` is required and both collects files and assigns ownership; `exclude` subtracts matches. `dependencies` must load first. `required` defaults to false and marks startup packages. Dynamic files already included by a package need no duplicate keep rule. Startup manifests and package configuration are assigned to base.

## Static scene rendering

For a release using `staticScene`, a JPEG camera environment in any registered scene retains the Ultra HDR importer. Set `"staticScene": {"ultraHDR": true}` in `resources/packages.json` when Go code supplies JPEG environments at runtime. Dynamic-package builds also retain the importer.

Set `"staticScene": {"omitPNGGlyphs": true}` only when the project and its system font fallbacks can use outlines or layered COLR glyphs exclusively. This omits embedded PNG strikes (sbix and CBDT), including some color emoji, in static releases. Image resources select their own decoders. Debug and dynamic-package builds retain PNG glyphs.

Set `"omitUnusedCFFGlyphs": true` inside `staticScene` only when fonts loaded from Go and system fallbacks can work without CFF or CFF2 outlines. The release builder checks the packaged font directories and retains both parsers for collections, CFF fonts and unknown formats. Debug and dynamic-package builds retain both parsers.

Set `"omitUnusedTextLayout": true` inside `staticScene` when all text comes from static HTML with glyph positions supplied by CSS layout. The builder keeps general layout for authored text, native controls, editable HTML, forms, selects and explicit render outputs. Leave this option off for Go-created text, custom control fonts or a module font service. Text without current glyph positions cannot render in a prelayout-only build.

Add `"staticScene": {}` to `resources/packages.json` to let release builds omit unused cached text outputs and UI paint lists. Visual slots and declared font resources keep cached outputs. HTML components and the `ui-html` and `ui-markdown` engine features keep paint lists. The builder checks modules used by every registered scene, including their child elements.

Declare any additional use from Go in the same object, for example `"staticScene": {"renderOutputs": true}` for a custom output consumer or font service, or `{"paintLists": true}` for hand-built UI paint lists. Projects that omit `staticScene`, and debug builds, include both capabilities. Standalone Go applications can select the same release configuration with the build tags `onix_release,onix_no_render_outputs,onix_no_paint_lists`, removing either omission tag when the application uses that feature.

Set `"omitUnusedSpriteLayers": true` inside `staticScene` when all layered sprites are accounted for by the project. Release builds then omit the default layered-sprite renderer where possible. The builder retains it for authored layout, native controls, Markdown and HTML that can contain images. With `staticHTML`, packaged pages without images can omit it. Go code that creates `scene.SpriteLayers2D` can keep the default setting or explicitly call `scene.RegisterSpriteLayersRenderer2D(world)`. Standalone release builds can omit the default registration with the `onix_no_default_sprite_layers` tag.

Set `"omitUnusedEffectSnapshots": true` inside `staticScene` to omit snapshot storage operations for particles, tilemaps and Rigby2D when the project uses none of them. Declaring any of the three features or using dynamic packages keeps all three. If Go code registers one of these renderers directly, declare the corresponding engine feature or leave this option disabled.

## Runtime ownership

Desktop uses read-only mmap; other targets use `ReaderAt`. Opening, reading and validation do not hold a global Manager lock. Independent packages load concurrently; duplicate loads coalesce into one I/O. Mounting checks size, headers and index bounds without scanning the package. First `Blob.Bytes`, `Blob.Open` or `Blob.Validate` validates CRC32/ContentID; later access reuses validation state.

`Blob.Bytes` borrows immutable bytes until close; `ReadAll` returns an owned mutable copy; `Open` returns a bounded seekable reader. Live blobs pin packages. Unloading a pinned package returns `ErrPackageInUse`; required packages and dependencies with live dependents cannot unload. `Manager.Statistics` reports bytes, pins, load/unload counts and duration. Project `Resources.Statistics` reports generic cache hits, misses and resident objects.

Textures cache by ContentID and `TextureOptions`, sharing decode/upload across paths, images, atlases and Rigby2D when options match. Per-key synchronization allows unrelated first loads concurrently. Fonts and Vulkan shaders retain blob pins until `Resources.Dispose`. Video is read-only. Streaming clips retain reopenable sources; each MP3 player has a section reader without a cached encoded copy, and `Clip.Close` releases its last pin after readers close. Typed loaders pair with disposers. Bundle disposal releases shaders, meshes, clips, fonts, video, shader blobs and shared textures. Unloaded optional-package errors do not poison the cache; retry after loading.

Package SHA-256 supports build/transport integrity, CRC32 detects corruption and ContentID identifies/deduplicates content. They provide neither signatures nor encryption. WOFF2 Brotli, media coding and `main.wasm.br` are separate compression mechanisms.

## Examples and commands

```text
resources/
  catalog.bin
  base.dat
```

```text
<project>/dist/.onix-resource-cache/<platform>-<mode>/
```

```json
{
  "keep": ["resources/runtime/**"],
  "packages": [
    {
      "name": "common",
      "include": ["resources/common/**"],
      "required": true
    },
    {
      "name": "chapter-1",
      "include": ["resources/chapters/01/**", "../shared/chapter-1/**"],
      "exclude": ["resources/chapters/01/source/**"],
      "dependencies": ["common"]
    }
  ]
}
```

```go
manager, err := resource.OpenManager("resources")
if err != nil {
	return err
}
defer manager.Close()

if err := manager.Load("chapter-1"); err != nil {
	return err
}
blob, err := manager.OpenBlob("resources/chapters/01/map.bin")
if err != nil {
	return err
}
defer blob.Close()
data, err := blob.Bytes() // Immutable borrowed view; mmap does not copy
```
