# 3D 光照、材质与相机效果

[English](render-lighting.md) · [文档索引](../README.zh-CN.md)

安装 `onix.Render3D`，自行调度 World 时调用 `render3d.Register(world)`。可从 [Damaged Helmet 模块](../../examples/damaged_helmet/resources/mod.json)入手。在世界空间模块的 `mod.json` 中，将相机和灯光放到元素的 `components` 下。下文 JSON 默认展示组件片段，嵌套字段会单独说明。

## 颜色约定

`StandardMaterial` 在线性空间计算 GGX 光照，依次应用距离雾、曝光和色调映射，最后转换为 sRGB 输出 SDR。Go 中的 sRGB 颜色用 `ColorRGBA.Linear()` 转换。加载器会转换 JSON 颜色字符串，glTF 因子已经是线性值。

基础色、自发光和镜面色纹理设置 `SRGB: true`，透明度保持线性。法线、金属度与粗糙度、AO、镜面强度和环境纹理使用 RGBA8 数据。

## 光度单位与曝光

世界单位为米。下面两种光源可以分别放在不同元素上。

```json
{
  "pointLight": {
    "intensity": 600,
    "unit": "lumen",
    "range": 10,
    "shadows": { "resolution": 512, "near": 0.05, "bias": 0.0003, "normalBias": 0.01 }
  },
  "spotLight": {
    "shape": "cone",
    "intensity": 600,
    "unit": "lumen",
    "range": 15,
    "shadows": { "resolution": 1024, "near": 0.05 }
  }
}
```

| 光源 | 输入单位 | 形状和方向 |
| --- | --- | --- |
| `directionalLight` | `illuminance` 使用 lux | 沿局部 -Z，无距离衰减 |
| `pointLight` | `intensity` 可用 lumen、candela、lux、ev100 | 全向 |
| `spotLight` | 圆锥与棱锥同点光源，盒形使用 lux | 沿局部 -Z。棱锥用 `aspectRatio`，盒形平行投射。 |
| `areaLight` | lumen、nits、ev100 | 矩形与圆盘朝局部 -Z 发光，管形沿局部 X 全向发光。 |

`range` 取正值，`luxDistance` 默认为 1 米。角度用弧度表示的全角，棱锥的 `outerConeAngle` 对应短边。显式尺寸忽略节点缩放。点光源和锥形光源按距离平方反比及范围衰减。面光源使用 16 个采样，无阴影。EV 为 0 时仍会发光，关闭时需隐藏光源或将线性强度设为零。

点光源的流明数除以 4π 得到坎德拉，带反射器的圆锥光除以 `2π(1 − cos(outerAngle/2))`。矩形、圆盘和管形的流明数分别除以 `π × width × height`、`π² × radius²` 和 `4π × length` 得到尼特。灯光 EV100 对应 `2^EV100 / 8` 坎德拉或尼特。

相机默认固定 EV100 为 13。Go 中使用 `graphics.NewExposure()`。物理曝光 EV100 为 `log2(aperture² / shutterSpeed × 100 / ISO)`，辐射亮度乘以 `2^(compensation − EV100) / 1.2`。增加一档补偿使色调映射前亮度加倍。有效 EV100 限制在 −32 至 64。

```json
{
  "camera": {
    "exposure": {
      "mode": "physical",
      "aperture": 16,
      "shutterSpeed": 0.008,
      "iso": 100,
      "compensation": 0
    }
  }
}
```

环境光默认 800 尼特。自发光只使表面变亮，照亮其他物体需添加光源组件。

## 色调映射与距离雾

SDR 使用 `reinhard`（默认）或 `aces`。添加 `camera.fog` 开启距离雾，删除即可关闭。以下为雾的默认参数。

```json
{
  "camera": {
    "toneMapping": "aces",
    "fog": {
      "mode": "linear",
      "color": "#aabed2ff",
      "brightness": 800,
      "start": 20,
      "end": 120,
      "density": 0.02
    }
  }
}
```

线性雾要求 `end > start >= 0`。指数平方雾（`exp2`）忽略 `end`，按 `1 − exp(−(max(distance − start, 0) × density)²)` 混合，密度为零时无效果。透视相机使用径向距离，正交相机使用前向距离。天空跳过雾效，UI 和自定义片元不会自动应用雾效。

## glTF 材质

用 `graphics.NewStandardMaterial` 创建折射率 1.5、自发光强度 1 的材质。`NewMaterialSurface` 将法线缩放、AO 和镜面因子初始化为 1。

```go
material := graphics.NewStandardMaterial(graphics.White)
material.Surface.ClearcoatFactor = 1
material.Surface.ClearcoatRoughness = .15
material.Surface.SheenColor = graphics.ColorRGBA{R: .3, G: .08, B: .04, A: 1}
material.Surface.SheenRoughness = .6
material.Surface.AnisotropyStrength = .7
material.Surface.AnisotropyRotation = .5 // radians
```

| 属性 | 来源 |
| --- | --- |
| 基础色与自发光 | sRGB 纹理乘线性因子，自发光再乘 `EmissiveStrength`。 |
| 金属度、粗糙度、遮蔽 | 分别使用 B、G、R 数据通道。AO 影响间接光。 |
| 法线 | 切线空间，可缩放 XY。仅支持 `TEXCOORD_0`。 |
| 折射率与镜面反射 | IOR ≥ 1，零表示无穷大。介质 F0 为 `((IOR−1)/(IOR+1))²`，零 IOR 时为 1。镜面强度取透明通道。 |
| 清漆 | R 控制强度，G 控制粗糙度，独立法线，固定 IOR 1.5。 |
| 绒面与各向异性 | 绒面使用 sRGB 色和透明通道粗糙度。各向异性使用 RG 方向、B 强度和弧度旋转。 |
| 透明度 | Opaque 忽略透明度，Mask 按阈值裁剪并写深度，Blend 使用预乘透明度。 |

用 `model.material` 覆盖导入的材质槽。省略字段保留导入值，显式零值有效。Unlit 跳过光照和色调映射，不能搭配分层材质扩展。暂不支持透射、体积和折射。标志位、切线和材质字段见[着色器接口](custom-shaders.zh-CN.md)。

## 天空与环境光照

在 `camera` 内设置 `environment`。路径相对模块目录。

```json
{
  "environment": {
    "path": "environment/daylight.png",
    "intensity": 6500,
    "rotation": 0,
    "exposure": 1.2,
    "background": true
  }
}
```

`intensity` 缩放间接光，`rotation` 是绕 Y 轴旋转的弧度，`exposure` 为额外倍率，默认 1。关闭 `background` 可隐藏天空并保留基于图像的光照（IBL）。

- PNG 使用烘焙的 RGBM 图集。`graphics.BakeEnvironment` 接受 `SkyRadiance` 或 `PanoramaRadiance`。图集宽度为偶数，高度为宽度的四倍，存储六级 GGX、漫反射辐照度和 BRDF 查找表。关闭 sRGB、预乘和多级纹理。
- 2:1 的 Radiance HDR 或带增益图的 Ultra HDR JPEG 保留全分辨率 RGBE 天空，用 256 个采样烘焙 256 × 1024 图集。不支持普通 JPEG、EXR 和立方体贴图。Radiance 每边最多 16384、总计 2²⁶ 像素。Ultra HDR 每张 JPEG 每边最多 16384、总计 2²⁴ 像素。
- 自定义分辨率用 `hdr.ImportEnvironment` 或 `ultrahdr.ImportEnvironment`。选择 `render.EnvironmentRGBE`，需要清晰天空时单独保留 `Panorama`。自建纹理需分别释放，资源包管理其拥有的纹理。

## 阴影

给光源添加 `shadows`。以下片段是 `directionalLight` 的值。

```json
{
  "color": "#fff3dc",
  "illuminance": 30000,
  "shadows": {
    "resolution": 2048,
    "radius": 48,
    "depth": 180,
    "bias": 0.0003,
    "normalBias": 0.035,
    "cascades": 4,
    "distance": 120,
    "splitLambda": 0.6,
    "cascadeBlend": 0.1
  }
}
```

每块分辨率取 64 至 8192 之间的二次幂。单张方向光阴影图使用 `radius` 作为半宽。2 至 4 级级联覆盖到 `distance`，`splitLambda` 控制均匀与对数分割的比例，`cascadeBlend` 范围是 0 至 0.5。局部光源要求 `0 < near < range`。

每台相机最多 16 块。方向光每级占一块，点光源占六块，聚光灯占一块。空间不足时保留光照，跳过该光源的阴影。一块 2048² 颜色与深度纹理约占 32 MiB。支持遮罩、蒙皮和形变投影。混合材质、Unlit 和自定义着色器不投影。`NoShadow` 同时关闭投射与接收。

## SSAO

屏幕空间环境光遮蔽影响环境光与 IBL。启用后的默认值如下。

```json
{
  "camera": {
    "ssao": {
      "radius": 0.5,
      "bias": 0.025,
      "strength": 1,
      "resolutionScale": 0.5,
      "samples": 16
    }
  }
}
```

以米为单位，要求 `radius > bias >= 0`，强度 0–4，分辨率比例 0.25–1，采样数为 8、16 或 32。强度为零会释放目标。只有深度分辨率缩放，1080p 下半分辨率深度约占 4 MiB。`NoAmbientOcclusion` 同时关闭投射与接收。低设置可能产生色带或轮廓失真。

## SSR

屏幕空间反射命中时替换对应的 IBL 镜面项。未命中或不可见表面回退到 IBL。启用后的默认值如下。

```json
{
  "camera": {
    "ssr": {
      "maxDistance": 50,
      "thickness": 0.1,
      "strength": 1,
      "maxRoughness": 0.6,
      "edgeFade": 0.1,
      "steps": 64
    }
  }
}
```

以米为单位，要求 `maxDistance > thickness > 0`，强度 0–1，`maxRoughness` 取 (0.045, 1]，`edgeFade` 取 (0, 0.5]，步数为 32、64 或 128。厚度过大会漏光，步数太少可能漏掉薄物体。强度为零释放目标。`NoScreenReflection` 禁止接收，仍可作为反射来源。透明混合稍后绘制。自定义顶点位移不会自动更新 SSR 深度。

## 画质与光源选择

相机继承 World 的 `render3d.Quality`。预设只限制已开启效果的上限。优先选择环境光和方向光，再按预计影响选择局部光源。低画质容不下点光源的六面阴影。

| 预设 | 光源数（含环境光） | 阴影块数 | 块尺寸 | 级联 | SSAO 上限 | SSR 步数 |
| --- | ---: | ---: | ---: | ---: | --- | --- |
| low | 8 | 4 | 512 | 1 | 关闭 | 关闭 |
| medium | 12 | 8 | 1024 | 2 | 16，半分辨率 | 关闭 |
| high | 16 | 16 | 2048 | 4 | 32，全分辨率 | 64 |
| 未设置 | 16 | 16 | 8192 | 4 | 32，全分辨率 | 128 |

## FXAA

```json
{
  "camera": {
    "quality": "medium",
    "fxaa": true,
    "ssao": { "samples": 16, "resolutionScale": 0.5 }
  }
}
```

FXAA 默认关闭。在叠加 UI 前过滤相机最终的预乘 SDR 颜色。可能柔化细节，无法消除时间闪烁。最终合成只复制颜色。需要共享深度的绘制放入相机场景阶段，或关闭 FXAA。

## 着色器生成与验证

修改 [mesh.frag.wgsl](../../render/shaders/mesh.frag.wgsl) 或 `gles_mesh.vert` 后运行生成器，PATH 需要包含 `naga`、`spirv-opt` 和 `glslangValidator` 或 `glslc`。修改 DirectX 字节码或生成的网格着色器后运行 `go generate ./render`。参阅[后端要求](../platform/desktop-builds.zh-CN.md#图形后端)。

```sh
python3 render/internal/shadergen/generate.py
```

```sh
GOMAXPROCS=2 GOMEMLIMIT=512MiB LP_NUM_THREADS=2 \
  go test -p 1 -parallel 1 -timeout 90s ./graphics ./ecs ./render
```
