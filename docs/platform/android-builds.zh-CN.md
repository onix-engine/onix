# Android 构建

[English](android-builds.md) · [文档索引](../README.zh-CN.md)

在 **Build Project** 选择 Android，生成的 arm64 APK 位于项目的 `dist/android/app/build/outputs/apk/`。Debug 使用调试签名。Release 输出未签名的 APK，发布前需使用生产密钥签名。

## 工具链

Gradle 模板需要 Java 17 或更高版本，默认使用 API 35、Build Tools 35.0.0 和 CMake 3.22.1。缺少默认版本时会查找可用的已安装版本。编辑器在构建前检查 SDK 平台、Build Tools、CMake、NDK Clang 和 Java，并报告缺失项。

即使从桌面启动编辑器，也可以在面板中指定工具目录。查找顺序如下。

- SDK 依次检查面板、`ANDROID_HOME`、`ANDROID_SDK_ROOT`、平台默认目录、`PATH` 中的 SDK 工具。
- NDK 优先使用面板、`ANDROID_NDK_HOME` 或 `ANDROID_NDK_ROOT`，然后选择并存安装中版本最高的 NDK。
- Java 依次检查 `JAVA_HOME`、`PATH`、Android Studio、`~/Android/jdk-17` 和系统 JDK 目录。

## 宿主与入口

将自定义宿主文件放在项目的 `host/android/`，路径相对 `dist/android/`。Onix 替换路径和内容中的模板变量后，将文件覆盖到生成的 Gradle 工程及启动图标上。SDK 和 NDK 路径保留在构建配置中。`local.properties`、`onix.local.properties`、生成的 Go 包和库文件由引擎管理。

Android 与 iOS 都使用标准的 Go `func main()`。构建时临时包将其导出为 `OnixMain`。移动宿主逐帧驱动应用，`App.Run` 注册回调并保留应用状态。
