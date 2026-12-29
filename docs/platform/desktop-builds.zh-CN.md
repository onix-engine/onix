# 桌面构建与安装包

[English](desktop-builds.md) · [文档索引](../README.zh-CN.md)

在 **Build Project** 中选择 Linux、Windows 或 macOS。产物位于 `dist/<project-name>/<platform>/`，包含 `catalog.bin` 和 `.dat` 资源包。Release 添加 `onix_release` 标签并读取预处理资源。构建器通过临时编译覆盖层选择渲染器、生成项目常量和导入，结束后清理临时目录、生成源码和 `overlay.json`。编辑器和创作工具用 `github.com/onix-engine/onix/project/compiler` 编译源文档。

## 图形后端

每次构建在 **Renderer** 中选择一个后端。直接执行 `go build` 且未指定渲染标签时也使用下表默认值。

| 平台 | 默认 | 可选 |
| --- | --- | --- |
| macOS | Metal | Vulkan、OpenGL |
| Linux | OpenGL | Vulkan |
| Windows | DirectX 11 | Vulkan、OpenGL |
| Android | Vulkan | OpenGL ES |
| HarmonyOS | Vulkan（原生 ARM64） | WebGL 2（ArkWeb） |
| Web | WebGPU | WebGL 2 |
| 微信小游戏 | WebGL 2 | — |

直接构建可指定 `onix_metal`、`onix_vulkan`、`onix_directx`、`onix_opengl`、`onix_webgpu` 或 `onix_webgl` 之一。将示例中的路径换成应用包路径。

```sh
go build -tags onix_vulkan ./path/to/app
go build -tags onix_opengl ./path/to/app
GOOS=js GOARCH=wasm go build -tags onix_webgl ./path/to/app
GOOS=js GOARCH=wasm go build -tags wechat,onix_webgl ./path/to/app
```

`editor.BuildOptions.Backend` 接受对应的 `render.Backend` 常量，留空采用默认值。`render.CompiledBackend` 标识编入的后端。冲突或平台不支持的标签会导致编译失败。构建只包含选中后端的实现、链接库和内置着色器，自定义着色器与资源缓存也按后端区分。初始化失败时直接报错。WebGL 产物不含 WebGPU 的 JavaScript 桥接代码。

- Vulkan 需要 Vulkan 1.1 设备和加载器，macOS 还需 MoltenVK。
- OpenGL 在 macOS 使用系统框架，在 Linux 通过 X11/XWayland 使用 GLX，需要 OpenGL 开发库，在 Windows 使用 WGL。Android 用 `onix_opengl` 选择 OpenGL ES。
- Metal 需要 macOS 13.3+ 或 iOS 16+、支持 Tier 2 参数缓冲区的 Metal 3 GPU。着色器目标语言为 MSL 3.0。
- DirectX 内置预编译 DXBC，按需独立创建网格与拾取程序。自定义着色器加载时从包内 HLSL 编译。修改内置 WGSL 后先执行 `go run ./render/internal/hlslgen`，再在 Windows 执行 `go run ./render/internal/dxbcgen`。修改内置网格着色器或字节码后执行 `go generate ./render` 更新着色器包。

## 应用图标

**Project Settings → App Icon** 接受相对项目 `resources/` 的 PNG 或 SVG 路径。默认使用编辑器的 `resources/images/logo.svg`。Windows、macOS、Android、iOS 和微信将 SVG 按目标尺寸光栅化为 ICO、ICNS 或 PNG。Linux 和 Web 保留 SVG，Web 额外生成 Apple 触控图标 PNG。

[微信小游戏启动与内存配置](wechat.zh-CN.md)

## Linux

在 Linux 主机构建，需要 X11、Xext、Xrender、Xi、Wayland（含 wayland-cursor）和 xkbcommon 的 CGO 开发库。运行时动态链接目标机的图形库和 C 运行库。

便携包 `<AppName>-linux-<arch>.tar.gz` 包含可执行文件及同级的 `resources/`。目录和程序权限为 `0755`，资源为 `0644`。项目根目录的 `THIRD_PARTY_NOTICES.md` 会复制到应用根目录。原生 Wayland 文件拖放需要 `wl_data_device_manager` v3，剪贴板也支持 v1 和 v2。

## macOS

目标系统与 SDK 最低均为 macOS 13.3。App Bundle 生成 `<AppName>.app`，程序在 `Contents/MacOS`，资源和第三方声明在 `Contents/Resources`，自动生成 `Info.plist`。DMG 使用 `hdiutil` 生成含 `/Applications` 链接的 `<AppName>.dmg`，随后清理临时应用。

默认 Universal 包含 amd64 和 arm64，单选架构可缩小体积。Universal 需要 Xcode 命令行工具或 osxcross 的 `lipo`。macOS 和装有 osxcross 的 Linux 都可构建应用包，DMG 需在 macOS 生成。原生构建使用临时签名，分发时另行完成 Developer ID 签名、公证和票据装订。

Linux 交叉编译需要 `VCPKG_ROOT` 和目标平台的静态编解码库。默认 triplet 为 `x64-osx` 或 `arm64-osx`，可通过 `ONIX_VCPKG_MACOS_TRIPLET` 覆盖。CGO 使用对应头文件和库目录，无需附带额外编解码动态库。

```sh
vcpkg install --triplet x64-osx aom libvpx libyuv
```

osxcross 通常需要自定义 triplet 和链式加载工具链。安装后将上述环境变量指向该 triplet。

## Windows

目标系统最低为 Windows 10 1703。便携包 `<AppName>-windows-<arch>.zip` 含 `<AppName>.exe`。MSI 需要 WiX CLI，生成的 `<AppName>.msi` 将应用安装到 64 位 Program Files，并创建开始菜单快捷方式。

Windows 和 Linux 主机上的 Windows 构建及 Play 都使用 MinGW-w64。设置 `VCPKG_ROOT` 后默认使用 `x64-mingw-static` 或 `arm64-mingw-static`，可用 `ONIX_VCPKG_WINDOWS_TRIPLET` 覆盖。必须匹配 MinGW 工具链，不能混用 MSVC 的 `*-windows-static`。Linux 交叉编译需要 `VCPKG_ROOT` 和目标静态库。以下命令安装 amd64 静态库。

```sh
vcpkg install --triplet x64-mingw-static aom libvpx libyuv
```

编解码库静态链接，ZIP 和 MSI 无需额外的编解码 DLL，都会复制项目中已有的 `THIRD_PARTY_NOTICES.md`。
