# 3D lighting, materials and camera effects

[简体中文](render-lighting.zh-CN.md) · [Documentation](../README.md)

Install `onix.Render3D` or call `render3d.Register(world)` in a manually scheduled world. Start with the [Damaged Helmet module](../../examples/damaged_helmet/resources/mod.json). In a world module's `mod.json` put camera and light settings under each element's `components`. The examples below show component fragments unless a narrower field is named.

## Color conventions

`StandardMaterial` shades with GGX in linear space, applies distance fog, exposure and tone mapping, then converts to sRGB for SDR output. Use `ColorRGBA.Linear()` for sRGB colors supplied from Go. The loader converts JSON color strings. glTF factors are already linear.

Use `SRGB: true` for base, emissive and specular-color textures. Alpha remains linear. Normal, metallic-roughness, AO, specular-strength and environment textures carry data in RGBA8.

## Photometric units and exposure

World units are meters. The following lights can be placed on separate elements.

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

| Light | Input units | Shape and direction |
| --- | --- | --- |
| `directionalLight` | `illuminance` in lux | Local -Z without distance falloff |
| `pointLight` | `intensity` in lumen, candela, lux or ev100 | Omnidirectional |
| `spotLight` | Same as point for cone/pyramid, lux for box | Local -Z. Pyramid uses `aspectRatio`. Box projects parallel rays. |
| `areaLight` | lumen, nits or ev100 | Rectangle and disc emit toward local -Z. A tube runs along local X and emits all around. |

Use positive `range`. `luxDistance` defaults to 1 m. Angles are full angles in radians. Pyramid `outerConeAngle` measures the shorter side. Explicit emitter dimensions ignore node scale. Point and cone lights use inverse-square falloff with range attenuation. Area lights use 16 samples and have no shadows. EV 0 emits light. Hide a light or use zero linear intensity to disable it.

A point light converts lumens to candela by dividing by 4π. A reflecting cone divides by `2π(1 − cos(outerAngle/2))`. Rectangle, disc and tube convert lumens to nits by dividing by `π × width × height`, `π² × radius²` and `4π × length` respectively. Light EV100 maps to `2^EV100 / 8` candela or nits.

The camera defaults to fixed EV100 13. Use `graphics.NewExposure()` in Go. Physical EV100 is `log2(aperture² / shutterSpeed × 100 / ISO)`. Exposure multiplies radiance by `2^(compensation − EV100) / 1.2`. Adding one stop doubles brightness before tone mapping. Effective EV100 is clamped to −32…64.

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

Ambient light defaults to 800 nits. Emission makes a surface bright. Add a light component to illuminate other objects.

## Tone mapping and distance fog

Use `reinhard` (default) or `aces` for SDR. Add `camera.fog` to enable fog and remove it to disable it. This example shows the default fog values.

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

Linear fog requires `end > start >= 0`. Exponential squared fog (`exp2`) ignores `end` and fades according to `1 − exp(−(max(distance − start, 0) × density)²)`. Zero density disables that contribution. Perspective uses radial distance and orthographic uses forward distance. Sky skips fog. UI and custom fragments do not receive it automatically.

## glTF materials

Start with `graphics.NewStandardMaterial` for IOR 1.5 and emissive strength 1. `NewMaterialSurface` initializes normal scale, AO and specular factors to one.

```go
material := graphics.NewStandardMaterial(graphics.White)
material.Surface.ClearcoatFactor = 1
material.Surface.ClearcoatRoughness = .15
material.Surface.SheenColor = graphics.ColorRGBA{R: .3, G: .08, B: .04, A: 1}
material.Surface.SheenRoughness = .6
material.Surface.AnisotropyStrength = .7
material.Surface.AnisotropyRotation = .5 // radians
```

| Property | Source |
| --- | --- |
| Base color and emission | sRGB texture times linear factor. Emission also uses `EmissiveStrength`. |
| Metallic, roughness, occlusion | B, G and R data channels respectively. AO affects indirect light. |
| Normal | Tangent space with XY scale. Only `TEXCOORD_0` is supported. |
| IOR and specular | IOR ≥ 1 or zero for infinite. Dielectric F0 is `((IOR−1)/(IOR+1))²`, or 1 for zero IOR. Specular strength uses alpha. |
| Clearcoat | R factor, G roughness, separate normal, fixed IOR 1.5 |
| Sheen and anisotropy | Sheen uses sRGB color and alpha roughness. Anisotropy uses RG direction, B strength and rotation in radians. |
| Alpha | Opaque ignores alpha, Mask uses cutoff and writes depth, Blend uses premultiplied alpha. |

Use `model.material` to override imported slots. Omission preserves the imported value. Explicit zero is meaningful. Unlit bypasses lighting and tone mapping and cannot combine with the layered extensions. Transmission, volume and refraction are unsupported. See the [shader interface](custom-shaders.md) for flags, tangents and material fields.

## Sky and IBL

Set `environment` inside `camera`. Resolve the path from the module's directory.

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

`intensity` scales indirect light, `rotation` is around Y in radians, and `exposure` adds a multiplier that defaults to one. Disable `background` to hide the sky and keep image-based lighting (IBL).

- PNG uses a baked RGBM atlas. `graphics.BakeEnvironment` takes `SkyRadiance` or `PanoramaRadiance`. The atlas height is four times its even width. It stores six GGX levels, diffuse irradiance and a BRDF lookup table. Disable sRGB, premultiplication and mipmaps.
- A 2:1 Radiance HDR or Ultra HDR gain-map JPEG preserves the full-resolution RGBE sky and bakes a 256 × 1024 atlas with 256 samples. Ordinary JPEG, EXR and cubemap import are unsupported. Radiance is limited to 16384 per side and 2²⁶ pixels, Ultra HDR to 16384 per side and 2²⁴ pixels per JPEG.
- Use `hdr.ImportEnvironment` or `ultrahdr.ImportEnvironment` for custom resolutions. Select `render.EnvironmentRGBE` and keep a separate `Panorama` for sharp skies. Dispose both textures if you own them. Bundles manage their own textures.

## Shadows

Add `shadows` to a light. This fragment is the value of `directionalLight`.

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

Choose a power-of-two resolution from 64 to 8192 per tile. One directional map uses `radius` as its half-width. Two to four cascades cover the camera up to `distance`. `splitLambda` controls the uniform/logarithmic split and `cascadeBlend` ranges from 0 to 0.5. For local lights require `0 < near < range`.

Each camera has up to 16 tiles. A directional light needs one per cascade, a point light six, a spot one. Lights without room keep illuminating without shadows. A 2048² color and depth tile costs about 32 MiB. Mask, skin and morph casters work. Blend, unlit and custom shaders do not cast. `NoShadow` excludes casting and receiving.

## SSAO

Screen-space ambient occlusion affects ambient light and IBL. These are the defaults when enabled.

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

Use `radius > bias >= 0` in meters, strength 0–4, resolution scale 0.25–1 and 8, 16 or 32 samples. Zero strength releases the targets. Only depth resolution scales. Half-resolution depth at 1080p costs about 4 MiB. `NoAmbientOcclusion` excludes casting and receiving. Low settings can produce bands or distorted silhouettes.

## SSR

Screen-space reflections replace the corresponding IBL specular term on a hit. Missing or hidden surfaces fall back to IBL. The defaults when enabled are shown below.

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

Use `maxDistance > thickness > 0` in meters, strength 0–1, `maxRoughness` in (0.045, 1], `edgeFade` in (0, 0.5] and 32, 64 or 128 steps. Excess thickness causes leaks. Too few steps can miss thin geometry. Zero strength releases targets. `NoScreenReflection` disables receiving but preserves source visibility. Transparent blends draw afterward. Custom vertex displacement does not update SSR depth automatically.

## Quality and light selection

Camera quality inherits `render3d.Quality` from the world. Presets cap enabled effects. They never turn effects on. Ambient and directional lights take priority, then local lights by estimated influence. Low cannot fit a point shadow.

| Preset | Lights incl. ambient | Tiles | Tile size | Cascades | SSAO maximum | SSR steps |
| --- | ---: | ---: | ---: | ---: | --- | --- |
| low | 8 | 4 | 512 | 1 | Off | Off |
| medium | 12 | 8 | 1024 | 2 | 16, half resolution | Off |
| high | 16 | 16 | 2048 | 4 | 32, full resolution | 64 |
| unset | 16 | 16 | 8192 | 4 | 32, full resolution | 128 |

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

FXAA defaults off. It filters the camera's final premultiplied SDR color before UI. It can soften detail and cannot remove temporal shimmer. The final composite copies color only. Put draws sharing depth in the camera scene stage or disable FXAA.

## Shader generation and verification

After editing [mesh.frag.wgsl](../../render/shaders/mesh.frag.wgsl) or `gles_mesh.vert`, run the generator with `naga`, `spirv-opt` and `glslangValidator` or `glslc` on PATH. After changing DirectX bytecode or generated mesh shaders run `go generate ./render`. See [backend requirements](../platform/desktop-builds.md#graphics-backends).

```sh
python3 render/internal/shadergen/generate.py
```

```sh
GOMAXPROCS=2 GOMEMLIMIT=512MiB LP_NUM_THREADS=2 \
  go test -p 1 -parallel 1 -timeout 90s ./graphics ./ecs ./render
```
