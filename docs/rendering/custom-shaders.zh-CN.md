# 自定义 2D 与 3D 着色器

[English](custom-shaders.md) · [文档索引](../README.zh-CN.md)

给元素添加 `scene.Shader[T]`，其中 T 为 `graphics.Material2DShader` 或 `graphics.MeshShader`。`Program` 指向共享 GPU 程序，每个元素的 `Custom` 独立保存四组 vec4。

## 配置与编译

在编辑器中选中元素，选择 **Add Component → Shader**，再选 .wgsl 源文件。`components.shader.wgslVertex` 和 `wgslFragment` 使用模块内相对路径。空组件使用内置阶段，只覆盖一个阶段时保留另一个内置阶段。

```json
{
  "space": "ui",
  "elements": [
    {
      "id": "effect",
      "components": {
        "size": [620, 420],
        "sprite": {"texture": {"color": "#ffffff"}},
        "shader": {"wgslFragment": "shaders/effect.frag.wgsl"}
      }
    }
  ]
}
```

预览在内存中编译并缓存 WGSL。构建通过纯 Go 的 `github.com/gogpu/naga` 为 DirectX、Vulkan、Metal、OpenGL/WebGL 2 分别生成 HLSL、SPIR-V、MSL 和 GLSL ES 3.00。桌面 OpenGL 转为 3.30 core，WebGPU 使用 WGSL。每个包只含一个编译目标，OpenGL 与 WebGL 2 共用 GLSL 目标。加载器在打开文件前检查目标。

`render.ShaderDescriptor` 的 `Vertex` 和 `Fragment` 接受目标后端的字节切片，至少提供一个阶段。Metal 将整个库放在 `Vertex`，`Fragment` 留空。Vulkan 的每段 SPIR-V 字节数必须是 4 的倍数。运行时借用这些字节，在所有相关程序释放前保持不可变。

入口为 `sprite_vertex` / `sprite_fragment` 或 `mesh_vertex` / `mesh_fragment`。同时覆盖两个阶段时将它们放入同一 WGSL 模块，确保 Metal 获得完整的库。

## 2D

将 Shader 与 Sprite2D 或 SpriteTrail2D 放在一起。带着色器的纯色精灵走纹理绘制，Shape2D 使用独立矢量管线。可通过模块实体句柄更新参数。

```go
func UpdateEffect(c *module.Context, effect module.Entity, tick module.Tick) error {
    shader, ok := c.Get[scene.Shader[graphics.Material2DShader]](effect)
    if !ok {
        return module.ErrType
    }
    shader.Custom[0][0] += tick.Delta
    return c.Set(effect, shader)
}
```

直接使用 ECS 时，将着色器放入实体的 bundle。

```go
shader, err := graphics.NewMaterial2DShader(descriptor)
if err != nil {
    return err
}
bundle.Put(scene.Shader[graphics.Material2DShader]{Program: shader})
```

| 位置 | 类型 | 输入 |
| --- | --- | --- |
| 0 | vec3 | 四边形位置 |
| 1 | vec2 | 四边形 UV |
| 2–3 | vec3 | 模型仿射矩阵行 |
| 4–5 | vec3 | UV 仿射矩阵行 |
| 6 | vec4 | 实例颜色 |
| 7–10 | vec4 | Material2DData.Custom[0:4] |
| 11 | float | 内置精灵纹理槽，自定义材质不用 |

`Instance2D` 步长 132 字节，`TextureSlot` 偏移 128。内置精灵每批可用四张纹理，自定义材质每次绘制使用一张纹理。Vulkan 投影使用推送常量，纹理位于 set 0/binding 0。回退片元输入 fragTexture、fragColor 和 flat fragCustom0..3 分别位于 0、1 和 2–5。

Metal 使用投影缓冲 2 和纹理 0。OpenGL 与 WebGL 2 的 uniform 为 `projection`、`tex`，内置阶段通过 `_vs2fs_location0` 至 `_vs2fs_location5` 传递 UV、颜色和四组 flat Custom。WebGPU 投影位于 group 0/binding 0，纹理与采样器绑定 1/2，片元输入位置 0–5。2D 使用预乘透明度，输出 `vec4(rgb * alpha, alpha)`。

## 3D

同时添加 Model 和 Shader。模型保留标准材质颜色、粗糙度、纹理与透明模式，着色器为所有材质槽提供程序和元素级 Custom。

```json
{
  "space": "world",
  "elements": [
    {
      "id": "cube",
      "components": {
        "model": {
          "id": "cube",
          "mesh": {"primitive": "cube", "size": 2.5},
          "material": {"baseColor": "#ffffff", "roughness": 0.32}
        },
        "shader": {"wgslFragment": "shaders/effect.frag.wgsl"}
      }
    }
  ]
}
```

可修改 `scene.Shader[graphics.MeshShader].Custom`，也可直接创建组件。

```go
shader, err := graphics.NewMeshShader(descriptor)
if err != nil {
    return err
}
bundle.Put(scene.Shader[graphics.MeshShader]{
    Program: shader,
    Custom: [4][4]float32{{0.35}},
})
```

组件覆盖程序和 Custom，原材质保持不变，移除组件后恢复。`render3d.Material[T]` 定义表面材质。元素着色器无需注册材质类型。浏览器默认 WebGPU，也可选 WebGL 2。微信使用 WebGL 2。

### 顶点与实例 ABI

| 位置 | 类型 | 输入 |
| --- | --- | --- |
| 0 | vec3 | 位置 |
| 1 | vec3 | 法线 |
| 2 | vec2 | UV |
| 3–6 | vec4 | 模型矩阵列 |
| 7 | vec4 | 基础色 |
| 8 | vec4 | 自发光 RGB 乘 EmissiveStrength，W 为金属度 |
| 9 | vec4 | 粗糙度、IOR、透明阈值、材质标记（低两位表示透明模式） |
| 10 | vec4 | XY 为 UV 缩放，ZW 为偏移 |
| 11–14 | vec4 | Material3DData.Custom[0:4] |
| 15 | vec4 | XYZ 为切线，W 为手性，零表示不可用 |

顶点 48 字节，位置、法线、UV、切线偏移为 0/12/24/32，实例 192 字节。内置顶点输出位置 10 是修正镜像变换后的世界切线和手性。搭配内置片元时，自定义顶点必须提供此输出，不可用时填零。自定义片元可忽略它。

位置 5 的材质变量为 `vec4<f32>`，两阶段都用 `@interpolate(flat)`，防止 W 的整数标志被插值。Material.y 为实际折射率，默认 1.5，零表示无穷大。打包时将自发光 RGB 乘以 EmissiveStrength。自建 Material3DData 需显式提供该值。

内置 StandardMaterial 的分组如下。自定义着色器保留调用方所有值。

| 组 | XYZW |
| --- | --- |
| Custom[0] | 法线缩放、AO 强度、镜面因子、清漆因子 |
| Custom[1] | 镜面色 RGB、清漆粗糙度 |
| Custom[2] | 绒面色 RGB、绒面粗糙度 |
| Custom[3] | 各向异性强度、cos(rotation)、sin(rotation)、清漆法线缩放 |

### 后端 ABI

生成的 Vulkan 着色器使用 main，将 WGSL group 0/binding 0 转为推送常量，纹理与采样器位于 set 0/binding 1–2。内置版本在 binding 0 使用组合采样器。Metal 导出 mesh_vertex 或 mesh_fragment，视图缓冲 2，材质纹理 0。OpenGL 与 WebGL 2 使用 main，统一变量包括 `projection`、`cameraPosition`、`ambientLight`，基础纹理采样器为 `tex`。WebGPU 的内置网格 uniform 在 group 0/binding 0，共 3584 字节。

| 字段 | 偏移（字节） | 大小（字节） |
| --- | ---: | ---: |
| projection, cameraPosition, ambientLight, drawParams, reserved | 0 | 128 |
| lightPosition, lightDirections, lightColors, lightParams（各 16 个 vec4） | 128 | 1024 |
| lightMeta | 1152 | 16 |
| environment, renderParams, cameraForward | 1168 | 48 |
| lightRight, lightUp（各 16 个 vec4） | 1216 | 512 |
| shadowMatrices（16 个 mat4） | 1728 | 1024 |
| shadowRects（16 个 vec4） | 2752 | 256 |
| shadowParams（16 个 vec4） | 3008 | 256 |
| lightShadows（16 个 vec4） | 3264 | 256 |
| occlusionInverseProjection（mat4） | 3520 | 64 |

shadowRects 保存图集 UV 起点和大小，shadowParams 保存深度偏移、法线偏移和级联近远端。lightShadows.xyz 分别为首块编号（从 1 开始，0 表示无）、块数和级联混合量。

| 分量 | 相机参数 |
| --- | --- |
| lightShadows[0..2].w | 雾的线性 RGB 乘尼特亮度 |
| lightShadows[3].w | 起始距离（米） |
| lightShadows[4].w | 线性雾终止距离（米） |
| lightShadows[5].w | exp2 每米密度 |
| lightShadows[6].w | 0 关闭，1 线性，2 exp2 |
| lightShadows[7].w | 0 Reinhard，1 ACES |

cameraForward.xyz 表示世界前向。cameraPosition.w 为 −1 时正交，视线为 −cameraForward.xyz，1 时透视。方向光颜色包含 lux，局部强度使用坎德拉或尼特，盒形灯用 lux。renderParams 依次保存曝光倍率、MeshPass、SSAO 强度和后端绕序翻转。

自定义片元需显式依次应用 `pbr_fog_factor` 和 `pbr_tone_map`。SSR 辐射捕获跳过两者，天空跳过雾，FXAA 过滤显示色。

SSAO 的世界半径与偏移位于 lightMeta.zw，采样数 8/16/32 位于 cameraForward.w，强度位于 renderParams.z。occlusionInverseProjection 是后端裁剪和 Y 调整前的反向 Z 逆视图投影。RGB24 存深度，透明通道 1 为几何、0 为空。标志 32768 和透明混合排除 SSAO。

各 pass 为 0 光照、1 阴影、2 AO 深度、3 SSR RGBE 捕获、4 SSR 解析、5 SSR 深度、6 SSR AO 捕获、7 FXAA。SSR 解析用 shadowTex 读取辐射、screenDepthTex 读取深度。使用相机局部逆投影，shadowMatrices[0] 为局部视图投影，shadowParams[0] 保存距离、厚度、强度与粗糙度上限，shadowRects[0] 保存步数、边缘衰减、AO 块标志及保留值。4194304 排除 SSR。捕获时负 material.y 标记无效辐射，允许回退至 IBL。自定义着色器在普通阶段保留原始阴影与 AO 数据。

WebGPU 绑定依次为 1/2 基础色、3/4 法线、5 变形存储、6/7 金属度与粗糙度、8/9 AO、10/11 自发光、12/13 镜面强度、14/15 镜面色、16/17 环境、18/19 阴影、20/21 AO 深度、22/23 清漆、24/25 清漆粗糙度、26/27 清漆法线、28/29 绒面色、30/31 绒面粗糙度、32/33 各向异性。

内置 Vulkan 的 set 2 使用 binding 1 存 uniform、0 存变形。set 3 的 0–13 存 MR、AO、自发光、镜面强度、镜面色、环境、阴影、AO 深度和六个扩展纹理。基础色和法线分别在 set 0/1。Metal 使用缓冲 2 和纹理/采样器 0–15，GL 沿用纹理单元顺序。

MeshDraw3D.SurfaceTextures 依次为 AO、自发光、镜面强度、镜面色和六个扩展。ExtraTextures 在前四项后插入环境、阴影与 AO。扩展标志依次为 65536、131072、262144、524288、1048576、2097152。参阅[内置片元](../../render/shaders/mesh.frag.wgsl)和[光照](render-lighting.zh-CN.md)。

只覆盖片元时，顶点 Custom 输出仍在位置 6–9。Vulkan 使用 flat fragCustom0..3，OpenGL 和 WebGL 2 使用 flat `_vs2fs_location6` 至 `_vs2fs_location9`，Metal 使用 MeshOut.custom0..3。AlphaMode 决定管线。Opaque 和 Mask 写深度，Blend 用预乘透明度且不写深度。

## 资源生命周期

同模块相同源路径共享编译结果和 GPU 程序，各元素的 Custom 保持独立。模块清理先销毁程序，再释放源数据。稳定预览和更新 uniform 可复用存储。

FXAA 在 pass 7 使用内置全屏网格与片元，从基础色槽读取曝光和色调映射后的预乘 SDR RGBA。自定义着色器参与生成源图，滤镜不会再次调用它们。
