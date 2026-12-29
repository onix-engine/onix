# 虚拟摇杆

[English](virtual-joystick.md) · [文档索引](../README.zh-CN.md)

启用 `ui-widgets`，在 UI 中创建摇杆。需要持续移动时，每个逻辑步读取组件。

```go
joystick := ui.SpawnVirtualJoystick(app.World, ui.VirtualJoystickOptions{
    X: 28, Y: 446, Size: 148, KnobSize: 58,
    DeadZone: .16,
})

value, _ := app.World.Get[ui.VirtualJoystick](joystick)
movement := value.Value // normalized mgl32.Vec2 in [-1, 1]
```

## 读取输入

`RawValue` 是经过轴约束和单位圆裁剪的实际偏移。`Value` 去除死区后将剩余幅度重新映射到 [0, 1]。从按下到松开或取消，`Active` 保持为真。

用 `VirtualJoystickHorizontal` 或 `VirtualJoystickVertical` 锁定轴向。`Value` 改变时发送 `ChangedEvent[mgl32.Vec2]`，按下与释放时发送 `VirtualJoystickActiveEvent`。程序模拟输入使用 `SetVirtualJoystickRawValue` 和 `ResetVirtualJoystick`。

## 绑定已有部件

在 UI 模块的 `Install` 回调中，将控件绑定到摇杆根节点，按 ID 引用两个私有子节点。

```go
content := c.Content()
return content.BindControl("move-stick", ui.VirtualJoystick{
    DeadZone: .16,
    Track: content.MustElement("move-stick-track"),
    Knob: content.MustElement("move-stick-knob"),
})
```

用 `scene.Size2D` 或 `Sprite2D` 设置底盘和摇杆帽的尺寸。如需仅在拖动时显示，设置 `Floating: true`，让根节点覆盖整个输入区域，并关闭 `passThrough`。底盘会出现在按下位置，松开或取消后隐藏。
