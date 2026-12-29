# 2D 与 3D 渲染流程

[English](render-path.md) · [文档索引](../README.zh-CN.md)

## 一帧如何到达屏幕

```mermaid
flowchart TD
    W["窗口事件、刷新请求或定时唤醒"] --> S["App.Step：绑定设备和画布，同步视口"]
    S --> I{"符合按需休眠条件？"}
    I -->|是| WAIT["等待事件或截止时间"]
    I -->|否| U["输入、固定逻辑步与逐帧更新"]
    U --> G{"达到绘制时机，且需要绘制？"}
    G -->|否| SKIP["本次 Step 结束，跳过 Present"]
    G -->|是| CAM["StageRender：同步最终变换，提取并排列活动相机"]
    CAM --> TWO["已安装 2D：提取或复用有序绘制项"]
    CAM --> THREE["已安装 3D：提取视图、准备资源、排列不透明与透明项"]
    TWO --> LOOP["按场景顺序、相机顺序、实体 ID 遍历相机"]
    THREE --> LOOP
    LOOP --> R["有已注册的相机渲染器时先执行，例如 3D 主画面"]
    R --> L["安装了 2D 时处理该相机匹配的世界内容或 UI"]
    L --> NEXT{"还有相机？"}
    NEXT -->|有| R
    NEXT -->|无| F["Canvas.FinishFrame：提交剩余批次"]
    F --> P["窗口调用 Device.Present，后端呈现窗口表面"]
```

2D 和 3D 提取框表示可选的系统依赖。相机绘制遵循同一份有序列表。引擎内 HTML 在更新阶段处理样式和布局，把绘制结果发布为 UI 实体或 `UIPaintList2D`，随后进入 2D 提取。离屏目标可供后续绘制采样。切换目标、部分绘制状态或图元类型时，Canvas 可以在帧中途提交批次。[帧循环](../../app_ecs.go) · [系统依赖](../../app_systems.go) · [HTML 绘制列表](../../ui/html/paint_list.go) · [相机提取](../../scene/render_world.go) · [相机执行](../../scene/render_registered.go) · [Canvas](../../graphics/canvas2d.go) · [窗口呈现](../../window/event_loop.go)

提交时，Sprite 和 Shape 走各自的实例批次，3D 会合并连续且状态兼容的网格实例。纹理和静态网格通过 `RenderHandleFor(device)` 同时取得指定设备的句柄和本次上传错误。普通网格和变形网格统一用 `DrawMeshes` 提交。支持 GPU 变形的驱动通过 `SetMeshDeformation` 接收静态数据，动画参数随 `MeshBatch3D.Deformations` 提交。其余驱动使用 CPU 处理后的动态几何。具体构建使用 OpenGL/ES、Vulkan、Metal、DirectX、WebGL2 或 WebGPU 后端。以 Vulkan 为例，帧末提交命令缓冲，再呈现交换链图像。[设备接口](../../render/device.go) · [3D 实例合并](../../scene/render3d/renderer.go) · [Vulkan 提交与呈现](../../render/vulkan_native.c)

离屏目标按设备保存附件。用 `BeginFor(device, clear)` 开始绘制，`End()` 在同一设备上结束。一个目标同一时间只能有一次绘制，切换设备前需先结束当前绘制。原设备销毁后，新设备可以直接使用该目标。调整大小后，每台设备在下次使用目标时更新自己的附件。[离屏目标](../../render/target.go)

用 `ReadFor(device, region, dst)` 读取该设备上的像素。读回和纹理上传共用 `render.TextureRegion`，坐标原点在左上角。读回缓冲区的字节数应等于区域宽度乘以高度再乘以每个像素的字节数。R8 每个像素占 1 字节，RGBA8 和 Uint32 各占 4 字节。

### 2D 绘制与合成

| 内容变化 | CPU 准备 | 画面输出 |
| --- | --- | --- |
| 静止的可缓存 UI，窗口仍要求出帧 | 复用保留树和瓦片内容 | 直接采样缓存纹理。瓦片仍在原槽位时只画一个全屏四边形 |
| 局部改色、移动、显隐 | 稀疏更新沿用顺序，合成器根据旧、新边界更新受影响瓦片和遮挡关系。成员或顺序变化可触发重建 | 一个离屏目标内按裁剪区域重画脏瓦片，再合成到窗口。完全遮挡的改动可能无需重画瓦片 |
| 单轴小步滚动 | 检查连续绘制项是否共用裁剪和位移，按整段记录相对初始位置的偏移 | 整像素滚动可移动采样窗口，越界时重新绘制滚动层。小数像素滚动可直接重绘已有几何 |
| 3D、动态背景或后续相机上方的静态 UI | 选出一段连续且可独立合成的 UI。层外的稀疏改动可复用该层 | 先画前面的内容，叠加预乘 Alpha 纹理，再画后面的内容 |
| 密集内容更新或其他不满足缓存条件的输出 | 密集内容可切换为顺序收集和排序。保留树有效但合成不适用时，仍可复用绘制项 | 按相机过滤并按绘制顺序提交。Sprite、Shape、Mesh 使用各自的批次 |

仅变换发生变化时，单个 Shape 或 Sprite 如果直接使用实体变换，小数平移会更新其位置和边界，复用已有内容。文字需要更新字形栅格相位，旋转等变换需要重新提取几何。稀疏更新时只重新提取这些节点，绘制项数量或排序键发生变化时再重建。[保留树](../../scene/render_retained2d.go)

收集顺序已符合绘制顺序时，直接使用原数组。遇到逆序时，先按当前排序键检查上次的索引排列，必要时重新排序索引，再将绘制项移到最终位置。稀疏更新直接用绘制位置记录损伤。一个实体输出多个片段时，提取结束后将片段绑定到扩容后的快照数组，让旧数组可以回收。`UIPaintList2D` 仅为含文字的槽位分配字形布局和栅格缓存。[绘制排序](../../scene/render_phase2d.go) · [快照存储](../../scene/render_storage2d.go) · [UI 绘制列表](../../scene/ui_paint_list2d.go)

窗口合成使用预乘 Alpha 混合。每个相机和场景组合最多持有一个 RGBA8 目标，所有目标共享 `CompositeSettings2D.MaxCacheBytes`，默认 64 MiB。预算不足时回退到瓦片或直接绘制。相机退出、设备变更或禁用合成时释放目标。

- **物理像素缓存**。首台负责不透明清屏的 2D 相机可以将纯 UI 按 128 × 128 物理像素分块。布局、投影和字形定位沿用逻辑坐标，目标分辨率取自实际视口。各相机独立保存上次的物理边界。视口缩放或瓦片平移会改变字形采样位置时，瓦片固定在原位。只有一个小绘制项时直接绘制。
- **滚动层**。至少 64 个连续绘制项共用固定矩形裁剪，且每次沿一条轴平移不超过 32 个逻辑单位时，可在移动方向两端各预绘最多 128 个物理像素。预算紧张时先缩小预绘范围。视口须为整数倍缩放，裁剪边界和采样偏移须落在物理像素上。若步长为奇数像素，依赖屏幕导数的内容需要保存两种对齐结果，保持圆角抗锯齿等使用的 2 × 2 像素组一致。只有单级纹理的普通精灵只需一份。小数物理像素位移可按共享偏移直接重绘，停止后恢复常规缓存。文字栅格相位变化时重新提取。输入和布局仍使用实时全局变换。[滚动层实现](../../scene/render_scroll2d.go)
- **透明 UI 层**。在已有背景上选取最长的一段可缓存 UI。世界内容、动态纹理、自定义着色器和依赖背景的 LCD 文字保留在原绘制位置。层内变化时清空整张透明目标并重画，确保移除的内容不会残留。[静态 UI 分层](../../scene/render_layer2d.go)

普通瓦片路径仍可复用平移后的整块像素，槽位重排后按瓦片采样输出。密集移动时，若连续两帧超过一半的瓦片无法复用，接下来最多八帧跳过瓦片准备。移动停止或视图改变时立即重新评估。直接绘制期间保留的哈希只用于估算复用机会，恢复合成时会重绘失效的缓存。[瓦片合成与回退](../../scene/render_composite2d.go) · [局部损伤](../../scene/render_composite_damage2d.go)

### 一台 3D 相机的几何与效果顺序

```mermaid
flowchart TD
    M["灯光与 Mesh 候选"] --> V["按相机和阴影视锥筛选子网格，共享可见子网格快照"]
    V --> B["准备设备资源，分出不透明和透明队列并排序"]
    B --> H["启用阴影时先绘制投射体到阴影图集"]
    H --> AO["启用 SSAO 时绘制遮蔽深度"]
    AO --> SSR{"启用屏幕空间反射 SSR？"}
    SSR -->|否| MAIN["绘制主视图不透明和透明几何"]
    SSR -->|是| REF["反射深度 → 辐射颜色 → 按需保存遮蔽 → 反射解析"]
    REF --> T["补画主视图剩余的自定义材质和透明几何"]
    MAIN --> AA["启用 FXAA 时从离屏颜色合成至相机目标"]
    T --> AA
```

3D 的透明项按距离从远到近排序。主视锥外的物体仍可能投影到画面内。点光源可需要六个阴影视图，方向光按级联分配视图。FXAA 处理该相机的完整颜色，随后才叠加相应 UI。[提取、排序与绘制](../../scene/render3d/renderer.go) · [阴影](../../scene/render3d/shadows.go) · [SSAO](../../scene/render3d/ssao.go) · [SSR](../../scene/render3d/ssr.go) · [FXAA](../../scene/render3d/fxaa.go)

多台相机共享静态网格的世界包围球，各自进行视锥裁剪。提取时核对实体、网格、变换和局部包围球，场景层、渲染层、父级或结构变化会使候选信息失效。每帧重新读取材质值，命中最近两个材质槽位时共享快照和已准备的纹理及着色器句柄。网格句柄仍单独准备，允许拾取视图与主视图分别使用 CPU 和 GPU 变形。骨骼更新在查询范围、结构、变换、绑定、父级和活动状态都未变化时跳过。[多视图测试](../../scene/render3d/snapshot_test.go)

## 性能测量

```sh
go test ./scene -run '^$' -bench '^BenchmarkIncrementalRender2D$/^10000$' -benchtime=300ms -benchmem -count=3
go test ./scene -run '^$' -bench '^BenchmarkCompositeScrollLayer2D$' -benchtime=300ms -benchmem -count=3
go test ./scene/render3d -run '^$' -bench '^BenchmarkRender3DPreparedFrame$/^1000$' -benchtime=300ms -benchmem -count=3
go test ./scene/render3d -run '^$' -bench '^Benchmark(MeshDeformationUpdate|PreparedSnapshotMemory)$' -benchtime=300ms -benchmem -count=3
```

`allMixed` 覆盖收集顺序与绘制顺序不同、排序键稳定的全量改色。`half` 覆盖整张列表移动半个物理像素。骨骼基准将静止帧 `static` 和每帧改变一个共享关节的 `moving` 分开统计。`snapshot-reserved-B` 统计快照、材质槽和视图列表的预留空间。这些基准使用模拟驱动，计时不包含 GPU 执行和 Present 等待。

在同一场景、分辨率、后端和画质下记录 CPU 中位数及 p95、Go 分配、draw calls、上传字节和脏瓦片像素。GPU pass 时间与 Present 等待分别采集。静态缓存、稀疏更新、全量更新和多相机分别对照。用回归用例核对渲染顺序、像素和设备重建。[提交统计](../../render/statistics.go) · [合成回归](../../scene/render_composite_damage2d_test.go) · [3D 回归](../../scene/render3d/renderer_test.go)
