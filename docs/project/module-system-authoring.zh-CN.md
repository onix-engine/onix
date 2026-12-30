# 创建项目与连接模块

[English](module-system-authoring.md) · [文档索引](../README.zh-CN.md)

## 创建并验证独立项目

在引擎仓库根目录执行下列命令。第一条在同级目录创建项目，第二条只读验证，不打开窗口，也不改写生成文件。

```sh
go run ./editor/cmd/onix new -width 750 -height 1624 ../my-game
go run ./editor/cmd/onix check ../my-game
```

```text
my-game/
  go.mod
  go.sum
  main.go
  onix_generated.go
  resources/
    project.json
    launch/
      logo.png
    scenes/
      main.json
```

场景 ID 是文件名，这里是 `main.json`。新场景的 `modules` 数组为空。在 `resources/project.json` 设置入口和可选顺序，编辑器会在 `resources/scenes/` 发现其他 JSON 场景。

已有入口文件时创建会停止。若上级目录没有 Go 模块，工具创建 `go.mod` 并通过 replace 引用本地引擎。可用 `-module example.com/game -engine-dir /path/to/onix` 指定路径，或用 `-engine-version VERSION` 选择已发布版本。位于已有 Go 模块内的项目直接使用该模块。

应用入口 `main.go` 由你维护。**Save**、**Play**、**Build** 和 `generate` 会更新 `onix_generated.go`。

## 启动画面

新项目用 `OnixRun` 在挂载资源包之前显示启动画面。可直接替换 `resources/launch/logo.png`，或在 **Project Settings → Launch Screen** 中配置。也可以在 `resources/project.json` 中加入以下字段。

```json
{
  "launch": {
    "enabled": true,
    "background": "#14161b",
    "logo": "launch/logo.png",
    "logoScale": 0.24,
    "fit": "cover",
    "progress": {"style": "spinner", "delay": 500, "color": "#ffffff"}
  }
}
```

- 默认启用。背景色默认取 `clearColor`，Logo 默认取 `window.icon`。`logoScale` 指 Logo 最长边占屏幕短边的比例。建议用小图，让首帧尽早显示。
- 可选的 `backgroundImage` 和 `logo` 都相对 `resources/`，支持 PNG、WebP 和 SVG。`fit` 控制背景图如何适应窗口，`cover` 等比铺满并裁剪，`contain` 等比完整显示，`stretch` 拉伸铺满。
- `progress.style` 可选 `spinner`、`bar` 或 `none`。动画只表示仍在加载。`color` 和 `trackColor` 分别设置前景和轨道颜色。`delay` 是动画延迟的毫秒数，有图时默认 500，无图时默认 0。游戏就绪后立即交接，无需等满延迟。

将 `launch.enabled` 设为 `false` 并重新生成代码，默认入口就会跳过启动画面、同步加载场景。桌面、微信和鸿蒙 Vulkan 发布时，如果只有 Logo 需要 PNG 解码器，构建器会尝试把不超过 512 × 512 的 Logo 预处理为无损压缩的预乘像素，省去运行时 PNG 解码器。压缩结果过大时保留原图。

已有项目先在引擎根目录执行 `go run ./editor/cmd/onix generate ../my-game`，然后手动把 `main.go` 中的开窗、加载和运行流程替换为下方入口，保留自己的 App 设置。修改窗口或启动设置后重新生成代码，发布时重新构建宿主。

```go
func main() {
    if err := OnixRun(onix.NewApp()); err != nil {
        panic(err)
    }
}
```

需要记录第一帧游戏画面的提交时间时，可使用[自定义启动入口](module-runtime.zh-CN.md#挂载与调度)。

## 显示第一个精灵

在新项目中创建 `resources/card/mod.json`，定义一个宽 160、高 96 个逻辑单位的蓝色矩形。纯色精灵无需图片或 Go 行为。

```json
{
  "space": "ui",
  "components": {
    "size": [160, 96],
    "sprite": {"texture": {"color": "#3264d9"}}
  }
}
```

在新项目的 `resources/scenes/main.json` 中添加实例。`id` 标识当前场景内的实例，`mod` 指向相对项目根目录的模块目录。

```json
{
  "modules": [
    {"id": "card", "mod": "resources/card"}
  ]
}
```

回到引擎仓库根目录执行以下命令。校验应报告一个场景和一个模块定义。修改 Go 声明或引擎能力后也需要重新生成代码。新建的独立项目首次运行前，用 `go mod tidy` 补齐生成代码所需的间接依赖。

```sh
go run ./editor/cmd/onix check ../my-game
go run ./editor/cmd/onix generate ../my-game
cd ../my-game
go mod tidy
go run .
```

## 编辑器工作流

1. 在引擎仓库根目录运行 `go run ./editor/cmd/onix ../my-game` 打开项目，在 **Scenes** 选择场景。新建或复用定义，调整实例位置、父级和顺序。拖动松开后形成一次撤销记录。
2. 在 **Mod** 修改单个实例的位置、启用与可见状态、槽值覆盖。留空继承默认值。修改定义会影响所有实例。只有视觉槽提供位置控制。
3. 选择 **Connections → Add connection**，先选 **From**，再从 **To** 选择接收相同 Go 类型的方法。**Edit names** 可手填端点，**Refresh ports** 可保留草稿并重新读取 Go 声明。补全声明后运行 `check`。
4. Ctrl+S 保存，Ctrl+Z/Y 连同相关连线一起撤销或重做。**Play** 保存、校验、生成代码并在项目根目录运行。**Stop** 停止构建或游戏。**Build** 按目标平台预处理并导出。

重命名或移动实例会保留连线。复制子树只复制内部连线。删除实例会移除相关连线并保留定义。复制为新模块可同时复制私有文件。编辑器阻止删除仍被引用的定义，已删除文件移入 `resources/.editor-trash` 以便撤销。

刷新可发现文件并清理图片缓存。外部编辑冲突后重新打开文档。预览仅读取数据，文字、图集、动画和服务输出可能显示占位内容。实际行为用 Play 检查。

## 模块资源与数据

模块只需 `mod.json`。可从 `{}` 开始，也可用相对模块目录的路径声明命名资源。

```json
{
  "resources": {
    "ui": { "kind": "font", "path": "ui.ttf" },
    "metadata": { "kind": "data", "path": "custom/font-info.json" }
  }
}
```

用 `OpenResource` 打开已声明的名称，`OpenFile` 打开私有路径。文件必须位于模块内。绝对路径、反斜杠、向上越界、符号链接逃逸和跨模块访问均无法通过校验。模块不能互相导入实现，共享协议放在 `contracts`。

| 配置内容 | 存放位置 |
| --- | --- |
| 应用系统与平台服务 | `engine.features`、`app.InstallSystems[T]()` 和 `module.Host` |
| 实例、放置与连线 | 场景 JSON。每个实例有场景内唯一的 `id`、`mod` 路径及可选的 `placement`、`slots`、`children`。 |
| 共享定义 | `mod.json` 包含 `space`、局部变换、`components`、私有 `elements`、命名资源、槽和可选的 `"behavior":"Mod"`。 |
| 单个实例内的重复对象 | 准备私有[预制体](module-runtime.zh-CN.md#私有实体与预制体)。 |

空间内容选用 `ui`（默认）或 `world`。位置、缩放接受两个或三个有限数值，旋转接受一个 Z 轴角度或三个欧拉角，单位为弧度。实例放置与局部变换独立，局部动画不会移动子实例的放置位置。

纯逻辑模块使用 `{"space":"none","behavior":"Mod"}`。省略放置、可见性、变换、元素、组件和视觉槽。`c.Root()` 为零值，`c.Content()` 为 nil。空间子模块挂在最近的空间祖先或场景根下，仍随逻辑父级销毁。

- `components.sprite.texture` 从 `color`、`image`、`atlas` 三选一。图集还需 `frame`。默认精灵为白色。`components.size` 设置绘制、布局和命中测试使用的逻辑宽高，省略时使用精灵固有尺寸。
- `components.rigby2d.source` 用 `id`、`skeleton`、`atlas`、`texture` 描述单页图集。在组件上设置 `animation`、`loop`、`skin` 和 `speed`。每个实例有独立播放器。参阅 [Rigby2D 图集示例](../../examples/rigby2d_gallery/gallery/mod.json)。
- [自定义着色器](../rendering/custom-shaders.zh-CN.md)挂在私有元素上。动态打开文件的配置见[资源打包](resource-packages.zh-CN.md)。

## 类型化连线

[Flappy 场景](../../examples/flappybird/resources/scenes/main.json)将输入传给模拟模块，再将结果交给表现模块。以下精简示例可省略场景行为。

```json
{
  "modules": [
    {"id":"input","mod":"input"},
    {"id":"simulation","mod":"simulation"},
    {"id":"presentation","mod":"resources/presentation"}
  ],
  "connections": [
    {"from":"$input","to":"input.Input"},
    {"from":"input.Action","to":"simulation.OnAction"},
    {"from":"simulation.Frame","to":"presentation.OnFrame"}
  ]
}
```

端点写作 `实例ID.导出成员`。单独的名称指场景行为。接收方必须是指针接收者方法，签名为 `func(*module.Context, T) error`。两端使用相同的 Go 类型。仅用于 Go 消息的类型无需 JSON 定义或 `RegisterValue`。下面三段代码分别放在不同模块包中，表现模块需自行实现 `showScore` 方法。

```go
// In the input module
type Mod struct { Action module.Out[module.Signal] }

func (m *Mod) Input(_ *module.Context, value module.Input) error {
    if value.Event.Kind == scene.InputEventPress {
        return m.Action.Emit(module.Signal{})
    }
    return nil
}

// In the simulation module
type Mod struct {
    Frame module.State[contracts.FlappyFrame]
    score int64
}

func (m *Mod) OnAction(_ *module.Context, _ module.Signal) error {
    m.score++
    return m.Frame.Set(contracts.FlappyFrame{Score: m.score})
}

// In the presentation module
func (m *Mod) OnFrame(c *module.Context, frame contracts.FlappyFrame) error {
    return m.showScore(c, frame.Score)
}
```

| 传递方式 | 使用场景 |
| --- | --- |
| `$input` | 将 `module.Input` 同步交给已连接的接收者。没有连线时，在场景的 `OnMessage` 中路由 `module.InputTopic`。 |
| `module.Out[T]` | 保留每次操作。`Emit` 用一条队列记录按连线顺序通知所有启用的接收者。派发期间发送的事件进入下一批。 |
| `module.State[T]` | 提交结构修改前发布最终变化的快照。首次写入零值也会发布，相同快照会跳过。在批次外调用 `Set` 会立即发布。 |
| `Send` 或 `BindRequester` | 在运行时选择接收方，或请求回复。参阅[消息与请求](module-runtime.zh-CN.md#消息与请求)。 |

运行时在 `Install` 前绑定端口，全部安装后连接实例。初始事件可发给稍后安装的实例。状态按依赖顺序发布，同层按首次写入顺序处理。修改本轮已交付的状态会返回 `module.ErrStateCycle`，需要反馈时用事件。状态值须不可变且可安全比较，嵌套字段也不能含接口、渲染句柄或文本渲染结果。未连线输出不分配载荷缓冲和快照。

## 生成与发布

`check` 和 `generate` 校验实例名、端口、签名和载荷类型。错误会标明场景和连线索引。验证失败时保留原生成文件。项目类型在 `contracts/onix_generated.go` 中生成字段顺序稳定的结构体和槽值解码器。

Go 动态创建的内容所需系统在 `engine.features` 声明。生成器扫描已注册场景，选取内容类型、系统和解码器。例如 `render2d` 选择完整 2D 写入器，`render3d` 启用模型与光照，`physics3d` 启用刚体与碰撞事件。需求变化后重新生成。

在引擎仓库根目录，按目标平台选择一条命令。

```sh
go run ./editor/cmd/onix build -platform windows -mode release ../my-game
go run ./editor/cmd/onix build -platform web -mode release ../my-game
go run ./editor/cmd/onix build -platform android -mode release ../my-game
```

发布版从 `base.dat` 读取 `resources/modules.bin`。数据结构改变后需要同时重新生成注册代码和资源包。继续阅读[运行时与场景生命周期](module-runtime.zh-CN.md)、[资源打包](resource-packages.zh-CN.md)和[示例项目](../../examples/)。
