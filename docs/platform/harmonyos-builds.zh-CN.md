# 鸿蒙构建

[English](harmonyos-builds.md) · [文档索引](../README.zh-CN.md)

在 **Build Project** 中选择 **HarmonyOS**，目标为 HarmonyOS 5.0（API 12）及以上手机和平板。默认的 **Vulkan · Native ARM64** 需要 Vulkan 1.1 或更高版本。Go 代码、二进制资源目录和资源包嵌入 ARM64 共享库。ArkTS Stage 宿主通过 XComponent 和 Node-API 加载该库，管理帧调度、尺寸、可见性与触摸。渲染器用原生窗口创建 [Vulkan 表面](https://developer.huawei.com/consumer/en/doc/harmonyos-references/vulkan-guidelines/)，音频使用 OHAudio。

## 在编辑器中构建

1. 打开项目并停止 Play，选择 **Debug → Build → HarmonyOS**。
2. 保留 **Vulkan · Native ARM64**，选择 **Debug** 或 **Release**，确认 **Bundle Name** 与签名配置一致。
3. 选择 **HAP → Build HAP** 打包应用，或用 **DevEco Project → Export Project** 导出包含已编译原生库的工程。
4. 点击 **Open Directory** 查看产物。未签名的包需在 DevEco Studio 签名后安装。

编辑器打开期间会记住项目选项。每次构建会替换 `dist/harmonyos/`，请提前复制需要保留的 HAP。

## 原生工具链

安装含原生 SDK 的 [HarmonyOS Command Line Tools](https://developer.huawei.com/consumer/en/doc/harmonyos-guides/ide-command-line-building-app/)。面板选择含 `bin/` 和 `sdk/` 的解压目录，命令行使用 `-harmony-tools`。未指定时先在 `DEVECO_SDK_HOME` 附近查找，再查 `PATH`。

运行 Onix 使用常规 Go 工具链。原生应用代码需要支持 `GOOS=openharmony GOARCH=arm64`、CGO 和共享库动态 TLS 的 Go 1.27。Linux 上验证过[此实验版 go-hmos](https://github.com/ZxillyFork/go-hmos/tree/b637b8617624655906b737977f50de5280bf7f65)。在 Linux 或 macOS 的项目目录外执行以下命令可单独构建该编译器。

```sh
git clone --filter=blob:none https://github.com/ZxillyFork/go-hmos.git go-hmos
git -C go-hmos checkout b637b8617624655906b737977f50de5280bf7f65
(cd go-hmos/src && GOROOT_BOOTSTRAP="$(go env GOROOT)" ./make.bash)
export ONIX_HARMONY_GOROOT="$PWD/go-hmos"
export DEVECO_SDK_HOME=/path/to/command-line-tools/sdk
"$ONIX_HARMONY_GOROOT/bin/go" tool dist list | grep openharmony/arm64
```

编辑器的 **OpenHarmony Go Root** 和命令行 `-harmony-go` 接受含 `bin/go` 的目录，优先于 `ONIX_HARMONY_GOROOT`。

未配置时也会检查用户缓存。Linux 默认目录分别为 `~/.cache/onix/harmonyos/command-line-tools/` 和 `~/.cache/onix/harmonyos/go-hmos/`。选择 HarmonyOS 时编辑器自动填入检测到的路径，可用目录选择器修改。

## 构建与签名

在引擎仓库根目录执行以下命令，分别构建 Release HAP 和导出 Debug 工程。

```sh
go run ./editor/cmd/onix build -platform harmonyos -mode release \
  -bundle-name com.example.game ../my-game
go run ./editor/cmd/onix build -platform harmonyos -package project ../my-game
```

默认 **HAP** 执行 `ohpm install` 和 `hvigorw assembleHap`。Debug 和 Release 默认在 `dist/harmonyos/entry/build/default/outputs/default/` 生成未签名 HAP。若宿主已配置签名则返回签名包。**DevEco Project** 跳过 HAP 组装，保留 `entry/libs/arm64-v8a/libonix.so`。安装前在 DevEco Studio 打开 `dist/harmonyos/`，为[包名](https://developer.huawei.com/consumer/en/doc/harmonyos-guides/app-configuration-file)和设备配置签名。

使用标准 Go `func main()` 入口。原生构建在编译器的 `openharmony` 约束之外设置 `harmonyos` 和 `onix_vulkan`。仅供原生目标使用的文件选用 `openharmony`。

## ArkWeb 方案

选择 **WebGL 2 · ArkWeb** 或传入 `-backend webgl`，在 ArkWeb 中运行 WebAssembly。仅导出此工程只需常规 Onix 工具链。

```sh
go run ./editor/cmd/onix build -platform harmonyos -backend webgl -package project ../my-game
```

此方案使用 `GOOS=js GOARCH=wasm` 和 `harmonyos,onix_webgl`。ArkWeb [拦截本地请求](https://developer.huawei.com/consumer/cn/doc/harmonyOS-faqs/arkweb-kit-troubleshooting-0006/)，从 `entry/src/main/resources/rawfile/` 提供打包的网站。

## 自定义宿主

文件放在项目的 `host/harmonyos/`，路径相对生成的 DevEco 工程。模板支持 `__BUNDLE_NAME__` 和经过 JSON 转义的 `__APP_NAME__`。启动图标来自项目窗口图标。`entry/libs/arm64-v8a/libonix.so` 和 `entry/src/main/resources/rawfile/resources/` 留给生成文件。
