# 2D 物理

[English](physics2d.md) · [文档索引](../README.zh-CN.md)

`physics` 用固定步长模拟刚体，支持圆形 `Circle`、有向矩形 `Box` 和带圆头的线段 `Segment`。位置用世界单位，角度用弧度，角速度用弧度每秒。

## 独立模拟

下面的例子创建静态地面和下落的小球，并推进一个逻辑步。

```go
world := physics.NewWorld()
world.Gravity = physics.V(0, -20)
world.Reserve(128, 256)

floor := world.CreateBody(physics.NewBodyDef(physics.BodyStatic))
world.AddCollider(floor, physics.NewColliderDef(physics.NewBox(20, 2)))

def := physics.NewBodyDef(physics.BodyDynamic)
def.Position = physics.V(0, 8)
body := world.CreateBody(def)
world.AddCollider(body, physics.NewColliderDef(physics.Circle{Radius: 1}))

world.Step(1.0 / 60)
position := body.Position()
```

- `BodyDynamic` 响应重力、力、冲量和碰撞。用 `NewBodyDef` 取得默认值，设置 `GravityScale = 0` 可关闭重力。
- `BodyStatic` 保持静止，即使刚从运动状态切换过来，接触速度也为零。
- `BodyKinematic` 按指定速度移动，可以推动动态刚体。`FixedRotation` 可锁定动态和运动学刚体的旋转。

下一次动态模拟会消耗施加的力和扭矩。`ApplyImpulse` 的作用点使用世界坐标，偏心冲量还会改变角速度。正的 `Inertia` 会覆盖根据初始形状估算的转动惯量。

## 接入 ECS

手动安装 `onix.Physics2D`，或在 `resources/project.json` 的 `engine.features` 中启用 `physics2d`。实体需要变换、刚体和碰撞体。

```go
bundle := ecs.NewBundle(3)
bundle.Put(scene.TransformFromXYZ(0, 8, 0))
bundle.Put(physics.NewRigidBody2D(physics.BodyDynamic))
bundle.Put(physics.NewCollider2D(physics.Circle{Radius: 1}))
entity := app.World.Spawn(bundle)
```

固定更新系统将变化的姿态和速度写回 ECS。父刚体移动时，系统同时更新从属刚体的局部变换。写回 float32 变换后，模拟仍保留 float64 精度。直接修改变换会使刚体瞬移。移除刚体或变换会释放相应的物理对象。通过可写的 `RigidBody2D` 施加力、扭矩和质心冲量。

## 接触与事件

双方的类别和对方掩码都必须有交集。组号相同且非零的碰撞体互斥。零值 `Filter{}` 等同 `FilterAll`，如需拒绝所有碰撞，使用 `NewFilter(0, category, 0)`。

传感器只触发事件，静态和运动学刚体之间也能触发。`World.Events()` 返回借用切片，下一步前须复制要保留的事件。ECS 向双方分别发送 `CollisionMessage2D`，法线指向对方。阶段依次为 `CollisionBegin`、`CollisionStay` 和 `CollisionEnd`。替换碰撞体时，即使复用池中的位置，旧接触也会结束，新接触会重新开始。

矩形对保留最多两个裁剪接触点，事件位置取接触区域中点。求解器联合求解支撑冲量，累积摩擦冲量，跨步复用匹配结果，并在位置修正中考虑旋转。圆头线段会检测角点分离轴，嵌入矩形的圆沿最近的面退出。

积分前约束接触速度以减少斜坡滑移，积分后处理新碰撞，再修正穿透。每轮速度求解的恢复速度目标固定。碰撞速度低于每秒一个世界单位与单步重力速度增量两倍中的较大值时，按非弹性碰撞处理。

## 容量与性能

运行中调用 `Reserve` 可扩展刚体池、碰撞体池、空闲列表和临时区，已有句柄和状态保持有效。临时空间取决于接触密度和网格覆盖范围，首次执行仍可能分配。用典型负载预热后，模拟、创建与移除可复用已有容量。

将 `CellSize` 设为典型碰撞体的世界尺寸。网格过大会增加配对比较，过小会增加网格记录。跨越 64 个以上格子的形状单独处理。每对碰撞体只在首个共享格子中产生一次，存储和排序前先过滤。无需修正时提前结束位置迭代，修正产生新接触时重新执行粗检测。

```sh
go test ./physics
go test -race ./physics
go test ./physics -run '^$' -bench BenchmarkWorld2D -benchmem -count=3
```

## 当前限制

采用离散检测。高速物体或薄墙需要更小的固定步长。除矩形对外，每对形状只保留一个接触点。暂不支持连续检测、休眠、关节和复合刚体质量自动重算，`IsSleeping` 返回 false。改变几何形状或使用复合刚体时，可显式设置惯量来改善旋转响应。
