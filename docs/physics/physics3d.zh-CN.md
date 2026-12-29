# 3D 物理

[English](physics3d.md) · [文档索引](../README.zh-CN.md)

`physics` 的 3D 求解器使用固定步长和空间哈希粗检测，支持过滤、传感器与碰撞消息。碰撞体可用 `Sphere`、`Box3D`、`Capsule`、`ConvexHull`、`Compound` 和静态 `TriangleMesh`。

## 坐标与接入

Onix 使用右手坐标系，+X 向右，+Y 向上，+Z 朝向屏幕外，X 与 Y 的叉积为 Z。相机沿局部 -Z 观察。旋转视口相机只改变投影，世界轴和场景实体保持原样。

手动安装物理系统时使用以下代码。

```go
if err := app.InstallSystems[onix.Physics3D](); err != nil {
	return err
}
```

使用生成的入口时，在 `resources/project.json` 的 `engine.features` 中加入 `physics3d`，或在 **Project Settings → Runtime Features** 启用 **Physics 3D**。2D 和 3D 物理默认均关闭，启用后才会写入生成的安装代码。

给实体添加变换、刚体和碰撞体。例如，创建一个动态球体。

```go
bundle := ecs.NewBundle(3)
bundle.Put(scene.TransformFromXYZ(0, 8, 0))
bundle.Put(physics.NewRigidBody3D(physics.BodyDynamic))
bundle.Put(physics.NewCollider3D(physics.Sphere{Radius: 1}))
entity := app.World.Spawn(bundle)
```

静态地面可使用 `Box3D`。

```go
bundle := ecs.NewBundle(3)
bundle.Put(scene.TransformFromXYZ(0, 0, 0))
bundle.Put(physics.NewRigidBody3D(physics.BodyStatic))
bundle.Put(physics.NewCollider3D(physics.NewBox3D(20, 2, 20)))
app.World.Spawn(bundle)
```

固定步将变化的位置、朝向和速度写回 ECS。父刚体移动时，从属刚体的局部姿态随之更新。静态和运动学刚体读取 `Transform`，手动修改动态刚体的变换会使其瞬移。内部保留 float64 状态，写回 float32 产生的舍入误差不会触发瞬移。`FixedRotation` 锁定动态和运动学刚体的旋转。静态刚体不会因残余速度推动其他物体。

## 接触、稳定性与限制

盒体对裁剪重叠面，保留最多四个支撑点。盒体与凸包、凸包之间以及复合体与凸包会检测分离轴并裁剪边。水平胶囊与盒体可保留两个端点。球体只有一个接触点，嵌入时沿最近出口分离。

求解器联合求解法向支撑约束，累积两条切线轴上的摩擦冲量并复用有效缓存。积分前约束速度，积分后处理新接触并修正穿透的位置和朝向。碰撞速度低于每秒一个世界单位与单步重力速度增量两倍中的较大值时，抑制反弹。

摩擦足够时，物体可以在缓坡上静止。摩擦不足会滑动，球体仍可滚动。静止物体继续响应力和冲量。消息位置取支撑点平均值。复用已删除碰撞体的池位置时，旧接触结束，新接触开始。

盒体、胶囊和凸包的回归用例预热后可复用固定数组和缓存。检测采用离散步长，高速物体和薄墙需要更小的时间步。惯量使用标量近似。盒体通过预处理的网格 BVH 检测各三角形，跨接缝最多保留四点。球体和胶囊也会检测网格三角形。胶囊与凸包、凸包与三角网格及部分复合体配对使用保守的 AABB 近似。复合体与凸包只保留穿透最深的子接触。

## 模型与碰撞资源

模块的 `mod.json` 可引用 glTF 2.0、GLB 和 FBX。导入保留节点变换、多网格和图元、位置、法线、第一组 UV 和三角形索引，缺失法线会自动生成。FBX 使用文件坐标轴和 `UnitScaleFactor`。Vulkan、Metal 和 WebGPU 用存储缓冲区处理蒙皮与形变，WebGL 2 复用 CPU 动态顶点。glTF 的 `CUBICSPLINE` 保留切线并采用 Hermite 插值。不支持非三角形 glTF 图元、退化或非凸的 FBX 多边形。

```json
{
  "space": "world",
  "components": {
    "model": {
      "id": "crate",
      "path": "models/crate.glb",
      "collision": "singleConvex",
      "collisionPath": "resources/collisions/crate.collision.json"
    }
  }
}
```

`PreprocessModuleAssets` 将模型和碰撞 JSON 转成经过验证的 `ONIXBIN2`。发布版直接加载预处理后的二进制资源。

## 施力与消息

```go
body := app.World.GetMut[physics.RigidBody3D](entity)
if body != nil {
	body.ApplyForce(physics.V3(0, 20, 0))
	body.ApplyTorque(physics.V3(0, 2, 0))
	body.ApplyImpulse(physics.V3(3, 0, 0))
}
```

双方都会收到 `CollisionMessage3D`，包含 Begin、Stay 或 End 阶段、对方实体、碰撞类型、法线、接触点和穿透深度。

## 独立模拟

可以直接创建 `World3D`，用 `Reserve` 预留对象池和求解器临时空间。预热后，在容量范围内 `Step` 可复用已有存储。

```go
world := physics.NewWorld3D()
world.Reserve(128, 256)

definition := physics.NewBodyDef3D(physics.BodyDynamic)
definition.Position = physics.V3(0, 8, 0)
body := world.CreateBody(definition)
world.AddCollider(body, physics.NewColliderDef(physics.Sphere{Radius: 1}))

world.Step(1.0 / 60.0)
position := body.Position()
```
