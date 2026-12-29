# 系统默认字体

[English](system-fonts.md) · [文档索引](../README.zh-CN.md)

Text2D、UI 控件、HTML 和编辑器在未指定文件时自动使用系统界面字体。`text.DefaultFont()` 在进程内共享解析结果，找不到字体时缓存 nil。默认字体与字形由引擎管理，请勿关闭。HTML 依次选择 `Surface.Font`、World 中的 `*text.Font` 资源和共享默认字体。

## 使用字体

`scene.NewText2D`、`label.SetValue` 和 `ui.SetText` 接受字符串或 `piecetree.Snapshot`。`label.Value` 保存不可变快照，只在需要连续字符串时调用 `label.Value.String()`。

```go
label := scene.NewText2D("Hello")
button := ui.SpawnButton(world, ui.ButtonOptions{
    Width: 120, Height: 32, Label: "Hello",
})
page := html.New(`<div>Hello</div>`)
```

自带字体放在 `resources/`，不要将系统字体路径写进项目 JSON。`font.LoadDefault()` 或 `font.Load(path)` 返回独立拥有的字体。所有使用者及待提交绘制结束后，再调用 `custom.Dispose()`。

```go
face, err := font.Load("resources/fonts/NotoSansSC-Regular.ttf")
if err != nil {
    return err
}
custom := text.NewFont(face)
label.Font = custom
page.Font = custom
// Call custom.Dispose() after all users and pending draws finish.
```

## 枚举与回退

`font.SystemFonts()` 返回只读缓存，包含字体族、路径、集合索引、字重、斜体和等宽标志。枚举只读元数据。`SystemFont.Load()` 打开调用方拥有的字体。支持 TTF、OTF、TTC、OTC。新安装的字体重启进程后可见。

- Android 读取系统字体 XML，优先选择默认无衬线字体族的常规 400 字重，保留 system、product、vendor、data 下的文件名和集合索引，支持 NDK API 24。
- Apple 通过 CoreText 的 `CTFontCreateUIFontForLanguage`、`kCTFontURLAttribute` 和 PostScript 名称确定文件与集合中的字体。
- Windows 查询注册信息与字体目录。Linux 使用 fontconfig 和系统、用户字体目录。

`text.NewFont` 启用逐字形系统回退，可补齐拉丁字体缺失的中文。暂不支持可变轴实例化和复杂文字塑形。首次解析、生成字形与扩容会分配，预热后的字体与字形查找复用缓存。

## 缓存与释放

每个 `text.Font` 最多保留 32 个近期字号/DPI 缓存，每个缓存最多 4096 条普通、子像素、彩色字形和轮廓记录。移出查找缓存后，已有文本仍可使用该字号缓存。

不同字号共享图集页池，按 LRU 保留 8 MiB 纹素。R8 每像素 1 字节，LCD 每像素 4 字节。活跃字形、渲染快照和待提交批次可使页面超出预算。CPU 纹理副本、待上传数据及驱动也占用内存。超大页供活跃字形使用，不挤出较小缓存页。

字形记录弱引用页面，返回的字形固定页面。GC 识别到无人引用的冷页后，下次分配字形或调用 `GlyphCache.FlushUploads` 时在所属渲染线程释放纹理并复用槽位。元数据可按需重建字形。底层 Canvas 调用方在提交字形几何到队列后调用 `Glyph.KeepAlive(canvas)`，保留页面至提交完成。`text.Font.Dispose` 释放剩余页面并关闭拥有的字体。
