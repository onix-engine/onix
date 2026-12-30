# 模块运行时与场景生命周期

[English](module-runtime.md) · [文档索引](../README.zh-CN.md)

先完成[项目创建与类型化连线](module-system-authoring.zh-CN.md)。每个运行时只有一个前台场景，预加载使用独立队列。每次挂载都会创建独立的行为、槽和私有实体。

## 挂载与调度

默认入口 `OnixRun(app)` 先开窗，再准备项目和入口场景。加载期间游戏时钟与逻辑暂停。第一帧游戏画面成功提交后，引擎释放启动图、绑定游戏输入，在宿主线程调用一次可选回调。可在 `main` 中自定义该回调。

```go
app := onix.NewApp()
launch := OnixLaunch()
launch.FirstGameFrame = func() { println("first game frame") }
if err := app.RunModules[OnixContentProfile](launch); err != nil {
    panic(err)
}
```

关闭启动画面并重新生成代码后，`OnixRun` 通过 `LoadModules` 同步加载入口场景，构建时可裁剪未使用的预加载代码。上面自定义入口直接调用的 `RunModules` 始终异步加载，即使 `launch.enabled` 为 `false`。

后台任务负责挂载资源包和准备场景内容。`Install` 和 `Enter` 在主线程运行，入口场景通过 `BeginEntry` 分帧上传资源后激活。每次推进的预算为 4 ms、4 MiB 和 16 个资源。单个回调或上传无法中断，可能超过预算。Web 和微信的 Wasm 任务还与宿主共享执行时间。

需要在运行前同步预热其他场景时，参考[手动入口](../../examples/flappybird/main.go)。`onix.OpenModuleProject()` 首次调用会挂载二进制项目，开发时也可读取源目录。编译结果在运行期间保持只读，向 `OnixModuleOptions` 传入相同的资源根。先调用 `OnixInstallSystems(app)`，再用 `app.LoadModules[OnixContentProfile]` 加载。宿主负责开窗，加载时校验 `compiled.Systems` 并启动入口场景。

无窗口宿主可用 `module.New[P]`，并调用一次 `runtime.Manager().StartEntry()`。用 `module.WithContent[P, F]` 组合能力，或使用 `module.FullContent`。缺少能力时挂载与预加载会失败。仅用基础配置创建 `scene.Text2D` 时需调用 `scene.RegisterTextLayout2D(world)`。工具通过 `project/compiler` 编译源码，游戏通过 `project` 加载运行时数据。

每个活跃帧先处理输入，运行零次或多次固定逻辑步，再于绘制前调用一次 `FrameUpdate`。首帧和视口变化后至少执行一步。所有回调都在窗口线程使用同一个 World。详见[调度顺序](../engine/design.zh-CN.md#固定逻辑步与绘制)。

每步由 `ModuleEvents` 确定本批消息，`FixedUpdate` 调用已注册的模块更新。`Tick.Delta` 以秒为单位，`Update` 使用固定步长，`FrameUpdate` 使用帧间隔。未实现 `Update` 的服务不会收到空回调。更新、排队消息和待处理请求会阻止休眠。耗时更新会延迟绘制，可将 CPU 密集工作交给后台任务，在系统回调中应用结果。

只实现需要的回调。项目根包中的场景行为使用相同签名。

```go
func (m *Mod) Install(*module.Context) error
func (m *Mod) Enter(*module.Context, module.SceneStartup) error
func (m *Mod) Exit(*module.Context) error
func (m *Mod) Suspend(*module.Context) error
func (m *Mod) Resume(*module.Context, module.SceneStartup) error
func (m *Mod) Update(*module.Context, module.Tick) error
func (m *Mod) FrameUpdate(*module.Context, module.Tick) error
func (m *Mod) OnMessage(*module.Context, module.Message) error
func (m *Mod) Destroy(*module.Context) error
```

## 私有实体与预制体

`Context` 和 `Content` 检查实例所有权。通过 `Reparent` 修改层级。活动状态、图层、输入处理器和视觉挂载点由引擎管理。检查 `Each` 返回的错误。已有组件原位替换，添加组件、生成实体、改父级和销毁延迟到最外层查询或回调批次结束时提交。新实体可以立即初始化，提交后才进入查询。

```go
type velocity struct{ X, Y float32 }
type Mod struct{ projectile module.Prefab }

func (m *Mod) Install(c *module.Context) error {
    bundle := ecs.NewBundle(5)
    bundle.Put(scene.UITransformFromXY(0, 0))
    bundle.Put(velocity{Y: -150})
    m.projectile = c.Content().PreparePrefab(bundle)
    return nil
}

func (m *Mod) Fire(c *module.Context, _ module.Signal) error {
    c.Content().SpawnPrefab(m.projectile)
    return nil
}
```

`PreparePrefab` 复制静态值。依赖新实体的值用 `bundle.PutEntity` 计算。默认父级是模块根，显式指定时须为本实例内存活的静态实体。无效生成或命令容量耗尽会触发 panic。销毁只执行一次，包含逻辑模块下的生命周期子级。

`module.HTML` 句柄在替换或销毁后失效。`SetSelectedIndex(-1)` 清除实时选择，保留默认值且不触发用户事件。输入保留元素及 HTML 标识，碰撞消息携带私有名称和接触数据。

## 消息与请求

发送给指定实例用 `c.Send("status", "setText", "Ready")`，发送给场景用 `module.SceneTarget`。频繁发送时在 `Install` 中绑定 `BindEmitter[T]`。消息只在当前场景内派发。目标不存在或已销毁时返回 `ErrUnavailable`，禁用的接收方跳过派发。

没有显式 `$input` 连线时，场景可根据发送方路由输入。下例中空发送方表示无目标的键盘输入。

```go
func (m *Main) OnMessage(c *module.Context, message module.Message) error {
    if message.Topic != module.InputTopic { return nil }
    value, ok := message.Value[module.Input]()
    if !ok { return module.ErrType }
    if message.From == "start" && value.Event.Kind == scene.InputEventTap {
        return c.Send("simulation", "start", module.Signal{})
    }
    // The scene explicitly chooses modules that receive keyboard input.
    if message.From == "" { return c.Forward("keyboard", message) }
    return nil
}
```

只在 `OnMessage` 中转发。场景的 `Forward` 直接转交当前借用值并保留 `From`，`ForwardAs` 还能改变主题。模块转发进入下一批。请求最多转发给一个目标。回调结束后还要使用的数据需复制，引用型载荷在派发完成前保持不可变。

```go
// In the requester’s Install method
requester, err := c.BindRequester[string, int64]("length")
if err != nil { return err }
id, err := requester.SendTo("service", "hello", module.RequestOptions{TimeoutTicks: 120})
if err != nil { return err }

// Inside the service OnMessage:
if message.IsRequest() && message.Topic == "length" {
    request, ok := message.RequestValue[string, int64]()
    if !ok { return module.ErrType }
    return request.Reply(c, int64(len(request.Value)))
}

// Inside the requester OnMessage:
if message.IsReply() && message.Topic == "length" {
    result, ok := message.ResultValue[int64]()
    if !ok { return module.ErrType }
    if result.Err != nil { return result.Err }
    // result.ID and result.Value belong to this request.
}
```

`SendTo` 指定服务，`Send` 经场景路由。`Reply` 和 `Fail` 按原主题排队返回结果。直接往返至少需要两批。默认超时为 120 个逻辑步。用 `Cancel` 取消自己的请求。销毁服务会取消未回答的请求，已排队的回复仍可能送达。

默认容量为 256 个事件、128 个请求和 128 条结构命令。需处理 `ErrQueueFull`、`ErrPendingFull` 和 `ErrCommandFull`。回复失败后仍保有回复权，可在超时前重试。可用同一请求者最多四个槽的修订号防止旧结果覆盖新值。应用结果前处理 `ErrStaleRevision`。

## 槽与视觉输出

在 `mod.json` 为每个槽声明类型。可用 `string`、`bool`、`number`、`int`、`color`、`vec2`、`vec3`、项目结构体或顶层 `visual`。`writable` 默认为 true。视觉槽的默认值省略或为 null。数据槽有修订号，无实体。视觉槽拥有私有挂载点。

```go
type Mod struct { text module.Slot }

func (m *Mod) Install(c *module.Context) error {
    var err error
    m.text, err = c.Slot("text")
    return err
}
// Update and Destroy are optional. onix_generated.go registers the behavior.
```

通过 `Slot.Read[T]` 和 `Set` 读写。`SlotValue.Fields` 为借用值。应用的 `SlotWriter` 校验后将写入排到下一批。`OnSlotsChange` 合并变化，服务无需逐帧轮询。

`FontService.Load` 打开服务的命名字体。`FontService.Render` 返回带逻辑尺寸的不可变输出。宽度控制换行，正尺寸裁剪对应轴，零表示不限制。在回复处理器中将输出存入视觉槽。

```go
// Reply handles are borrowed; SetVisual retains an independent slot lease.
if result.Err != nil { return result.Err }
return label.SetVisual(result.Value.Output)
```

`SetVisual` 独立持有租约并释放旧输出。传入空句柄可清空槽。`Reply` 或 `Out.Emit` 成功时转移 `RenderOutputHandle` 或 `TextRenderResult` 的所有权，失败时仍归发送方。接收者只借用输出，长期使用需配对调用 `Retain` 和 `Release`。未连接、过期或取消的交付会释放排队的租约。默认最多 512 个租约，每种字体缓存 128 项。需处理 `scene.ErrOutputCapacity`。

## 场景预加载、保留与覆盖层

```go
manager := app.Modules().Manager()
ready, err := manager.Preload(module.ScenePreloadRequest{Scene: "game.json"})
if err != nil { return err }
// Commit activation at a safe application boundary, reusing loaded entities.
return manager.Activate(ready, module.SceneActivationOptions{})
// The current scene can also call c.Switch; matching Ready instances are reused.
```

- 应用用 `Manager.Switch` 排队切换，场景处理器可用 `c.Switch`。模块调用返回 `ErrOwnership`。目标依次经过 Loading 和 Ready，再激活。准备阶段有独立的时钟、队列和请求。默认启动预算为 32 批、4096 个事件。Ready 场景跳过普通更新和绘制。
- `Preload` 会阻塞。需要加载画面时，保留 `BeginPreload` 返回值，在所属线程的安全帧边界调用 `Advance(budget)`。安装、回调和布局可能超出预算。完成后将 `preloader.Scene()` 传给 `Activate`。用 `Discard` 取消或释放未使用的场景。
- 首次激活前执行 `Enter`。默认销毁离开的场景。设置 `"exitPolicy":"retain"` 后，执行 `Exit` 和 `Suspend` 仍保留行为、槽及租约。`Resume` 不重复安装和启动。覆盖层让背景保持可见，同时暂停其输入、模拟、动画和托管资源。
- 离开场景的操作提交后，丢弃未交付的事件、写入和请求。存活场景仍会收到 `scene.switch.result`。每次切换在 `CommandCapacity` 内预留两个通知。遇到 `ErrCommandFull` 时先派发待处理结果再重试。嵌套切换或重入派发可能返回 `ErrBusy`。
- 提交前失败时源场景保持活跃。提交后即使清理失败，目标场景仍保持活跃。宿主从帧返回值、存活场景从 `SceneSwitchResult.Err` 获取错误。重试前先检查 `Manager.Active()`。`App.Destroy` 关闭运行时。

## 验证

```sh
go test . ./module ./project ./editor/cmd/onix -count=1
go test ./scene -run 'Test(RenderOutput|Text2D|DrawScreenText2D)' -count=1
go test ./editor -run '^(TestWorkspace|TestModuleBuild)' -count=1
go test ./module -run '^$' -bench 'Benchmark(TypedPorts|Prefab|Dispatch|SlotUpdate|StructuredSlotEvent|RequestReply|VisualReply|CachedFontRequest)$' -benchtime=200ms -benchmem
```
