package markdown

import (
	"bytes"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/html/parse"
	"github.com/onix-engine/onix/scene"
	uinode "github.com/onix-engine/onix/scene/node"
	notosanssc "github.com/onix-engine/onix/testdata/fonts/Noto_Sans_SC"
	engineui "github.com/onix-engine/onix/ui"
	htmlui "github.com/onix-engine/onix/ui/html"
)

func markdownToHTML(value string) string {
	runtime := markdownRuntimeFor()
	var output bytes.Buffer
	if err := runtime.document.Convert([]byte(value), &output); err != nil {
		return ""
	}
	return output.String()
}

func TestMarkdownConvertsAndRendersThroughHTML(t *testing.T) {
	world := newUIWorld(t)
	value := "# Heading\n\n**bold** and [docs](https://example.com).\n\n- one\n- two\n\n```go\nfmt.Println(1)\n```\n\n| Name | Value |\n| --- | ---: |\n| A | 10 |"
	entity := SpawnMarkdown(world, MarkdownOptions{Width: 320, Value: value, PassThrough: true})

	html, ok := world.Get[htmlui.Surface](entity)
	if !ok {
		t.Fatal("Markdown entity has no HTML component")
	}
	for _, tag := range []string{"h1", "strong", "a", "pre", "code", "table"} {
		if markdownDOMFirst(html.Document, tag, "") == nil {
			t.Fatalf("converted DOM does not contain %q", tag)
		}
	}
	if html.Value != "" || html.CSS == "" || html.Width != 320 || !html.PassThrough {
		t.Fatalf("HTML configuration = %#v", html)
	}

	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	layout, ok := htmlui.Bounds(world, entity)
	if !ok || layout.Width <= 0 || layout.Height <= 0 {
		t.Fatalf("Markdown HTML layout = %#v, ok=%v", layout, ok)
	}
	firstChildren := markdownHTMLChildren(world, entity)
	if len(firstChildren) == 0 {
		t.Fatal("Markdown HTML did not create visual children")
	}

	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	if children := markdownHTMLChildren(world, entity); !slices.Equal(firstChildren, children) {
		t.Fatalf("stable Markdown HTML was rebuilt: before=%v after=%v", firstChildren, children)
	}

	UpdateMarkdown(world, entity, MarkdownOptions{Width: 320, Value: "## Replacement"})
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	for _, child := range firstChildren {
		if world.IsAlive(child) {
			t.Fatalf("stale Markdown HTML child %d is still alive", child)
		}
	}
}

func TestMarkdownPresentationUpdatesReuseConvertedHTML(t *testing.T) {
	world := newUIWorld(t)
	style := DefaultMarkdownStyle(engineui.DefaultTheme())
	entity := SpawnMarkdown(world, MarkdownOptions{Width: 240, Value: "**stable**", Style: &style})
	before, _ := world.Get[htmlui.Surface](entity)
	UpdateMarkdown(world, entity, MarkdownOptions{Width: 320, Value: "**stable**", Style: &style})
	resized, _ := world.Get[htmlui.Surface](entity)
	if resized.Width != 320 || resized.Document != before.Document || unsafe.StringData(resized.CSS) != unsafe.StringData(before.CSS) {
		t.Fatal("width update rebuilt Markdown DOM or CSS")
	}
	style.Heading = graphics.ColorFromRGB(13, 44, 71)
	UpdateMarkdown(world, entity, MarkdownOptions{Width: 320, Value: "**stable**", Style: &style})
	styled, _ := world.Get[htmlui.Surface](entity)
	if styled.Document != before.Document || styled.CSS == before.CSS {
		t.Fatal("style update rebuilt Markdown DOM or retained old CSS")
	}
}

func TestMarkdownDirectDOMMatchesHTMLTree(t *testing.T) {
	for _, source := range []string{
		"# Heading\n\n**bold** and [docs](https://example.com/a?b=1&c=2)",
		"3. three\n4. four\n\n- [x] done\n- [ ] open",
		"| Name | Value |\n| :--- | ---: |\n| A | 10 |",
		"line  \nbreak\nsoft",
		"return value + 1234\n**bold**\nend  \nlast",
		"one\r\ntwo\r\nthree",
		"> one\n> two\n> three",
		"~~~go\nvar x = \"<&>\"\n~~~",
		"<div>raw HTML</div>\n\n~~~go\nvar x = \"<&>\"\n~~~",
		"`a\nb`\n\n```unknown\nraw <code>\n```",
		"$x^2$\n\n$$\n\\frac{1}{2}\n$$",
		"<table><tr><td>raw</td></tr></table>\n\n**after**",
		"# Before\n\n<div>\n\n**inside**\n\n</div>\n\n[after][ref]\n\n[ref]: /page",
	} {
		want, err := parse.Parse(markdownToHTML(source))
		if err != nil {
			t.Fatal(err)
		}
		got := markdownToDocument(source)
		stripMarkdownHTMLFormatting(want, false)
		stripMarkdownHTMLFormatting(got, false)
		if got.String() != want.String() {
			t.Errorf("DOM mismatch for %q\ngot:\n%s\nwant:\n%s", source, got, want)
		}
	}
}

func stripMarkdownHTMLFormatting(node *uinode.Node, preserve bool) {
	preserve = preserve || node.Type == uinode.ElementNode && (node.Data == "pre" || node.Data == "code")
	children := node.Children[:0]
	for _, child := range node.Children {
		if !preserve && child.Type == uinode.TextNode && strings.Contains(child.Data, "\n") && strings.TrimSpace(child.Data) == "" {
			continue
		}
		stripMarkdownHTMLFormatting(child, preserve)
		children = append(children, child)
	}
	node.Children = children
}

func TestMarkdownCodeBlockKeepsIndentedLinesTogether(t *testing.T) {
	world := newUIWorld(t)
	owner := SpawnMarkdown(world, MarkdownOptions{
		Width: 904,
		Value: "```go\nentity := ui.SpawnMarkdown(world, ui.MarkdownOptions{\n    Width: 720,\n    Value: \"# Hello, HTML\",\n}\n```",
	})
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}

	type fragment struct {
		value string
		x, y  float32
	}
	fragments := make([]fragment, 0, 16)
	for _, access := range world.Query3[scene.Parent, scene.Text2D, scene.UITransform]().All {
		parent := access.A.Mut()
		text := access.B.Mut()
		transform := access.C.Mut()

		if parent.Entity == owner {
			fragments = append(fragments, fragment{
				value: text.Value.String(),
				x:     transform.Translation.X.Value,
				y:     transform.Translation.Y.Value,
			})
		}
	}
	slices.SortFunc(fragments, func(left, right fragment) int {
		if left.y < right.y {
			return -1
		}
		if left.y > right.y {
			return 1
		}
		if left.x < right.x {
			return -1
		}
		if left.x > right.x {
			return 1
		}
		return 0
	})
	if len(fragments) == 0 {
		t.Fatal("code block produced no text fragments")
	}
	lineYs := make([]float32, 0, 4)
	lines := make([]string, 0, 4)
	for _, current := range fragments {
		if len(lineYs) == 0 || math.Abs(float64(current.y-lineYs[len(lineYs)-1])) > 0.01 {
			lineYs = append(lineYs, current.y)
			lines = append(lines, current.value)
			continue
		}
		lines[len(lines)-1] += current.value
	}
	wantLines := []string{
		"entity := ui.SpawnMarkdown(world, ui.MarkdownOptions{",
		"    Width: 720,",
		"    Value: \"# Hello, HTML\",",
		"}",
	}
	if !slices.Equal(lines, wantLines) {
		t.Fatalf("code block lines = %#v, want %#v", lines, wantLines)
	}
}

func TestMarkdownCodeBlockRendersUnhighlightedText(t *testing.T) {
	world := newUIWorld(t)
	value := "```unknown-language\n    raw <code>\n```"
	owner := SpawnMarkdown(world, MarkdownOptions{Width: 320, Value: value})

	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	var rendered strings.Builder
	for entity, access := range world.Query[scene.Text2D]().All {
		text := access.Get()

		parent, parentOK := world.Get[scene.Parent](entity)
		if parentOK && parent.Entity == owner {
			rendered.WriteString(text.Value.String())
		}
	}
	if !strings.Contains(rendered.String(), "    ") || !strings.Contains(rendered.String(), "raw") || !strings.Contains(rendered.String(), "<code>") {
		t.Fatalf("unhighlighted code text was not rendered: %q", rendered.String())
	}
}

func TestMarkdownSyncConvertsDirectComponentChangesBeforeHTML(t *testing.T) {
	world := ecs.NewWorld()
	engineui.RegisterRuntimeFeature[engineui.HTMLRenderer](world)
	engineui.RegisterRuntimeExtension(world, engineui.RuntimeExtension{Sync: syncMarkdown})
	theme := engineui.DefaultTheme()
	theme.Font = notosanssc.NotoSansSCRegular
	entity := SpawnMarkdown(world, MarkdownOptions{Width: 240, Value: "before", Theme: theme})
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	value := world.GetMut[Markdown](entity)
	value.Value = "# After"
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	html, ok := world.Get[htmlui.Surface](entity)
	if !ok || markdownDOMFirst(html.Document, "h1", "") == nil {
		t.Fatalf("direct Markdown update produced %#v", html)
	}
	found := false
	for _, access := range world.Query[scene.Text2D]().All {
		text := access.Get()

		found = found || text.Value.String() == "After"
		if !(!found) {
			break
		}
	}
	if !found {
		t.Fatal("updated Markdown HTML was not laid out in the same sync pass")
	}
}

func TestMarkdownStyleBecomesHTMLCSS(t *testing.T) {
	world := newUIWorld(t)
	style := DefaultMarkdownStyle(engineui.DefaultTheme())
	style.Font = notosanssc.NotoSansSCRegular
	style.Heading = graphics.ColorFromRGB(12, 34, 56)
	style.CodeBackground = graphics.ColorFromRGB(65, 43, 21)
	entity := SpawnMarkdown(world, MarkdownOptions{Width: 200, Value: "# Styled", Style: &style})
	html, _ := world.Get[htmlui.Surface](entity)
	if html.Font != style.Font || !strings.Contains(html.CSS, style.Heading.String()) || !strings.Contains(html.CSS, style.CodeBackground.String()) {
		t.Fatalf("Markdown style was not forwarded to HTML: %#v", html)
	}
}

func TestMarkdownRendersBoldAndDeletedTextStyles(t *testing.T) {
	world := newUIWorld(t)
	style := DefaultMarkdownStyle(engineui.DefaultTheme())
	style.Font = notosanssc.NotoSansSCRegular
	style.BoldFont = notosanssc.NotoSansSCBold
	owner := SpawnMarkdown(world, MarkdownOptions{Width: 240, Value: "**bold** and ~~deleted~~", Style: &style})
	html, _ := world.Get[htmlui.Surface](owner)
	if html.BoldFont != style.BoldFont || !strings.Contains(html.CSS, "text-decoration-line:line-through") {
		t.Fatalf("Markdown emphasis styles were not forwarded to HTML: %#v", html)
	}
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}

	boldFound, lineFound := false, false
	for _, child := range markdownHTMLChildren(world, owner) {
		if text := world.GetRef[scene.Text2D](child); text != nil {
			switch text.Value.String() {
			case "bold":
				boldFound = text.Font == style.BoldFont
			case "deleted":
				if paint := world.GetRef[scene.UIPaint2D](child); paint != nil {
					for _, fragment := range paint.Fragments() {
						lineFound = lineFound || fragment.Shape.Fill == style.Strike && fragment.Width > fragment.Height && fragment.Height > 0
					}
				}
			}
		}
	}
	if !boldFound || !lineFound {
		t.Fatalf("Markdown visuals = bold:%v line-through:%v", boldFound, lineFound)
	}
}

func TestMarkdownBlockquoteStyleUsesSurfaceBackground(t *testing.T) {
	world := newUIWorld(t)
	style := DefaultMarkdownStyle(engineui.DefaultTheme())
	style.Font = notosanssc.NotoSansSCRegular
	style.QuoteBackground = graphics.ColorFromRGB(12, 34, 56)
	entity := SpawnMarkdown(world, MarkdownOptions{Width: 240, Value: "> quote", Style: &style})
	html, _ := world.Get[htmlui.Surface](entity)
	if !strings.Contains(html.CSS, "blockquote{") || !strings.Contains(html.CSS, style.QuoteBackground.String()) {
		t.Fatalf("blockquote background was not forwarded to HTML CSS: %s", html.CSS)
	}
}

func TestMarkdownListsReceiveVisibleHTMLMarkers(t *testing.T) {
	html := markdownToHTML("3. three\n4. four\n\n- bullet")
	for _, marker := range []string{"3. ", "4. ", "&bull; "} {
		if !strings.Contains(html, marker) {
			t.Fatalf("converted list does not contain marker %q: %s", marker, html)
		}
	}
}

func TestMarkdownDisplayMathDoesNotRenderSourceTwice(t *testing.T) {
	value := `before

$$
\begin{aligned}
a &= b \\
c &= d
\end{aligned}
$$

after`
	html := markdownToHTML(value)
	if strings.Count(html, `class="math display"`) != 1 {
		t.Fatalf("display math rendered %d times: %s", strings.Count(html, `class="math display"`), html)
	}
	if strings.Contains(html, `\begin{aligned}`) || strings.Contains(html, `\end{aligned}`) {
		t.Fatalf("display math source leaked into HTML: %s", html)
	}
	if !strings.Contains(html, "<p>after</p>") {
		t.Fatalf("content after display math was not rendered: %s", html)
	}
}

func TestMarkdownDisplayMathKeepsAlignedGlyphsSeparated(t *testing.T) {
	world := newUIWorld(t)
	value := `$$
\begin{aligned}
f(x) &= x^2 + 2x + 1 \\
f'(x) &= 2x + 2 \\
\int_0^1 x^2\,dx &= \frac{1}{3}
\end{aligned}
$$`
	owner := SpawnMarkdown(world, MarkdownOptions{Width: 904, Value: value})
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}

	type placement struct {
		value string
		x, y  float32
		width float32
	}
	placements := make([]placement, 0, 16)
	for entity, access := range world.Query2[scene.Parent, scene.Text2D]().All {
		parent := access.A.Get()
		text := access.B.Get()

		if parent.Entity != owner {
			continue
		}
		transform, transformOK := world.Get[scene.UITransform](entity)
		size, sizeOK := world.Get[scene.Size2D](entity)
		if transformOK && sizeOK {
			placements = append(placements, placement{
				value: text.Value.String(),
				x:     transform.Translation.X.Value,
				y:     transform.Translation.Y.Value,
				width: size.Width,
			})
		}
	}

	equals := make([]placement, 0, 3)
	for _, current := range placements {
		if current.value == "=" {
			equals = append(equals, current)
		}
	}
	if len(equals) != 3 {
		t.Fatalf("display math equals placements = %#v", equals)
	}
	for _, current := range equals[1:] {
		if math.Abs(float64(current.x-equals[0].x)) > 0.01 {
			t.Fatalf("aligned equals columns drifted: %#v", equals)
		}
	}

	for _, left := range placements {
		for _, right := range placements {
			if math.Abs(float64(left.y-right.y)) > 0.01 || left.x >= right.x {
				continue
			}
			if left.x+left.width > right.x+0.01 {
				t.Fatalf("display math text overlaps: left=%#v right=%#v placements=%#v", left, right, placements)
			}
		}
	}
}

func TestMarkdownRadicandMovesInsideRootWithoutMovingRadical(t *testing.T) {
	world := newUIWorld(t)
	owner := SpawnMarkdown(world, MarkdownOptions{Width: 240, Value: `$\sqrt{x^2+y^2}\leq 3$`})
	html, _ := world.Get[htmlui.Surface](owner)
	if markdownDOMFirst(html.Document, "span", "math-radicand-body") == nil || !strings.Contains(html.CSS, `.math-radicand-body{position:relative;left:-0.32em}`) {
		t.Fatalf("radicand inner offset is missing: css=%s", html.CSS)
	}
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}

	type placement struct {
		x, width float32
	}
	positions := make(map[string]placement, 3)
	for entity, access := range world.Query2[scene.Parent, scene.Text2D]().All {
		parent := access.A.Get()
		text := access.B.Get()

		if parent.Entity != owner || (text.Value.String() != "√" && text.Value.String() != "x" && text.Value.String() != "≤") {
			continue
		}
		transform, transformOK := world.Get[scene.UITransform](entity)
		size, sizeOK := world.Get[scene.Size2D](entity)
		if transformOK && sizeOK {
			positions[text.Value.String()] = placement{x: transform.Translation.X.Value, width: size.Width}
		}
	}
	root, rootOK := positions["√"]
	radical, radicalOK := positions["x"]
	operator, operatorOK := positions["≤"]
	if !rootOK || !radicalOK || !operatorOK {
		t.Fatalf("radical placements = %#v", positions)
	}
	if radical.x >= root.x+root.width {
		t.Fatalf("radicand still starts after the root advance: root=%#v radicand=%#v", root, radical)
	}
	if radical.x <= root.x || radical.x+radical.width > operator.x+0.01 {
		t.Fatalf("radicand offset escaped the radical: root=%#v radicand=%#v operator=%#v", root, radical, operator)
	}
}

func TestMarkdownFractionRendersHorizontalBar(t *testing.T) {
	world := newUIWorld(t)
	owner := SpawnMarkdown(world, MarkdownOptions{Width: 240, Value: `$\frac{1}{3}$`})
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}

	shapeCount, barCount := 0, 0
	for _, child := range markdownHTMLChildren(world, owner) {
		if paint := world.GetRef[scene.UIPaint2D](child); paint != nil {
			for _, fragment := range paint.Fragments() {
				if fragment.Shape.Kind == 0 {
					continue
				}
				shapeCount++
				if fragment.Shape.Fill.A > 0 && fragment.Shape.Border.A == 0 &&
					fragment.Height > 0 && fragment.Height <= 1.01 && fragment.Width > fragment.Height {
					barCount++
				}
			}
		}
		if sprite := world.GetRef[scene.Sprite2D](child); sprite != nil && sprite.Shape.Kind != 0 {
			shapeCount++
		}
	}
	if shapeCount != 1 || barCount != 1 {
		t.Fatalf("fraction shapes = %d, horizontal bars = %d; want one bar-only shape", shapeCount, barCount)
	}
}

func TestMarkdownVisibilityAndOrphanCleanupUseHTMLChildren(t *testing.T) {
	world := newUIWorld(t)
	entity := SpawnMarkdown(world, MarkdownOptions{Width: 200, Value: "**visible**"})
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	children := markdownHTMLChildren(world, entity)
	SetMarkdownVisible(world, entity, false)
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	for _, child := range children {
		visibility, ok := world.Get[scene.Visibility](child)
		if !ok || visibility.Visible {
			t.Fatalf("Markdown HTML child %d remained visible", child)
		}
	}

	world.Despawn(entity)
	if err := engineui.Sync(world); err != nil {
		t.Fatal(err)
	}
	for _, child := range children {
		if world.IsAlive(child) {
			t.Fatalf("orphan Markdown HTML child %d is still alive", child)
		}
	}
}

func TestMarkdownSyncDoesNotAllocateAfterWarmup(t *testing.T) {
	world := newUIWorld(t)
	engineui.RegisterRuntimeExtension(world, engineui.RuntimeExtension{Sync: syncMarkdown})
	SpawnMarkdown(world, MarkdownOptions{Width: 240, Value: "**stable** markdown"})
	syncSystem := engineui.SyncSystem("markdown_sync")
	if err := syncSystem.Run(world); err != nil {
		t.Fatal(err)
	}
	if allocations := testing.AllocsPerRun(100, func() {
		if err := syncSystem.Run(world); err != nil {
			panic(err)
		}
	}); allocations != 0 {
		t.Fatalf("stable Markdown sync allocated %.0f objects, want 0", allocations)
	}
}

func markdownDOMFirst(root *uinode.Node, tag, class string) *uinode.Node {
	if root == nil {
		return nil
	}
	if root.Data == tag && (class == "" || strings.Contains(root.AttrValue("class"), class)) {
		return root
	}
	for _, child := range root.Children {
		if found := markdownDOMFirst(child, tag, class); found != nil {
			return found
		}
	}
	return nil
}

func markdownDOMCount(root *uinode.Node, tag string) int {
	if root == nil {
		return 0
	}
	count := 0
	if root.Data == tag {
		count++
	}
	for _, child := range root.Children {
		count += markdownDOMCount(child, tag)
	}
	return count
}

func markdownDOMText(root *uinode.Node, tag, text string) *uinode.Node {
	if root == nil {
		return nil
	}
	if root.Data == tag && len(root.Children) == 1 && root.Children[0].Data == text {
		return root
	}
	for _, child := range root.Children {
		if found := markdownDOMText(child, tag, text); found != nil {
			return found
		}
	}
	return nil
}

func markdownHTMLChildren(world *ecs.World, owner ecs.Entity) []ecs.Entity {
	children := make([]ecs.Entity, 0)
	for entity, access := range world.Query[scene.Parent]().All {
		parent := access.Get()

		if parent.Entity == owner {
			children = append(children, entity)
		}
	}
	slices.Sort(children)
	return children
}

func TestMarkdownMergedTextRuns(t *testing.T) {
	lines := strings.Repeat("one\n", 256)
	source := lines + "**bold**\ntwo\nthree\n\n" + strings.Repeat("    code\n", 256)
	root := markdownToDocument(source)
	if len(root.Children) != 2 {
		t.Fatal("expected a paragraph and indented code")
	}
	paragraph := root.Children[0]
	if len(paragraph.Children) != 3 || paragraph.Children[0].Data != lines || paragraph.Children[1].TextContent() != "bold" || paragraph.Children[2].Data != "\ntwo\nthree" {
		t.Fatalf("unexpected text around emphasis: %s", paragraph)
	}
	if got := root.Children[1].TextContent(); got != strings.Repeat("code\n", 256) {
		t.Fatalf("indented code = %q", got)
	}
	math := parseMarkdownMath([]byte(`a + b\frac{1}{2}c + d\alpha`))
	if len(math.children) != 3 || math.children[0].value != "a + b" || math.children[1].kind != mathFraction || math.children[2].value != "c + dα" {
		t.Fatalf("math text crossed fraction: %+v", math.children)
	}
}

func TestMarkdownPlainMathMatchesSequence(t *testing.T) {
	for _, source := range []string{
		"", "   ", "x", " x + y ", "α + 界", "a  b", "x\ty", "a\u00a0b",
		"a + b^2", "x _{i}", "{a + b}", "\\frac{1}{2}", "a % comment\nb", "a + \\alpha",
	} {
		parser := mathParser{value: strings.TrimSpace(source)}
		if got, want := parseMathString(source), parser.sequence(0); !reflect.DeepEqual(got, want) {
			t.Fatalf("math %q = %+v, want %+v", source, got, want)
		}
	}
}

func BenchmarkMarkdownTextRuns(b *testing.B) {
	paragraph := strings.Repeat("return value + 1234\n", 1024)
	equation := []byte(strings.Repeat("x + ", 1024))
	b.Run("paragraph", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			markdownToDocument(paragraph)
		}
	})
	b.Run("math", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			parseMarkdownMath(equation)
		}
	})
}

func BenchmarkMarkdownStylesheet(b *testing.B) {
	style := DefaultMarkdownStyle(engineui.DefaultTheme())
	runtime := markdownRuntimeFor()
	b.ReportAllocs()
	for b.Loop() {
		markdownStylesheet(style, runtime)
	}
}

func TestMarkdownNestedOrderedMarkers(t *testing.T) {
	const source = "3. outer\n\n   7. inner\n   1. next\n1. last"
	for _, raw := range []string{source, source + "\n\n<div>raw</div>"} {
		root := markdownToDocument(raw)
		if len(root.Children) == 0 {
			t.Fatal("missing list")
		}
		var markers []string
		var visit func(*uinode.Node)
		visit = func(node *uinode.Node) {
			if node.AttrValue("class") == "markdown-list-marker" {
				markers = append(markers, node.TextContent())
			}
			for _, child := range node.Children {
				visit(child)
			}
		}
		visit(root)
		if !slices.Equal(markers, []string{"3. ", "7. ", "8. ", "4. "}) {
			t.Fatalf("unexpected markers for %q: %q", raw, markers)
		}
	}
}

func TestMarkdownMatrixCells(t *testing.T) {
	root := parseMarkdownMath([]byte("\\begin{matrix}abc & \\sqrt[3]{x} \\\\ & 界 \\end{matrix}"))
	if len(root.children) != 1 || root.children[0].kind != mathMatrix {
		t.Fatal("missing matrix")
	}
	rows := root.children[0].rows
	if len(rows) != 2 || len(rows[0]) != 2 || len(rows[1]) != 2 ||
		rows[0][0].value != "abc" || rows[1][1].value != "界" || len(rows[1][0].children) != 0 {
		t.Fatalf("unexpected cells: %+v", rows)
	}
	rootCell := rows[0][1].children[0]
	if rootCell.kind != mathRadical || rootCell.children[1].value != "3" {
		t.Fatalf("unexpected radical: %+v", rootCell)
	}
}

func BenchmarkMarkdownMatrix(b *testing.B) {
	source := []byte("\\begin{matrix}" + strings.Repeat("abc & abc & abc \\\\ ", 100) + "\\end{matrix}")
	for b.Loop() {
		parseMarkdownMath(source)
	}
}

func BenchmarkMarkdownOrderedList(b *testing.B) {
	source := strings.Repeat("1. item\n", 4000)
	for b.Loop() {
		markdownToDocument(source)
	}
}

func TestMarkdownStylesheetReusesOnlyMatchingTheme(t *testing.T) {
	runtime := markdownRuntimeFor()
	style := DefaultMarkdownStyle(engineui.DefaultTheme())
	sheet := markdownStylesheet(style, runtime)
	if allocs := testing.AllocsPerRun(20, func() {
		if markdownStylesheet(style, runtime) != sheet {
			t.Fatal("unchanged theme produced a different stylesheet")
		}
	}); allocs != 0 {
		t.Fatalf("warm stylesheet allocated %g times", allocs)
	}
	style.Heading = graphics.ColorFromRGB(17, 31, 41)
	if css := markdownStylesheet(style, runtime); css == sheet || !strings.Contains(css, style.Heading.String()) {
		t.Fatal("a theme change did not update the stylesheet")
	}
}

func TestMarkdownListEditsStayLocal(t *testing.T) {
	list := markdownToDocument("1. first\n2. second").Children[0]
	first, second := list.Children[0], list.Children[1]
	marker := first.Children[0]
	marker.SetAttr("class", "changed")
	marker.AppendChild(uinode.NewText("extra"))
	first.AppendChild(uinode.NewElement("br"))
	if next := second.Children[0]; next.AttrValue("class") != "markdown-list-marker" || next.TextContent() != "2. " || second.TextContent() != "2. second" {
		t.Fatal("editing the first list item changed its sibling")
	}
}
