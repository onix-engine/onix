# CSS 动画与过渡

[English](html-css-animations.md) · [文档索引](../README.zh-CN.md)

```html
<style>
  @keyframes pulse { from { opacity: .4 } to { opacity: 1 } }
  .status { animation: pulse 1s ease-in-out infinite alternate }
</style>
<div class="status">Loading</div>
```

动画节点每帧按 `scene.Time.Delta` 推进一次，同帧多次 `html.Sync` 共用时钟。`html.Animating` 可查询运行中或等待延迟的动画。样式、关键帧或布局更新后，同名动画保留进度。移除动画或隐藏子树会取消动画，再次显示时重新开始。

## 支持范围

- `@keyframes` 接受 from/to、百分比、多个选择器和重复偏移。同名定义以最后匹配项为准。组件作用域和视口变化后的媒体查询重解析会保留关键帧。支持 `animation` 简写和八个长属性、多动画、列表循环、小数或无限次迭代、负延迟、四种方向和填充模式、暂停与恢复。
- 可动画化 `transform`、`opacity`、`color`、`background-color` 和四边边框色，背景与边框简写会展开。支持 2D 旋转、平移、缩放、百分比平移、相对长度和二维 `transform-origin`。每个属性独立选择相邻关键帧，缺失端点取基础样式。关键帧内的 `!important` 无效，基础样式的重要声明优先。
- 过渡支持简写、属性/时长/缓动/延迟列表及 `all`。移除匹配属性会取消过渡。只修改时长或缓动且目标不变时，当前过渡沿用原配置。中途反向按 CSS 规则缩短时长并缩放负延迟。缓动支持 linear、ease 系列、cubic-bezier、steps 和 jump-start/end/none/both。
- 颜色用预乘透明度的 sRGB 插值。子节点继承动画文字色，显式颜色独立。`currentColor` 支持文字、背景和边框，也是默认边框色。继承变化可触发后代颜色过渡，移除动画恢复基础色。

每帧直接更新已有变换、透明度和绘制颜色，跳过级联与布局。初始透明元素保留实体，独立边框按边绘制，圆角背景复用纹理和像素缓冲。祖先变换作用于后代，零缩放保持为零。符合条件的 CPU 合成组只在内容改变时刷新纹理，根透明度单独应用。

## 限制

暂不支持几何尺寸、边距、位置、背景图、渐变色标、阴影和滤镜动画。变换按编译后的二维分量插值，缺少完整函数列表匹配和矩阵分解。不支持 3D、透视、矩阵、独立的 translate/rotate/scale 属性，以及先做非均匀零缩放再旋转的奇异组合。

暂缺动画和过渡事件、Web Animations API、动画合成和滚动时间线。含控件、图片、溢出裁剪或动态后代的分组可能需要 GPU 离屏合成，重叠区域透明度可能与 Chromium 不同。颜色支持十六进制、逗号式 rgb/rgba、基本命名色和 currentColor。CSS 全局关键字、`var()` 关键帧及动画与过渡并发时的优先级支持有限。

[动画](https://www.w3.org/TR/css-animations-1/) · [过渡](https://www.w3.org/TR/css-transitions-1/) · [缓动](https://www.w3.org/TR/css-easing-1/) · [颜色插值](https://www.w3.org/TR/css-color-4/#interpolation) · [端点处理](https://www.w3.org/TR/web-animations-1/#the-before-flag)

## 验证

[动画用例](../../tests/htmlcompat/resources/animations.html)覆盖关键帧、过渡、变换和颜色。基准使用 100 个元素，颜色用例更新背景和四边边框。耗时取决于设备、图元数和光栅化面积。

```sh
go test ./html/css ./html/style ./ui/html
go test ./ui/html -run '^$' -bench '^BenchmarkHTMLCSS(Color)?AnimationFrame$' -benchmem
```

```sh
go run ./tests/htmlcompat tests/htmlcompat/resources/animations.html
```
