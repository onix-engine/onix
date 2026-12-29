# Onix 文档

[English](README.md) · [快速开始](../README.zh-CN.md#快速开始) · [示例项目](../README.zh-CN.md#示例)

## 开发应用

1. [创建并验证项目](project/module-system-authoring.zh-CN.md)，编辑场景、放置模块实例并连接类型化输入与输出。
2. [编写模块行为](project/module-runtime.zh-CN.md)，选择固定步或逐帧更新、发送请求并切换场景。
3. [打包资源](project/resource-packages.zh-CN.md)，确定哪些资源随应用发布，哪些按需加载。

## 添加功能

| 任务 | 指南 |
| --- | --- |
| 绘制界面或嵌入浏览器 | [原生 HTML 与滚动](ui/html.zh-CN.md) · [WebView 与 JavaScript](ui/webview.zh-CN.md) |
| 设置文字与控件动效 | [系统字体](ui/system-fonts.zh-CN.md) · [CSS 动画与过渡](ui/html-css-animations.zh-CN.md) |
| 处理触摸移动 | [虚拟摇杆](ui/virtual-joystick.zh-CN.md) |
| 模拟碰撞与刚体运动 | [2D 物理](physics/physics2d.zh-CN.md) · [3D 物理](physics/physics3d.zh-CN.md) |
| 设置场景光照或自定义着色 | [3D 光照与材质](rendering/render-lighting.zh-CN.md) · [自定义着色器](rendering/custom-shaders.zh-CN.md) |

## 构建与发布

打包前先确认[发布平台支持](../README.zh-CN.md#发布平台支持)和[图形后端选择](platform/desktop-builds.zh-CN.md#图形后端)。

- [Linux、Windows 与 macOS 安装包](platform/desktop-builds.zh-CN.md) · [Linux DRM/KMS 直接显示](platform/linux-drm.zh-CN.md)
- [Android APK](platform/android-builds.zh-CN.md) · [鸿蒙 HAP](platform/harmonyos-builds.zh-CN.md) · [iOS 宿主集成（英文）](../editor/templates/ios/host/README.md)
- [微信小游戏启动](platform/wechat.zh-CN.md) · [Web 资源分发](project/resource-packages.zh-CN.md#本地与远程分发)

## 开发引擎

| 问题 | 指南 |
| --- | --- |
| 哪些代码按逻辑步执行，哪些按帧执行？ | [引擎设计与调度](engine/design.zh-CN.md) |
| 何时可以保留引用或修改实体？ | [ECS 访问与所有权](engine/ecs-api-design.zh-CN.md) |
| 相机如何将各阶段的绘制结果送到屏幕？ | [2D 与 3D 渲染流程](rendering/render-path.zh-CN.md) |
| 如何测量改动的效果？ | [性能指南](engine/performance.zh-CN.md) · [Chromium 兼容性用例（英文）](../tests/htmlcompat/README.md) |

贡献前请阅读[仓库开发约定](../AGENTS.md)。英文 `name.md` 与简体中文 `name.zh-CN.md` 放在同一目录，修改时同步更新双语正文、示例和两份索引。
