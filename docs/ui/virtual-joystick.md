# Virtual joystick

[简体中文](virtual-joystick.zh-CN.md) · [Documentation](../README.md)

Enable `ui-widgets` and create a joystick in the UI. Read the component each tick for continuous movement.

```go
joystick := ui.SpawnVirtualJoystick(app.World, ui.VirtualJoystickOptions{
    X: 28, Y: 446, Size: 148, KnobSize: 58,
    DeadZone: .16,
})

value, _ := app.World.Get[ui.VirtualJoystick](joystick)
movement := value.Value // normalized mgl32.Vec2 in [-1, 1]
```

## Read input

`RawValue` is the physical deflection after the axis constraint and unit-circle clamp. `Value` removes the dead zone and scales the remaining magnitude to [0, 1]. `Active` lasts from press to release or cancel.

Use `VirtualJoystickHorizontal` or `VirtualJoystickVertical` to lock an axis. `ChangedEvent[mgl32.Vec2]` fires when `Value` changes. `VirtualJoystickActiveEvent` reports press and release. For synthetic input use `SetVirtualJoystickRawValue` and `ResetVirtualJoystick`.

## Bind authored parts

In a UI module's `Install` callback, bind the control to the root of the stick and reference its two private children by ID.

```go
content := c.Content()
return content.BindControl("move-stick", ui.VirtualJoystick{
    DeadZone: .16,
    Track: content.MustElement("move-stick-track"),
    Knob: content.MustElement("move-stick-knob"),
})
```

Set the track and knob dimensions with `scene.Size2D` or `Sprite2D`. To show the stick only during a drag, set `Floating: true` and make the root cover the input region. Leave `passThrough` off. The track appears at the press position and hides on release or cancel.
