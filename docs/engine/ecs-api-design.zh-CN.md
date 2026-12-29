# ECS API 与所有权

[English](ecs-api-design.md) · [文档索引](../README.zh-CN.md)

通过 World 创建实体、管理组件。实体句柄只能在其所属 World 使用。模块私有实体通过[模块内容接口](../project/module-runtime.zh-CN.md)操作。

## 访问与遍历

| 操作 | 返回值与有效期 |
| --- | --- |
| `Get`、`GetResource` | 返回值副本和是否存在的标志。 |
| `GetRef`、`GetResourceRef` | 按约定只读借用 `*T`。缺失时返回 nil，存储的空指针本身仍有地址。 |
| `GetMut`、`GetResourceMut` | 借用可写指针。可写组件访问会记录变更。`MustMut` 在缺失时报告实体和类型。 |
| `BindComponent[T]()` | 重复查找时缓存绑定。结构修改后重新获取 `Row(entity)`。 |

通过类型化查询视图的 `.All` 遍历。`Get` 复制，`Ref` 只读，`Mut` 写入。`CommitComponent` 写入前比较可比较的值。只在迭代内使用借用引用，结构修改通过命令排队。

`QueryEntities` 和 `ChangedEntities` 返回 `EntityQuery`。`In` 借用经过校验的有序实体列表，`Unscoped` 跳过当前作用域。`QueryScopeKey` 返回当前作用域及成员修订号。`ComponentRevision[T]()` 的第二个返回值跟踪存储变化。

`MessageReader.All` 在进入每次循环前推进游标并借出消息指针。提前退出会保留未读消息，需要长期使用的数据应复制。`Discard` 在常数时间内跳过当前读者的消息，不影响其他读者。

## 帧末维护与查询作用域

`App.Step` 在绘制后调用 `World.Maintain`。自行驱动 World 时，等迭代器、行、组件引用和绘制快照使用完毕，每帧末调用一次。维护可移动存储，原型和列的身份保持不变。

`QueryScope.Reset(nil)` 清空成员和缓存。`ReleaseCache` 保留借用的成员列表，释放已编译的成员索引及作用域值。连续 30 次维护未使用的作用域也会释放缓存。之后需重新获取作用域值。

## 类型化创建与结构修改

动态内容用 `Bundle`。重复创建时复用 `PreparedBundle` 或类型化生成器。`NodeSpawner[T]` 只绑定一次 UI 节点布局。用 `Reserve` 预留批量创建的容量，向 `Spawn` 传入 `NodeOptions` 和内容。节点默认可见且锚定左上角，固定组件类型不能重复。

`PrepareRemoval` 和 `NewPatch1` 至 `NewPatch8` 绑定到所属 World。立即修改用 `Apply`，遍历期间用 `Queue(world.Commands(), entity, ...)`。仅移除组件时，组件缺失或实体过期会返回 false，变更时钟保持不变。清理钩子能看到完整的源行，保留组件的 Added 和 Changed 时间戳维持原值。

`FlushCommands` 按顺序执行命令，包括构建器和清理钩子追加的命令。递归刷新会触发 panic。错误或 panic 会释放待执行命令的预留空间和载荷，已完成的操作及钩子的外部影响仍然生效。

## UI 更新与查找

可比较的值使用 `SetIfChanged`。`SetText`、`SetPosition` 和 `SetSize` 只比较目标字段，保留布局缓存和无关变换。安装时缓存句柄并首次赋值，后续先比较再格式化。缺失属于错误时单独检查。

`html.ControlByID` 在单个表面内按文档顺序查找首个匹配 ID。同步前节点可能没有实体。替换 DOM、重命名或重建实体后需重新检查。通过控件 API 修改实时文本、选区和输入法组合状态，以区分编辑值和属性默认值。模板部件唯一时可使用 `FindPart`。

## 包边界

```mermaid
flowchart TD
    App[onix / project] --> HTML[ui/html]
    App --> UI[ui]
    App --> Rendering[scene/render3d]
    HTML --> UI
    HTML --> Scene[scene shared geometry and basic 2D runtime]
    UI --> Scene
    Rendering --> Scene
    Scene --> ECS[ecs]
    HTML --> ECS
    UI --> ECS
    Rendering --> ECS
```

`ecs` 管理存储、查询、命令、调度、资源和消息。`scene` 负责层级、变换、可见性、相机、共享几何、输入与动画。`ui` 管理布局和控件，`ui/html` 同步 DOM，`scene/render3d` 提取 3D 内容并管理材质。`project` 加载场景和模块，`onix` 组装系统。

## 验证

覆盖提前退出、panic 清理、变更过滤、嵌套查询、排队修改、实体代际复用和交换行。运行 `go test ./ecs`，将初始化与[预热后的性能](performance.zh-CN.md)分开测量。
