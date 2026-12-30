# 微信小游戏启动

[English](wechat.md) · [文档索引](../README.zh-CN.md)

发布时完整部署 `dist/wechat/`。启动器按项目的[启动画面设置](../project/module-system-authoring.zh-CN.md#启动画面)绘制背景、Logo 和加载动画，再加载资源包与 WebAssembly，将可见画布和 WebGL 2 上下文交给游戏。

设置 `launch.enabled` 为 `false` 后，构建时会省去启动画面脚本。启动器可以立即编译 Wasm，由 Go 创建画布。发布构建会合并相邻的 Wasm 活动数据段，改善 Brotli 压缩效果。解压后的模块可能略大，初始化后的内存内容保持一致。

`editor.DefaultBuildOptions` 提供两个内存选项，设为零可分别关闭。

- `WeChatInitialMemoryMiB` 默认 96，Go 启动前尝试一次性扩展 Wasm 内存。宿主拒绝时沿用原有内存。
- `WeChatMemoryLimitMiB` 默认 72，设置 Go GC 的软目标。

首屏需要大型静态 WebP 时，将少量打包路径写入 `BuildOptions.WeChatStartupImages`，例如 `resources/game/art/board.webp`。图片应位于随包分发的启动资源包中。启动器按字节范围读取并与 Wasm 编译并行解码。仅供 GPU 使用的模块精灵可直接上传。宿主不支持、尺寸无效、超过 1.2 秒或上传失败时仍可使用 Go 解码器。需要 CPU 读取的纹理继续使用配置的解码器。

在控制台筛选 `[Onix]`，查看启动阶段、耗时和内存告警时的 Wasm 内存，数值不含宿主和 GPU 分配。`native WebP` 显示解码成功数。`first frame` 的 `total` 从进入游戏计时到第一帧游戏画面成功提交。启动画面不会触发该标记。前面的分段耗时可用于区分 Go 与项目初始化、WebGL 设置、资源加载和模块初始化。
