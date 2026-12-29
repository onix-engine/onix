# Linux DRM/KMS 直接显示

[English](linux-drm.md) · [文档索引](../README.zh-CN.md)

`onix_drm` 默认使用 GLES 3、GBM/EGL 和 DRM 翻页直接显示。叠加 `onix_vulkan` 后使用 Vulkan 显示表面和交换链。两种构建均排除 X11、Wayland 和 WebView。交叉编译需目标 C 编译器与对应后端开发库。

## 构建

```sh
CGO_ENABLED=1 GOOS=linux GOARCH=arm64 go build -tags onix_drm -o app ./path/to/app
CGO_ENABLED=1 go build -tags onix_drm,onix_vulkan -o app ./path/to/app
```

GLES 构建需要 EGL/GLES3 头文件和链接库，设备上需要 `libdrm.so.2`、`libgbm.so.1`、`libEGL.so.1`、`libGLESv2.so.2`。Vulkan 自带头文件，链接 `libvulkan.so.1`，需要 `libdrm.so.2` 和目标 GPU 的 ICD，无需 EGL、GLES 或 GBM。

Vulkan 需要实例扩展 `VK_KHR_surface`、`VK_KHR_display`、`VK_EXT_direct_mode_display`、`VK_EXT_acquire_drm_display` 和设备扩展 `VK_KHR_swapchain`。缺少扩展或未取得显示控制权时初始化失败，不会回退到 GLES。支持桌面 Vulkan 或软件渲染的设备仍需单独确认直显能力。

## 选择输出

默认从 `/dev/dri/card0` 扫描到 `card15`，选择首个已连接且有可用 CRTC 的接口。可在应用的 `resources/project.json` 中指定设备。

```json
{
  "window": {
    "width": 1280,
    "height": 720,
    "drmDevice": "/dev/dri/card1",
    "drmConnectorId": 43
  }
}
```

宽高指定逻辑视口，物理输出使用接口首选模式。Vulkan 根据 DRM 文件描述符与接口 ID 匹配物理设备，在首选分辨率下选择最接近的刷新率和兼容平面。多 GPU 系统可用 `drmDevice` 指定支持直显的设备。

以下命令仅查看接口。`modetest -c` 也可列出接口 ID 与模式。

```sh
for connector in /sys/class/drm/card*-*; do
  printf '%s: ' "$connector"
  cat "$connector/status"
  cat "$connector/connector_id" 2>/dev/null
done
```

## 从文本控制台运行

每块 GPU 同时只能有一个 DRM master。桌面合成器占用时，GLES 设置模式可能报 Permission denied，Vulkan 可能无法取得显示控制权。切换到文本终端或 SSH，停止合成器或显示管理器，通过 video 组或 logind ACL 获得主节点读写权限。Ctrl+C 正常退出会恢复 CRTC，SIGKILL 无法清理。Vulkan 依次销毁交换链和表面、释放显示控制权、恢复 CRTC 和接口路由、关闭 DRM 文件描述符。

启动时后端扫描 `/dev/input/event*`，按 evdev 能力识别键盘、鼠标和触摸设备，轮询所有可读的匹配节点。编号不影响选择，稳定帧复用固定缓冲区和队列。

用 `libinput list-devices` 或 `/proc/bus/input/devices` 确认所需节点。启动前通过 input 组、限定范围的 udev 规则或临时 ACL 授权。下例中的 `event3` 需替换为实际设备，节点重建后临时权限失效。

```sh
sudo setfacl -m u:"$USER":r /dev/input/event3
```

显示和输入需在拥有 DRM master 的设备上人工验证。以下模拟测试检查设备、模式和平面选择、初始化失败清理及输出恢复。

```sh
go test -tags onix_drm,onix_vulkan ./render ./window
go test -tags onix_drm,onix_opengl ./render ./window
```

## 排查驱动

```sh
ls -l /dev/dri/card* /dev/dri/renderD*
eglinfo | grep -A4 -i gbm
ldconfig -p | grep -E 'libdrm\.so\.2|libgbm\.so\.1|libEGL\.so\.1|libGLESv2\.so\.2'
```

在同一控制台条件下，`kmscube -D /dev/dri/card1` 可独立检查 DRM/GBM/EGL。`vulkaninfo --summary` 可检查 ICD 和实例扩展，物理设备仍需支持直显。参阅 [VK_EXT_acquire_drm_display](https://docs.vulkan.org/refpages/latest/refpages/source/VK_EXT_acquire_drm_display.html) 和 [VK_KHR_display](https://docs.vulkan.org/refpages/latest/refpages/source/VK_KHR_display.html)。
