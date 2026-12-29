# HarmonyOS builds

[简体中文](harmonyos-builds.zh-CN.md) · [Documentation](../README.md)

Select **HarmonyOS** in **Build Project** for phones and tablets running
HarmonyOS 5.0 (API 12) or later. **Vulkan · Native ARM64** is the default
and requires a device with Vulkan 1.1 or later. The build embeds Go code,
the binary resource catalog and asset packages in an ARM64 shared library.
The ArkTS Stage host loads it through XComponent and Node-API.
The renderer creates a [Vulkan surface](https://developer.huawei.com/consumer/en/doc/harmonyos-references/vulkan-guidelines/)
from the native window. The host handles frame scheduling, resize, visibility
and touch events. Audio playback uses OHAudio.

## Build from the editor

1. Open the project, stop Play and choose **Debug → Build → HarmonyOS**.
2. Keep **Vulkan · Native ARM64** selected. Choose **Debug** or **Release**
   and check the **Bundle Name** against your signing profile.
3. Select **HAP → Build HAP** to package the app, or **DevEco Project →
   Export Project** to export the project with its compiled native library.
4. Click **Open Directory** to find the HAP or the exported project. Sign
   unsigned builds in DevEco Studio before installation.

The editor remembers the current project's choices while it stays open.
Each build replaces `dist/harmonyos/`. Copy any HAP you want to keep before
exporting another project.

## Native toolchain

Install [HarmonyOS Command Line Tools](https://developer.huawei.com/consumer/en/doc/harmonyos-guides/ide-command-line-building-app/)
with the native SDK. In the build panel select the extracted directory
containing `bin/` and `sdk/`. The CLI accepts the same path via
`-harmony-tools`. Without an explicit directory Onix looks for tools
alongside `DEVECO_SDK_HOME` and then on `PATH`.

Keep the regular Go toolchain for running Onix. For native game code, use
a Go 1.27 toolchain supporting `GOOS=openharmony GOARCH=arm64`, CGO and
dynamic TLS for shared libraries. Onix was tested on Linux with this
[experimental go-hmos revision](https://github.com/ZxillyFork/go-hmos/tree/b637b8617624655906b737977f50de5280bf7f65).
To build that compiler separately on Linux or macOS, run these commands
in a directory outside your project.

```sh
git clone --filter=blob:none https://github.com/ZxillyFork/go-hmos.git go-hmos
git -C go-hmos checkout b637b8617624655906b737977f50de5280bf7f65
(cd go-hmos/src && GOROOT_BOOTSTRAP="$(go env GOROOT)" ./make.bash)
export ONIX_HARMONY_GOROOT="$PWD/go-hmos"
export DEVECO_SDK_HOME=/path/to/command-line-tools/sdk
"$ONIX_HARMONY_GOROOT/bin/go" tool dist list | grep openharmony/arm64
```

The editor's **OpenHarmony Go Root** and CLI flag `-harmony-go` accept the
directory containing `bin/go` and override `ONIX_HARMONY_GOROOT`.

The editor and CLI also look in the system's user cache when tools are
unconfigured. For a default Linux setup, place the extracted Command Line
Tools in `~/.cache/onix/harmonyos/command-line-tools/` and the compiled Go
toolchain in `~/.cache/onix/harmonyos/go-hmos/`. The editor fills in these
paths when you select HarmonyOS. You can change either with its folder picker.

## Build and sign

From the engine checkout, build a release HAP or export a debug project.

```sh
go run ./editor/cmd/onix build -platform harmonyos -mode release \
  -bundle-name com.example.game ../my-game
go run ./editor/cmd/onix build -platform harmonyos -package project ../my-game
```

The default **HAP** option runs `ohpm install` and `hvigorw assembleHap`.
Debug and release builds produce an unsigned HAP by default under
`dist/harmonyos/entry/build/default/outputs/default/`. Onix returns the
signed HAP when the host has signing configured. **DevEco Project** skips
HAP assembly and leaves the compiled `entry/libs/arm64-v8a/libonix.so`
in the project. Open `dist/harmonyos/` in DevEco Studio and configure
signing for your [bundle name](https://developer.huawei.com/consumer/en/doc/harmonyos-guides/app-configuration-file)
and device before installation.

Use the standard Go `func main()` entry point. The native build sets `harmonyos` and `onix_vulkan` in
addition to the compiler's `openharmony` constraint. Use `openharmony` for
native-only project files.

## ArkWeb option

Select **WebGL 2 · ArkWeb** or pass `-backend webgl` to run WebAssembly in ArkWeb.
Exporting the web-based project needs only the regular Onix toolchain.

```sh
go run ./editor/cmd/onix build -platform harmonyos -backend webgl -package project ../my-game
```

This variant uses `GOOS=js GOARCH=wasm` with `harmonyos,onix_webgl`.
ArkWeb [intercepts local requests](https://developer.huawei.com/consumer/cn/doc/harmonyOS-faqs/arkweb-kit-troubleshooting-0006/)
and serves the packaged site from `entry/src/main/resources/rawfile/`.

## Host customization

Keep host changes under
`host/harmonyos/` in your project. Paths are relative to the generated
DevEco project. Templates support `__BUNDLE_NAME__` and the JSON-escaped
`__APP_NAME__`. The launcher icon comes from the project's window icon.
Onix reserves `entry/libs/arm64-v8a/libonix.so` and
`entry/src/main/resources/rawfile/resources/` for generated files.
