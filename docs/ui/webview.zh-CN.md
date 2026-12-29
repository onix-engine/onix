# WebView

[English](webview.md) · [文档索引](../README.zh-CN.md)

`scene.WebView` 用宿主浏览器控件显示页面，并将原生句柄与 ECS 组件同步。只需原生排版和绘制时可使用[原生 HTML](html.zh-CN.md)。使用 WebView 时，在首帧前注册适配器、安装系统并添加组件。

```go
package main

import (
	"github.com/onix-engine/onix"
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/scene"
	webview "github.com/onix-engine/onix/window/webview"
)

func main() {
	app := onix.NewApp()
	webview.Register()
	if err := app.InstallSystems[onix.WebView](); err != nil {
		panic(err)
	}
	app.SetWindowSize(1024, 720)

	page := scene.NewWebViewHTML(`<!doctype html>
	<button onclick="onix.invoke('greet', JSON.stringify({name: 'Onix'}))">
	  Greet
	</button>`)
	page.Bounds = scene.WebViewBounds{X: 20, Y: 20, Width: 640, Height: 360}
	page.Bind("greet", func(payload string) (string, error) {
		return `{"ok":true,"payload":` + payload + `}`, nil
	})
	entity := app.World.Spawn(ecs.NewBundle(0))
	if err := app.World.Insert(entity, page); err != nil {
		panic(err)
	}
	if err := app.Run(); err != nil {
		panic(err)
	}
}
```

## 导航与脚本通信

也可直接传入 URL 交给平台浏览器加载。

```go
page := scene.NewWebView("https://example.com/app")
page.Bounds = scene.WebViewBounds{X: 20, Y: 20, Width: 640, Height: 360}
```

同时设置 `URL` 和 `HTML` 时优先使用 URL。修改 ECS 组件的非空 `URL` 后同步即可导航。已创建的浏览器可用 `scene.NavigateWebView` 立即导航。

内联页面调用 `onix.invoke(name, payload)` 得到 Promise。`WebView.Bind` 处理器接收原始 JSON，返回的字符串作为 Promise 结果。可用 `OnInvoke` 统一处理所有名称。无需返回值的脚本用 `scene.EvalWebView` 执行。

后端以 `scene.WebViewEvent` 消息报告 `Ready`、`Navigation`、`Closed` 和 `Error`。桥接调用同步处理，以便将结果返回页面。

## 平台后端

`app.InstallSystems[onix.WebView]` 按需安装同步系统，在窗口上下文就绪后创建内置后端。Windows、macOS 和 Linux 将浏览器作为 Onix 窗口的原生子视图。自定义宿主可在创建上下文前调用 `window.RegisterWebViewBackend`，或用 `App.SetWebViewBackend` 传入 `scene.WebViewBackend`。支持的平台可通过 `Context.NativeHandle` 获取父表面。

| 目标 | 后端 |
| --- | --- |
| Windows | Microsoft WebView2（Win32/COM） |
| macOS | WKWebView |
| Linux | 运行时加载 WebKitGTK |
| 浏览器/WASM | DOM iframe 和 `postMessage` |
| Android | Android WebView |
| iOS | 宿主通过 `RegisterWebViewBackend` 提供 |
| 微信小游戏 | 不支持，返回 `scene.ErrWebViewUnavailable` |

Windows 从 `EdgeUpdate\ClientState` 查找已安装的 WebView2 Runtime 并直接加载，无需链接或分发 `WebView2Loader.dll`。

Linux 需要 WebKitGTK 2.40 或更高版本及 4.1 ABI，动态加载 `libwebkit2gtk-4.1.so.0` 和 `libgtk-3.so.0`。构建时无需 WebKitGTK 开发头文件或 pkg-config 元数据。GTK 插件直接嵌入 X11 窗口，WebKit 采用共享内存传输，避免部分驱动的 DMA-BUF 停顿。安装 WebView 后在 Wayland 桌面使用 XWayland。
