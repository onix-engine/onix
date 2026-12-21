# 系统托盘

在桌面端运行 `go run ./examples/systray` 可以体验无窗口托盘。Windows 和 macOS 需要启用 cgo。Linux 使用会话 D-Bus，需要桌面提供 StatusNotifierWatcher。系统不支持托盘或没有可用服务时，可以用 `errors.Is(err, systray.ErrUnavailable)` 判断。

## 单独运行

从 `main` 调用 `Run`，无需创建 Onix 窗口。可以给 `Icon` 传入 `image.Image`。省略时，Windows 和 Linux 使用默认图标，macOS 在菜单栏显示标题。

```go
tray := systray.Tray{Title: "我的应用"}
tray.Menu = []systray.Item{
    {Label: "同步", Action: syncNow},
    {Separator: true},
    {Label: "退出", Action: tray.Quit},
}
if err := tray.Run(); err != nil {
    log.Fatal(err)
}
```

`Submenu` 可以嵌套。用 `Checked` 和 `Disabled` 控制勾选和禁用状态。修改菜单后调用 `tray.SetMenu(items)` 同步显示和动作绑定，参见[完整示例](../examples/systray/main.go)。

## 设置托盘图标

用 `SetIconData[D]` 传入文件数据，类型参数 `D` 选择 Onix 的图标解码器。PNG 使用 `github.com/onix-engine/onix/window/codec/png`，SVG 使用 `github.com/onix-engine/onix/window/codec/svg`。只需引入用到的格式，无需调用 `image.Decode` 或注册全局解码器。这两个包可独立使用，无需创建窗口。

```go
data, err := os.ReadFile("resources/tray.png")
if err != nil {
    log.Fatal(err)
}
tray := systray.Tray{Title: "我的应用"}
if err := tray.SetIconData[png.Decoder](data); err != nil {
    log.Fatal(err)
}
```

对于 SVG，可用 `tray.SetIconData[svg.Decoder[svg.Size128]](data)` 输出 128×128 像素的图标，或像[示例](../examples/systray/main.go)一样自定义尺寸。

启动前和运行中都可以设置图标。解码失败时保留原图标。频繁切换状态时，建议预先解码各个图标，在菜单回调中用 `tray.SetIcon(icon)` 复用像素数据。传入 `nil` 恢复平台默认显示。

在 macOS 上，给托盘提供透明背景的单色图标，并在打开托盘前设置 `tray.TemplateIcon = true`，系统就会根据菜单栏外观和选中状态为图标着色。运行中更改此选项后，调用 `SetIcon` 或 `SetIconData` 即可应用。其他平台忽略此选项，按原图颜色显示。

## 与窗口一起运行

已有窗口时，使用 `app.RunWithTray(&tray)`。默认关闭最后一个窗口时移除托盘。需要关窗后继续运行时，开启 `KeepAliveOnWindowClose` 并保留一个退出菜单项。

```go
app := onix.NewApp()
app.SetWindowSize(640, 480)
tray := systray.Tray{Title: "我的应用", KeepAliveOnWindowClose: true}
tray.Menu = []systray.Item{{Label: "退出", Action: tray.Quit}}
if err := app.RunWithTray(&tray); err != nil {
    log.Fatal(err)
}
```

关窗会释放该窗口的资源。多窗口程序可用 `application.RunWithTray(&tray)`，在菜单动作中通过 `application.Add` 打开新窗口。菜单动作在 UI 线程执行，耗时工作应交给后台协程。`tray.Quit()` 可从任意协程调用，会结束事件循环并关闭其余窗口。

开启 `KeepAliveOnWindowClose` 后，最后一个窗口关闭时，macOS 会移除应用的 Dock 运行标记，打开新窗口时恢复。Windows 和 Linux 的任务栏按钮随窗口关闭而移除。最小化仍会保留窗口。

在 macOS 上，可以在 `application.RunWithTray(&tray)` 前设置 `application.OnReopen = openMainWindow`。关闭最后一个窗口后，再次点击 Dock 图标或从访达打开应用，Onix 会在 UI 线程调用 `openMainWindow`，由它创建窗口并调用 `application.Add`。如果窗口仍在，Onix 会直接恢复并前置窗口，不会调用这个回调。

可以设置 `tray.OnTrayOnly`，在窗口和渲染设备释放、托盘解除对窗口的引用后清理界面缓存。每次从有窗口切换到仅托盘运行时，这个回调会在 UI 线程执行一次。直接以无窗口模式启动时不会触发。

如果没有其他地方在使用字形或排版结果，可在该回调里调用 `text.DefaultFont().ReleaseGlyphCaches()` 释放字形图集，再调用 `font.TrimSystemFallbackCaches()` 清理系统字体回退缓存。下次排版会按需重建缓存。macOS 还会在展开子菜单时创建原生菜单项，收起后释放。
