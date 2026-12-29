# 原生 HTML 与滚动

[English](html.md) · [文档索引](../README.zh-CN.md)

从 `github.com/onix-engine/onix/ui/html` 调用 `html.New(source)` 创建表面。Onix 解析 HTML、计算 CSS 样式与布局，再生成可复用的 UI 和绘制状态。需要动效时参阅 [CSS 动画与过渡](html-css-animations.zh-CN.md)，需要执行脚本时使用 [WebView](webview.zh-CN.md)。

## DOM 解析与属性

`parse.Parse(source)` 返回独立的树。若上一次的树可丢弃，可复用零值 `parse.Parser`。下次 `Parse` 或 `Reset` 会让借用的节点、属性、子节点切片和解码字符串失效。`Reset` 清除引用并保留容量，赋值 `parse.Parser{}` 可释放容量。并发任务各用一个解析器，首次使用后保持地址不变。

解析器按 [HTML 建树规则](https://html.spec.whatwg.org/multipage/parsing.html)处理不规范标记、表格、模板及 SVG/MathML。开头为 doctype、`html`、`head` 或 `body` 时解析完整文档，其余输入按 body 片段处理。DOM 省略注释和 doctype。分词按启用脚本处理，渲染时不执行脚本。打开的元素超过 512 层会返回 `parse.ErrNestingDepth`。

```go
element := node.NewElement("div", node.Attribute{Name: "id", Value: "status"})
element.SetAttr("data-state", "")
value, present := element.Attr("data-state") // An empty value can be present.
element.RemoveAttr("data-state")
```

用 `AttrValue` 只取字符串，`Attributes()` 无序遍历，`SortedAttributes()` 获得确定顺序，`SetAttributes` 整体替换。重复属性保留首值。HTML 名称忽略 ASCII 大小写，外来名称保留 `viewBox` 等规范拼写。模板克隆共享属性存储，写入时分离。复用解析器借出的字符串仍随解析结果失效。

## 可见性与绘制裁剪

`visibility: hidden` 保留布局、滚动范围和控件状态。子节点可用 `visibility: visible` 恢复显示。隐藏控件跳过绘制和命中测试，失去键盘焦点，值和选区保留。不透明度和滤镜分组会绘制恢复可见的后代。普通盒子的 `visibility: collapse` 按隐藏处理，暂不支持表格和 Flex 的特殊折叠布局。参阅 [CSS 可见性](https://drafts.csswg.org/css-display-3/#visibility)。

溢出裁剪保留完整布局树，只在滚动裁剪区附近挂载普通视觉元素和静态效果纹理。每个裁剪轴的预绘范围取 256 CSS 像素和该轴视口尺寸中的较大值。在缓冲区内滚动可以复用绘制结果，跨过更新阈值可能产生分配。变换、动画、外部绑定及部分滤镜组可能扩大保留范围。表面尺寸限制布局，裁剪遵循 [CSS overflow](https://www.w3.org/TR/css-overflow-3/)。

## 粘性定位

```html
<div style="height:200px;overflow:auto">
  <div style="position:sticky;top:0;background:white;z-index:1">Header</div>
  <div style="height:1000px">Content</div>
</div>
```

粘性元素保留在文档流中，渲染器在变换和命中测试前更新位置。最近的 `overflow: auto`、`scroll` 或 `hidden` 祖先提供滚动参照，没有时使用表面视口。`overflow: clip` 会继续向外查找。偏移按轴计算，支持百分比和 `calc()`。粘性表格行和单元格受表格边界约束。粘性子树离开滚动缓冲区后仍保持挂载。无独立盒子的行内元素和外部 `SetNodeScroll` 绑定缺少定位几何。参阅 [CSS 粘性定位](https://www.w3.org/TR/css-position-3/#stickypos-insets)。

## 滚动条

默认滚动条覆盖内容。可在 `ui.ScrollAreaOptions`、`ui.ScrollArea`、`ui.ListOptions[T]`、`html.Surface` 或 `layout.Cache` 设置 `ReserveScrollbarSpace` 预留空间。

```go
area := ui.SpawnScrollArea(world, ui.ScrollAreaOptions{
    Width: 120, Height: 80,
    ContentWidth: 120, ContentHeight: 160,
    ReserveScrollbarSpace: true,
})
metrics, _ := ui.GetScrollAreaMetrics(world, area)

surface := html.New(`<div style="width:120px;height:80px;overflow:auto;scrollbar-width:thin"><div style="height:160px"></div></div>`)
surface.ReserveScrollbarSpace = true
```

预留空间会缩小内容视口，可能导致另一轴溢出，外框尺寸保持不变。原生滚动区或列表设置 `BarSize: -1`，HTML 容器使用 `overflow: auto; scrollbar-width: none`，可隐藏两轴滚动条且不占空间，仍能用滚轮或触摸滚动。改变模式或宽度后，系统更新范围并限制当前偏移。参阅[滚动条宽度](https://www.w3.org/TR/css-scrollbars-1/#scrollbar-width)和[布局](https://www.w3.org/TR/css-overflow-3/#scrollbars)。

## 验证

```sh
go test ./html/parse ./html/layout ./ui/html
go test ./html/parse -run '^$' -bench '^BenchmarkParserReuse$' -benchmem
go test ./ui/html -run '^$' -bench '^BenchmarkHTML(PaintCull|Visibility)' -benchmem
```

[Chromium 兼容性用例](../../tests/htmlcompat/README.md)
