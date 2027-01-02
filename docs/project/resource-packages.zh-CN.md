# 资源打包与加载

[English](resource-packages.md) · [文档索引](../README.zh-CN.md)

在引擎仓库根目录运行构建器。按目标平台替换命令中的平台和项目路径。

```sh
go run ./editor/cmd/onix build -platform linux -mode release ./examples/2048
```

默认生成 `resources/catalog.bin` 与 `resources/base.dat`。基础包包含 `resources/modules.bin` 和未分到命名包的资源。直接执行 `go build -tags onix_release` 要求已挂载二进制项目，并会跳过自动预处理和裁剪。

## 仅构建资源包

在 **Build Project** 中选择 **Resources Only**，按已有应用选择相同的平台、Debug 或 Release 模式和渲染器，点击 **Build Resources**。命令行示例：

```sh
go run ./editor/cmd/onix build -resources-only -platform web -mode release -backend webgl ./examples/2048
```

此模式复用资源预处理和增量缓存，跳过 Go 代码生成、应用编译和平台打包。本地的 `catalog.bin` 和 `*.dat` 输出到项目的 `dist/resources/<platform>-<mode>/`，远程包仍输出到 `dist/remote/<platform>-<mode>/`。更换渲染器会更新同一输出目录。

更新桌面或 Web 应用时，将新目录中的 `catalog.bin` 和变更的 `.dat` 一起部署到应用的资源目录，再重启应用或刷新页面。原生移动端的内嵌资源仍需重新构建应用。模块数据结构、Go 行为或所需引擎能力发生变化时，选择 **Full Project** 重新构建。

## 路径与配置

在 **Project Settings → Resource Packages** 或 `resources/packages.json` 中配置。下例将共享资源随应用分发，第一章按需下载。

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

- 逻辑路径相对项目根目录，用 `/` 分隔。场景列表项相对 `resources/`。图集、glTF 等资源的内部引用相对引用文件解析。文件应留在所属模块内。glTF 依赖取自缓冲与图像的 URI。
- `keep` 保留扫描不到的动态文件。`include` 收集文件并指定所属包，每条都必须匹配。`exclude` 排除匹配项。每个文件只能属于一个命名包。`*`、`?` 和字符组匹配单级路径，`**` 可跨目录。
- 包名接受小写字母、数字、连字符和下划线。每个包都依赖 `base`。启动时加载 `base`、必需包及其传递依赖。入口所需资源包标记为 `required`，其他包默认可选。

```text
resources/
  catalog.bin
  base.dat
  common.dat

dist/remote/web-release/
  chapter-1.dat
```

## 本地与远程分发

`url` 留空时随应用分发。远程包填写目标 `.dat` 文件的完整 HTTPS 地址。地址在目录中公开，勿写入凭据。发布前将 `dist/remote/<platform>-<mode>/` 中的文件上传到配置的地址。内容不同的包使用不同 URL。启动时必须能从缓存或网络取得必需的远程依赖。

| 目标 | 随应用分发的可选包 | 下载缓存 |
| --- | --- | --- |
| 桌面 | 资源目录 | 系统用户缓存的 `onix/packages` |
| 原生移动端 | 嵌入的字节 | 应用缓存的 `onix/packages` |
| Web | 请求 `resources/<name>.dat` | IndexedDB |
| 微信小游戏 | 游戏文件系统 | `wx.env.USER_DATA_PATH` |

浏览器跨域请求需配置 CORS，微信需为 `wx.request` 配置合法域名。微信首屏图片放入随应用分发的启动包。

`Preload` 下载并校验资源包及依赖。`Load` 挂载资源包，缺少内容时下载。场景准备前先加载，以免出现 `resource.ErrPackageNotLoaded`。两者都会等待完成，从 JavaScript 回调发起时应放在 goroutine 中，给网络与 IndexedDB 事件留出执行机会。需取消时使用 `PreloadContext` 或 `LoadContext`。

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

生成的原生入口按需加入 `remote.Fetch`。手写入口通过 `resource.OpenManager` 或 `resource.NewMemoryManager` 读取本地包。远程包向 `resource.OpenRemoteManager` 或 `resource.NewRemoteMemoryManager` 传入 `remote.Fetch` 或自定义 `resource.PackageFetcher`。管理器接管数据流。全局接口有 `resource.PreloadDefaultPackage` 和 `resource.LoadDefaultPackage`。

下载和首次读取缓存时校验大小与 SHA-256。缓存无效会重新下载。预加载会报告存储失败。在 Web 和微信上直接加载时，缓存写入失败仍可使用已校验的数据。卸载后保留缓存文件，直到被系统回收。

## 构建预处理

构建器校验定义和路径，打包已注册场景可达的模块，解析场景与动画索引，选择系统与解码器。Go 额外使用的命名 `font`、`video`、`html`、`audio` 加载器需在 `resources/project.json` 的 `engine.resources` 声明。即使碰撞数据单独提供，已声明的模型文件仍须存在。仅用于碰撞时省略渲染路径和网格。

Rigby2D 骨骼和图集元数据合并为一个二进制文件。TexturePacker 图集保留逻辑路径。瓦片图、索引和无损 PNG 在编码更小时采用较小版本。[自定义着色器](../rendering/custom-shaders.zh-CN.md)按所选后端编译。

动态内容优先保留默认配置。满足下表条件时再在 `resources/packages.json` 中启用对应选项。

| 选项 | 发布版行为 |
| --- | --- |
| `dynamicPackages` | 只有基础包但要动态加载、使用默认管理器或通过 `ONIX_RESOURCE_DIR` 替换目录时，保留完整管理器。 |
| `staticHTML` | 按包内 HTML 和 CSS 选择能力。运行时会用到新特性，或 Web 直接请求文本输入却未声明控件时，保留动态模式。 |
| `precompileHTML` | 随源码发布可变 DOM 和已解析样式表。 |
| `omitHTMLSource` | 预编译时仅发布 `.onix-dom` 配套文件。使用 `Resources.HTML` 或直接读取文件时保留源码。 |
| `omitUnusedCSSParser` | 静态 HTML 且已预编译，Go 不会提供新样式时允许裁剪。类和属性变化仍匹配包内选择器。 |
| `omitMarkdownHighlighting` | 代码块按纯代码显示，保留空白和语言类名。 |

## 静态场景渲染

`"staticScene": {}` 允许发布版裁剪未用的文本输出缓存与 UI 绘制列表。构建器扫描全部已注册场景。Go 额外使用的能力需在 `staticScene` 中声明。

| 字段 | 设为 true 的条件 |
| --- | --- |
| `renderOutputs`、`paintLists` | 保留自定义输出消费者、字体服务或手工创建的 UI 绘制列表。 |
| `ultraHDR` | Go 在运行时提供 JPEG 环境贴图。已配置的 JPEG 环境会自动保留导入器。 |
| `omitPNGGlyphs` | 所有字体与回退字体均无需内嵌 PNG 字形，包括彩色表情。 |
| `omitUnusedCFFGlyphs` | Go 加载的字体与系统回退字体无需 CFF/CFF2 轮廓。 |
| `omitUnusedTextLayout` | 所有字形位置由静态 HTML 提供。Go 创建文本、自定义控件或字体服务时保持关闭。 |
| `omitUnusedUILayout` | Go 不创建需要自动布局的 `ui.Layout` 或 `ui.Widget`。HTML 和 CSS 布局仍然可用。 |
| `omitUnusedUIScroll` | Go 不使用 `scene.UIScroll`、`SetNodeScroll`、`HTMLSetScroll`，且没有系统依赖 `ui_scroll`。HTML 项目还需启用 `staticHTML`，并且没有滚动样式、下拉列表或可编辑文本。 |
| `omitUnusedSpriteLayers` | 已声明所有分层精灵。Go 动态创建时保留默认配置或调用 `scene.RegisterSpriteLayersRenderer2D(world)`。 |
| `omitUnusedEffectSnapshots` | 无需粒子、瓦片图或 Rigby2D。从 Go 使用时声明对应引擎能力。 |

这两个 UI 选项独立生效。启用 `dynamicPackages`、原生 UI 控件、Markdown 或 WebView，或任何已注册场景声明了原生布局时，构建器保留两项功能。

## 增量构建与文件格式

`dist/.onix-resource-cache/<platform>-<mode>/` 缓存跟踪可达内容、规则、目标、模式与格式版本。复用前校验大小和 SHA-256。缓存元数据不会随应用分发。

`ONIXCAT3` 记录路径、所属包、URL、依赖和校验信息。`ONIXDAT5` 按字节范围和别名建立索引，支持直接读取。128 位 ContentID 与大小均相同的内容共享数据。SHA-256 校验包完整性，延迟资源校验使用 CRC32 和 ContentID。资源包不提供加密与签名。Wasm 的 Brotli 压缩独立处理。

## 运行时所有权

桌面通过只读 mmap 读取，其他目标使用 `ReaderAt`。Web 与微信把整包读入 JavaScript，按需复制指定范围到 Wasm。同包并发加载共用一次 I/O。

`Blob.Bytes` 借出只读字节，关闭前有效。`ReadAll` 返回自有副本，`Blob.Open` 流式读取限定范围。调用 `Unload` 前先关闭 Blob，否则可能返回 `ErrPackageInUse`。必需包及仍被已加载包依赖的包不能卸载。

纹理按 ContentID 和 `TextureOptions` 共享解码与上传。字体和 Vulkan 着色器可能固定资源包直到 `Resources.Dispose`。流式音频保留源直到最后一个读者结束。通过 `Manager.Statistics` 查看占用、字节数和加载耗时，`Resources.Statistics` 查看缓存活动。可选资源读取失败时，加载对应包后重试。
