# Rigby2D for Onix

纯 Go 骨骼动画运行库。参考 [Rigby2D Pixi 运行时](https://github.com/jaisurya-dev-art/rigby2d/tree/651088899c1acdd77265c59a2629447c0ed5a965/runtimes/pixi) 和它使用的 [JavaScript 核心](https://github.com/jaisurya-dev-art/rigby2d/tree/651088899c1acdd77265c59a2629447c0ed5a965/src/core)，通过 Onix 的 `graphics.Canvas2D` 或 `render.MeshBatch3D` 绘制。无需 PixiJS、Node.js 或 CGO。

## 运行示例

在 Onix 仓库根目录运行 PIP-01 机器人示例。

```sh
go run ./examples/rigby2d
```

![PIP-01 挥手、换肤、加速和显示骨骼](../examples/rigby2d/preview.webp)

点击窗口里的按钮或使用键盘。按 `1` 悬浮、`2` 挥手、`3` 加速，按 `S` 换肤，按 `B` 显示或隐藏骨骼。空格暂停或继续，暂停时按 `.` 前进 1/60 秒。

[main.go](../examples/rigby2d/main.go) 在轨道 0 播放身体动作，挥手和加速结束前用 `Queue` 混合回悬浮。轨道 1 独立循环眨眼。[overlay.go](../examples/rigby2d/overlay.go) 用 `BoneWorld` 把关节位置转换到画布坐标。

示例嵌入了 [pip.skel](../examples/rigby2d/resources/pip.skel)、图集和纹理，可直接以 `onix_release` 构建。查看或修改骨骼和关键帧可打开 [pip.json](../examples/rigby2d/resources/pip.json)。修改后需重新导出 `pip.skel`，或在常规构建中将 `skeleton` 的嵌入路径改为 `resources/pip.json`。

## Onix 场景组件

[动画画廊](../examples/rigby2d_gallery/gallery/mod.json) 展示了 8 套骨骼和 23 段动画。可从仓库根目录运行打包后的示例。

```sh
go run ./editor/cmd/builder run ./examples/rigby2d_gallery
```

在 `mod.json` 的 `components` 中添加 `rigby2d`，在 `source` 中设置 `id`、`skeleton`、`atlas`、`texture`。路径相对于模块目录。该配置使用单页图集，多个实体共享骨骼资源，各自拥有独立播放器。多页图集可在 Go 中通过 `rigby2d.Load` 提供所有纹理。

模块构建器会安装 `onix.Rigby2D`，将骨骼与图集预处理到同一份二进制资源。场景系统自动更新和绘制 `scene.Rigby2D.Player`。切换动画时通过组件的可写访问修改播放器。可用 `AnimationBounds()` 按当前皮肤采样基础轨道的整段动画，用于镜头取景。

旧工程请将系统特性名和组件键统一改为 `rigby2d`，将 3.7 骨骼重新导出为 3.8 或更高版本，重新生成模块代码并打包。骨骼文件中的 `skeleton.spine` 是导出格式的版本字段，保留原名。

## 最小用法

在资源加载阶段读取导出的骨骼和图集字节，按图集中的文件名提供整页纹理。下面的 `hero.skel` 对应图集包含一页 `hero.png`，动画名为 `idle`。

```go
package game

import (
    "github.com/onix-engine/onix/graphics"
    "github.com/onix-engine/onix/mgl32"
    "github.com/onix-engine/onix/rigby2d"
)

func newHero(skel, atlas []byte, texture *graphics.Texture) (*rigby2d.Player, error) {
    data, err := rigby2d.Load(skel, atlas, map[string]*graphics.Texture{
        "hero.png": texture,
    })
    if err != nil {
        return nil, err
    }
    hero := rigby2d.NewPlayer(data)
    if err := hero.SetAnimation("idle", true); err != nil {
        return nil, err
    }
    return hero, nil
}

func drawHero(hero *rigby2d.Player, canvas *graphics.Canvas2D, dt float32) error {
    hero.Update(dt)
    return hero.Draw(canvas, mgl32.Translate3D(400, 550, 0))
}
```

`dt` 的单位为秒。每帧更新一次即可，绘制和查询不会推进时间。多个角色可共享同一个 `Resource`，每个角色创建独立的 `Player`。调用方管理纹理的生命周期。

## 资源与坐标

- 常规构建支持 Rigby2D 导出的 3.8、4.2、4.3 骨骼 JSON 和 4.2、4.3 二进制 `.skel`。`onix_release` 构建可使用打包后的骨骼资源或直接加载 `.skel`。优先使用 4.3 二进制。4.2 支持范围受上游已知二进制布局限制。
- `LoadWithTextures` 的回调接收 `Page`，可根据文件名、过滤方式和 `PMA` 选择纹理。每张图集页只请求一次。可传空图集使用散图，此时按附件图片路径加载。将纹理参数设为 `nil` 可在无 GPU 的环境中计算姿势、几何和包围盒。
- `BoneWorld(name)` 返回 Rigby2D 骨架空间的 Y 向上仿射矩阵。`BoneTransform(name)`、`Bounds()` 和 `VisitGeometry` 使用 Y 向下的 Onix 局部坐标，均未应用绘制时的模型矩阵。`BoneTransform` 的旋转单位为弧度。
- `Draw` 自动应用画布投影和视图矩阵。批量绘制时可用 `AppendMeshBatchInto` 追加多个角色，传入同一投影并将视图乘入模型矩阵。每帧开始时清空批次各切片的长度。相邻且纹理、混合模式和实例一致的绘制会合并。`VisitGeometry` 的数据为只读临时视图，保留切片时需要复制。

## 播放

- `Animations()`、`Skins()`、`Bones()` 和 `Duration(name)` 用于查询资源。默认皮肤名为 `default`。切换皮肤调用 `SetSkin(name)`，缺少的附件从默认皮肤获取。
- `Play(track, name, loop, mix)` 立即切换，`mix` 为过渡秒数。轨道按编号从小到大叠加。可调整返回项的 `Speed` 和 `Alpha`，再调用 `Update(0)` 立即求值。
- `Queue(track, name, loop, mix, delay)` 将动画排到队尾。负的 `delay` 表示在上一段结束前提前 `mix` 秒切换，非负值表示从上一段开始计时的秒数。
- `OnEvent` 接收 `Start`、`End`、`Complete` 和 `KeyEvent`。循环动画每轮发出一次完成通知。事件中的音频路径和参数由调用方处理。
- `Seek` 跳转到指定轨道的时间。`SnapshotTracks` 和 `RestoreTracks` 保存、恢复播放时间和队列。恢复时按已完成过渡处理，并重置物理模拟。`ClearTrack` 清除一条轨道，`Stop` 恢复初始姿势。

## 支持范围与验证

支持区域、加权和关联网格、稀疏变形、序列帧、绘制顺序、双色着色、正向和反向裁剪，以及 IK、变换、路径、物理和滑块约束。反向裁剪在边界重合时，三角形划分可能与 JavaScript 核心不同。当前由应用驱动轨道，不执行导出文件中的状态机或场景编排，也不读取编辑器的 `.rigby` 工程。

在仓库根目录运行以下命令。

```sh
go test ./rigby2d ./examples/rigby2d ./examples/rigby2d_gallery
go run ./editor/cmd/builder test ./examples/rigby2d_gallery -tags onix_release,onix_no_project_source
go test -tags onix_release ./rigby2d ./examples/rigby2d
go test ./rigby2d -run '^$' -bench . -benchmem
fieldalignment ./rigby2d ./examples/rigby2d
```

`resources/sample.skel` 和 `resources/constraints.skel` 由同名 JSON 经上游 `writeSkeletonBinary` 导出。`resources/sample-4.2.skel` 使用上游的 [4.2 测试数据](https://github.com/jaisurya-dev-art/rigby2d/blob/651088899c1acdd77265c59a2629447c0ed5a965/test/fixtures/skel42.js)。参考实现及测试数据的许可见 [LICENSE-Rigby2D](LICENSE-Rigby2D)。
