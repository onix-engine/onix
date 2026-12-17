package style

import (
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/html/element"
	"github.com/onix-engine/onix/internal/errutil"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/internal/smallsort"
	uinode "github.com/onix-engine/onix/scene/node"
)

// Both the stylesheet and inline cache keep immutable declaration slices.
// Scratch borrows their entries until the next reset.
type cascadedValue struct {
	*preparedDeclaration
	specificity css.Specificity
	sourceOrder int
}

type cascadeScratch struct {
	changes    *[]NodeChange
	matcher    *css.MatchContext
	compiled   *compiledStylesheet
	persistent *styleIndex
	previous   Map
	styles     styleIndex
	motion     motionStyle
	values     cascadedValues
	visited    int
}

var cascadeScratchPool = sync.Pool{New: func() any {
	return &cascadeScratch{
		matcher: css.NewMatchContext(),
	}
}}

func acquireCascadeScratch() *cascadeScratch {
	scratch := cascadeScratchPool.Get().(*cascadeScratch)
	scratch.visited = 0
	scratch.persistent = nil
	scratch.values.reset()
	return scratch
}

func releaseCascadeScratch(scratch *cascadeScratch) {
	scratch.values.reset()
	scratch.matcher.Reset()
	scratch.compiled = nil
	scratch.changes = nil
	scratch.persistent = nil
	scratch.previous = nil
	scratch.styles.reset()
	scratch.motion = motionStyle{}
	cascadeScratchPool.Put(scratch)
}

type filterDefinitions map[string][]Filter

type parseContext struct {
	Viewport       Viewport
	FontSize       float64
	ParentFontSize float64
	RootFontSize   float64
}

type ContainerMetrics struct {
	Width  float64
	Height float64
}

type QueryEnvironment struct {
	ContainerMetrics map[*uinode.Node]ContainerMetrics
	Styles           Map
	Viewport         Viewport
}

func Compute(root *uinode.Node, stylesheet *css.Stylesheet) (Map, error) {
	return ComputeFresh(root, stylesheet, Viewport{}, nil, nil)
}

// ComputeFresh computes an independent style map without a document cache.
func ComputeFresh(root *uinode.Node, stylesheet *css.Stylesheet, viewport Viewport, input *css.State, metrics map[*uinode.Node]ContainerMetrics) (Map, error) {
	nodeCount, definitions, err := collectFilterDefinitionsAndCount(root)
	if err != nil {
		return nil, err
	}
	styles := make(Map, nodeCount)
	queryEnv := &QueryEnvironment{Viewport: viewport, Styles: styles, ContainerMetrics: metrics}
	scratch := acquireCascadeScratch()
	scratch.compiled = compiledMatcher(stylesheet)
	defer releaseCascadeScratch(scratch)

	if err := computeStyleSubtree(root, nil, false, 16, stylesheet, input, queryEnv, styles, definitions, scratch, nil); err != nil {
		return nil, err
	}

	return styles, nil
}

// Compute replaces the complete node map while retaining its storage
// and a bounded index of immutable styles. Equal values can be shared even
// after DOM nodes are replaced. The caller must invalidate filter definitions
// when their content changes, as for partial recomputation.
func (cache *MutationCache) Compute(root *uinode.Node, stylesheet *css.Stylesheet, viewport Viewport, input *css.State, styles Map) (Map, error) {
	definitions, err := cache.filterDefinitions(root)
	if err != nil {
		return nil, err
	}
	if len(styles) > 0 {
		if cache.previous == nil {
			cache.previous = make(Map, len(styles))
		}
		// Keep per-node values across cache eviction without retaining detached
		// nodes after this pass. Full recomputation still reuses the caller's map.
		maps.Copy(cache.previous, styles)
		cache.previous = cache.previousRetention.Trim(cache.previous, 64)
		defer clear(cache.previous)
	}
	if styles == nil {
		styles = make(Map)
	} else {
		clear(styles) // Removed nodes must not retain detached DOM subtrees.
	}
	queries := QueryEnvironment{Viewport: viewport, Styles: styles, ContainerMetrics: cache.ContainerMetrics}
	scratch := cache.acquireScratch(stylesheet, nil)
	scratch.previous = cache.previous
	defer releaseCascadeScratch(scratch)
	if err := computeStyleSubtree(root, nil, false, 16, stylesheet, input, &queries, styles, definitions, scratch, nil); err != nil {
		return nil, err
	}
	return styles, nil
}

func computeStyleSubtree(node *uinode.Node, parent *ComputedStyle, hasParent bool, rootFontSize float64, stylesheet *css.Stylesheet, input *css.State, queries *QueryEnvironment, styles Map, definitions filterDefinitions, scratch *cascadeScratch, impact *ChangeImpact) error {
	scratch.visited++
	previous := styles[node]
	if previous == nil {
		previous = scratch.previous[node]
	}
	// Resolve into a stack local, then keep whichever stored instance already
	// carries these values, so nodes with an identical style share one block.
	computed := baseStyle(node)
	if err := resolveComputedStyle(node, &computed, parent, hasParent, rootFontSize, stylesheet, input, queries, definitions, scratch); err != nil {
		return err
	}
	if previous == nil {
		if impact != nil {
			*impact = ChangeRebuild
		}
		if scratch.changes != nil {
			*scratch.changes = append(*scratch.changes, NodeChange{Node: node, Impact: ChangeRebuild, Tree: true})
		}
	} else if impact != nil {
		change := computedStyleChangeForNode(node, previous, &computed)
		if change > *impact {
			*impact = change
		}
		if change != ChangeNone && scratch.changes != nil {
			boxTreeChanged := previous.Display != computed.Display || previous.Position != computed.Position
			orderChanged := previous.Order != computed.Order
			*scratch.changes = append(*scratch.changes, NodeChange{Node: node, Impact: change, Tree: boxTreeChanged || orderChanged, Reorder: orderChanged && !boxTreeChanged})
		}
	}
	stored := scratch.internIndex().commit(&computed, previous)
	styles[node] = stored
	return computeStyleChildren(node, stored, rootFontSize, stylesheet, input, queries, styles, definitions, scratch, impact)
}

func (scratch *cascadeScratch) internIndex() *styleIndex {
	if scratch.persistent != nil {
		return scratch.persistent
	}
	return &scratch.styles
}

func computeStyleChildren(node *uinode.Node, computed *ComputedStyle, rootFontSize float64, stylesheet *css.Stylesheet, input *css.State, queries *QueryEnvironment, styles Map, definitions filterDefinitions, scratch *cascadeScratch, impact *ChangeImpact) error {
	childRootFontSize := rootFontSize
	if node != nil && node.Type == uinode.ElementNode && node.Parent != nil && node.Parent.Type == uinode.DocumentNode && computed.FontSize.Kind == ValueLengthPx {
		childRootFontSize = computed.FontSize.LengthPx
	}
	var textStyle *ComputedStyle
	var textChange ChangeImpact
	for _, child := range node.Children {
		if child.Type == uinode.TextNode {
			// Text nodes never match rules and carry no form defaults, so the
			// computed style is a pure function of the parent style: every text
			// child of one parent shares the same computed value.
			if textStyle == nil {
				if err := computeStyleSubtree(child, computed, true, childRootFontSize, stylesheet, input, queries, styles, definitions, scratch, impact); err != nil {
					return err
				}
				if scratch.changes != nil && len(*scratch.changes) > 0 {
					last := (*scratch.changes)[len(*scratch.changes)-1]
					if last.Node == child {
						textChange = last.Impact
					}
				}
				textStyle = styles[child]
				continue
			}
			styles[child] = textStyle
			if textChange != ChangeNone && scratch.changes != nil {
				*scratch.changes = append(*scratch.changes, NodeChange{Node: child, Impact: textChange})
			}
			continue
		}
		if err := computeStyleSubtree(child, computed, true, childRootFontSize, stylesheet, input, queries, styles, definitions, scratch, impact); err != nil {
			return err
		}
	}
	return nil
}

func resolveComputedStyle(node *uinode.Node, computed *ComputedStyle, parent *ComputedStyle, hasParent bool, rootFontSize float64, stylesheet *css.Stylesheet, input *css.State, queries *QueryEnvironment, definitions filterDefinitions, scratch *cascadeScratch) error {
	if htmlfeatures.Motion {
		scratch.motion = motionStyle{}
		computed.motion = &scratch.motion
	}
	specified := collectSpecifiedValuesInto(node, stylesheet, input, queries, scratch)

	if hasParent {
		inherit(parent, computed, specified)
	}
	// The HTML user-agent defaults for list containers establish their own
	// marker type before inherited author values are applied to descendants.
	if node != nil && node.Type == uinode.ElementNode {
		switch node.Data {
		case "i", "em", "cite", "dfn", "var", "address":
			if specified.get(propertyFontStyle) == nil && specified.get(propertyFont) == nil {
				computed.FontStyle = FontItalic
			}
		case "ol":
			if specified.get(propertyListStyleType) == nil {
				computed.ListStyleType = Keyword("decimal")
			}
		case "ul", "menu":
			if specified.get(propertyListStyleType) == nil {
				computed.ListStyleType = Keyword("disc")
			}
		case "table":
			if specified.get(propertyBorderSpacing) == nil {
				computed.BorderSpacingX, computed.BorderSpacingY = 2, 2
			}
		}
	}
	disabled := applyFormControlDefaults(node, computed)
	parentFontSize := computed.FontSize.LengthPx
	if hasParent && parent.FontSize.Kind == ValueLengthPx {
		parentFontSize = parent.FontSize.LengthPx
	}
	ctx := parseContext{
		Viewport:       viewportFromQueries(queries),
		FontSize:       computed.FontSize.LengthPx,
		ParentFontSize: parentFontSize,
		RootFontSize:   rootFontSize,
	}
	if err := applySpecifiedValues(node, computed, parent, specified, definitions, ctx); err != nil {
		return err
	}
	resolvePaintColors(computed, parent, hasParent, disabled, specified)
	if htmlfeatures.Motion {
		computed.motion = scratch.internIndex().resolveMotion(computed.motion)
		// A matching zero-duration declaration may replace the configuration of
		// a still-running transition. Keep paint topology until the property stops matching.
		computed.AnimatedOpacity = computed.TransitionFor(1).Enabled
		for i := range AnimatedColorCount {
			transition := computed.TransitionFor(i + 2)
			if transition.Enabled {
				computed.AnimatedPaint |= AnimatedColor << i
			}
		}
		for _, animation := range computed.Animations() {
			if animation.Name == "" || stylesheet == nil {
				continue
			}
			properties := scratch.compiled.keyframes[animation.Name].properties &^ computed.AnimationImportant
			computed.AnimatedOpacity = computed.AnimatedOpacity || properties&AnimatedOpacity != 0
			computed.AnimatedPaint |= properties & AnimatedColors
		}
		if hasParent && computed.ColorInherited {
			computed.AnimatedPaint |= parent.AnimatedPaint & AnimatedColor
		}
		if computed.AnimatedPaint&AnimatedColor != 0 {
			for i, value := range paintColorFields(computed) {
				if value.Keyword == "currentcolor" {
					computed.AnimatedPaint |= AnimatedColor << i
				}
			}
		}
	}
	// Chromium's UA sheet declares [hidden]{display:none !important}, so author
	// rules such as "#content button{display:flex}" must not re-show the box.
	applyHiddenAttributeDefault(node, computed)
	computed.TextOpaqueBackdrop = computed.Visibility == Keyword("visible") && computed.BackgroundColor.Color.A == 255
	computed.TextInOpacityGroup = computed.Opacity.Number < 1 || computed.AnimatedOpacity || computed.AnimatedPaint&AnimatedBackgroundColor != 0 || len(computed.Filters) != 0
	if hasParent {
		computed.TextOpaqueBackdrop = computed.TextOpaqueBackdrop || parent.TextOpaqueBackdrop
		computed.TextInOpacityGroup = computed.TextInOpacityGroup || parent.TextInOpacityGroup
	}
	normalizeOverflow(computed)
	// CSS 2.2 §9.7: absolutely positioned inline boxes are blockified.
	// Resolve this before building boxes and collecting inline text/images,
	// so each element participates in exactly one formatting context.
	if computed.Position == Keyword("absolute") || computed.Float != Keyword("none") {
		switch computed.Display.Keyword {
		case "inline", "inline-block":
			computed.Display = Keyword("block")
		case "inline-flex":
			computed.Display = Keyword("flex")
		case "inline-grid":
			computed.Display = Keyword("grid")
		}
	}
	return nil
}

// CSS Overflow 3 computes a visible axis to auto when its opposite axis is
// clipped or scrollable. The same normalization applies to clip, which loses
// its special no-scroll behavior in that combination.
func normalizeOverflow(computed *ComputedStyle) {
	if computed == nil || computed.OverflowX.Kind != ValueKeyword || computed.OverflowY.Kind != ValueKeyword {
		return
	}
	x, y := computed.OverflowX.Keyword, computed.OverflowY.Keyword
	if x == "visible" && y != "visible" && y != "clip" {
		computed.OverflowX = Keyword("auto")
	}
	if y == "visible" && x != "visible" && x != "clip" {
		computed.OverflowY = Keyword("auto")
	}
	if x == "clip" && y != "visible" && y != "clip" {
		computed.OverflowX = Keyword("hidden")
	}
	if y == "clip" && x != "visible" && x != "clip" {
		computed.OverflowY = Keyword("hidden")
	}
}

func computedStyleChangeForNode(node *uinode.Node, previous, current *ComputedStyle) ChangeImpact {
	if previous.Display != current.Display || previous.TableLayout != current.TableLayout ||
		previous.BorderSpacingX != current.BorderSpacingX || previous.BorderSpacingY != current.BorderSpacingY || previous.VerticalAlign != current.VerticalAlign ||
		previous.BoxSizing != current.BoxSizing ||
		previous.Width != current.Width || previous.Height != current.Height ||
		previous.MinWidth != current.MinWidth || previous.MinHeight != current.MinHeight ||
		previous.MaxWidth != current.MaxWidth || previous.MaxHeight != current.MaxHeight ||
		previous.Margin != current.Margin || previous.Padding != current.Padding ||
		previous.BorderWidth != current.BorderWidth || previous.BorderStyle != current.BorderStyle ||
		previous.TextAlign != current.TextAlign ||
		previous.TextBoxTrim != current.TextBoxTrim || previous.TextBoxEdge != current.TextBoxEdge ||
		previous.TextIndent != current.TextIndent || previous.LetterSpacing != current.LetterSpacing || previous.TabSize != current.TabSize ||
		previous.FontSize != current.FontSize ||
		previous.LineHeight != current.LineHeight || previous.LineHeightNormal != current.LineHeightNormal || previous.FontFamily != current.FontFamily ||
		previous.FontStyle != current.FontStyle || previous.FontWeight != current.FontWeight || previous.WhiteSpace != current.WhiteSpace ||
		previous.ListStyleType != current.ListStyleType ||
		previous.WordBreak != current.WordBreak || previous.OverflowWrap != current.OverflowWrap ||
		previous.TextOverflow != current.TextOverflow ||
		previous.FlexDirection != current.FlexDirection || previous.FlexWrap != current.FlexWrap ||
		previous.GridTemplateColumns != current.GridTemplateColumns || previous.GridTemplateRows != current.GridTemplateRows ||
		previous.GridColumnStart != current.GridColumnStart || previous.GridColumnEnd != current.GridColumnEnd ||
		previous.GridRowStart != current.GridRowStart || previous.GridRowEnd != current.GridRowEnd ||
		previous.JustifyContent != current.JustifyContent || previous.AlignItems != current.AlignItems ||
		previous.JustifyItems != current.JustifyItems || previous.JustifySelf != current.JustifySelf ||
		previous.AlignSelf != current.AlignSelf || previous.AlignContent != current.AlignContent ||
		previous.FlexGrow != current.FlexGrow || previous.FlexShrink != current.FlexShrink ||
		previous.FlexBasis != current.FlexBasis || previous.Order != current.Order ||
		previous.RowGap != current.RowGap || previous.ColumnGap != current.ColumnGap ||
		previous.ContainerType != current.ContainerType || previous.ContainerName != current.ContainerName ||
		previous.Position != current.Position || previous.Float != current.Float || previous.Clear != current.Clear ||
		previous.OverflowX != current.OverflowX || previous.OverflowY != current.OverflowY ||
		previous.ScrollbarWidth != current.ScrollbarWidth ||
		previous.ScrollbarTrackColor != current.ScrollbarTrackColor ||
		previous.ScrollbarThumbColor != current.ScrollbarThumbColor ||
		previous.ScrollbarThumbHoverColor != current.ScrollbarThumbHoverColor ||
		previous.Top != current.Top || previous.Right != current.Right ||
		previous.Bottom != current.Bottom || previous.Left != current.Left ||
		previous.Appearance != current.Appearance {
		return ChangeRebuild
	}
	if previous.Visibility != current.Visibility || previous.TextDecorationLine != current.TextDecorationLine || previous.ZIndex != current.ZIndex || previous.Opacity != current.Opacity || previous.AnimatedOpacity != current.AnimatedOpacity || previous.AnimatedPaint != current.AnimatedPaint ||
		((previous.TextInOpacityGroup || current.TextInOpacityGroup) && (previous.Color != current.Color || previous.BackgroundColor != current.BackgroundColor || previous.BorderRadius != current.BorderRadius || previous.BorderColor != current.BorderColor)) ||
		(previous.BorderColor != current.BorderColor && (!uniformBorderColor(previous.BorderColor) || !uniformBorderColor(current.BorderColor))) ||
		(previous.TextDecorationLine == Keyword("line-through") && transparentColor(previous.Color) != transparentColor(current.Color)) ||
		(!element.IsWidgetControl(node) && previous.BorderColor != current.BorderColor && (transparentColor(previous.BorderColor.Top) != transparentColor(current.BorderColor.Top) || transparentColor(previous.BorderColor.Right) != transparentColor(current.BorderColor.Right) || transparentColor(previous.BorderColor.Bottom) != transparentColor(current.BorderColor.Bottom) || transparentColor(previous.BorderColor.Left) != transparentColor(current.BorderColor.Left))) ||
		previous.ObjectFit != current.ObjectFit || previous.ObjectPosX != current.ObjectPosX ||
		previous.ObjectPosY != current.ObjectPosY || previous.ObjectPosXOrigin != current.ObjectPosXOrigin ||
		previous.ObjectPosYOrigin != current.ObjectPosYOrigin ||
		backgroundLayersRequireRebuild(previous, current) ||
		(paintedBackground(previous) != paintedBackground(current) && !element.IsWidgetControl(node)) ||
		!slices.Equal(previous.BoxShadow, current.BoxShadow) || !slices.Equal(previous.Filters, current.Filters) {
		return ChangeVisual
	}
	if previous.TextOpaqueBackdrop != current.TextOpaqueBackdrop || previous.TextInOpacityGroup != current.TextInOpacityGroup ||
		previous.TransformRotation != current.TransformRotation ||
		previous.TransformTranslateX != current.TransformTranslateX ||
		previous.TransformTranslateY != current.TransformTranslateY ||
		previous.TransformScaleX != current.TransformScaleX || previous.TransformScaleY != current.TransformScaleY ||
		previous.TransformSkewX != current.TransformSkewX || previous.TransformTranslateCrossX != current.TransformTranslateCrossX || previous.TransformTranslateCrossY != current.TransformTranslateCrossY ||
		previous.TransformOriginX != current.TransformOriginX || previous.TransformOriginY != current.TransformOriginY ||
		!motionEqual(previous.motion, current.motion) || previous.AnimationImportant != current.AnimationImportant ||
		previous.BackgroundColor != current.BackgroundColor ||
		previous.BorderRadius != current.BorderRadius ||
		// A uniform border is part of the existing rounded-rectangle surface;
		// changing only its color can be applied without rebuilding layout.
		(previous.BorderColor != current.BorderColor && uniformBorderColor(previous.BorderColor) && uniformBorderColor(current.BorderColor)) ||
		previous.ColorInherited != current.ColorInherited || previous.Color != current.Color || previous.PlaceholderColor != current.PlaceholderColor ||
		previous.PointerEvents != current.PointerEvents || previous.Cursor != current.Cursor {
		return ChangePaint
	}
	return ChangeNone
}

func transparentColor(value Value) bool { return value.Kind != ValueColor || value.Color.A == 0 }

func uniformBorderColor(value Edges) bool {
	return value.Top == value.Right && value.Top == value.Bottom && value.Top == value.Left
}

func paintedBackground(value *ComputedStyle) bool {
	return value.BackgroundColor.Kind == ValueColor && value.BackgroundColor.Color.A != 0
}

func backgroundLayersRequireRebuild(previous, current *ComputedStyle) bool {
	if previous.Background.Image == "" && current.Background.Image == "" {
		return false
	}
	return previous.Background != current.Background || !slices.Equal(previous.ExtraBackgroundLayers, current.ExtraBackgroundLayers)
}

func collectSpecifiedValuesInto(node *uinode.Node, stylesheet *css.Stylesheet, input *css.State, queries *QueryEnvironment, scratch *cascadeScratch) *cascadedValues {
	values := &scratch.values
	values.reset()
	if node == nil || node.Type != uinode.ElementNode {
		return values
	}

	if stylesheet != nil {
		compiled := scratch.compiled
		if compiled == nil {
			compiled = compiledMatcher(stylesheet)
			scratch.compiled = compiled
		}
		for ref := range compiled.candidates(node) {
			if !compiledConditionsMatch(compiled.conditions[ref.ruleIndex], node, queries) {
				continue
			}
			if !css.Match(ref.selector, node, input, scratch.matcher) {
				continue
			}

			declarations := compiled.declarations[ref.ruleIndex]
			for declIndex := range declarations {
				updateCascadedValue(values, cascadedValue{&declarations[declIndex], ref.specificity, ref.orderBase + declIndex})
			}
		}
	}

	if htmlfeatures.StaticCSS {
		return values
	}
	inlineStyle, ok := node.Attr("style")
	if !ok || strings.TrimSpace(inlineStyle) == "" {
		return values
	}

	declarations := inlineStyleCache.parse(inlineStyle)
	for i := range declarations {
		updateCascadedValue(values, cascadedValue{preparedDeclaration: &declarations[i], sourceOrder: i})
	}
	return values
}

func extractQueryFeatureClauses(query string) []string {
	clauses := []string{}
	start := -1
	depth := 0
	for i := 0; i < len(query); i++ {
		switch query[i] {
		case '(':
			if depth == 0 {
				start = i + 1
			}
			depth++
		case ')':
			if depth == 0 {
				continue
			}
			depth--
			if depth == 0 && start >= 0 {
				clause := strings.TrimSpace(query[start:i])
				if clause != "" {
					clauses = append(clauses, clause)
				}
				start = -1
			}
		}
	}
	return clauses
}

type containerRequirement int

const (
	containerRequirementNone containerRequirement = iota
	containerRequirementInline
	containerRequirementSize
)

func splitContainerQueryPrelude(prelude string) (string, string) {
	prelude = strings.TrimSpace(prelude)
	if prelude == "" {
		return "", ""
	}
	if idx := strings.IndexByte(prelude, '('); idx >= 0 {
		name := strings.TrimSpace(prelude[:idx])
		return strings.ToLower(name), strings.TrimSpace(prelude[idx:])
	}
	return strings.ToLower(prelude), ""
}

func containerNameMatches(names string, target string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		return true
	}
	for _, candidate := range splitCSSValues(strings.ToLower(names), css.Whitespace) {
		if candidate == target {
			return true
		}
	}
	return false
}

func containerRequirementForFeature(name string) containerRequirement {
	switch name {
	case "width", "min-width", "max-width", "inline-size", "min-inline-size", "max-inline-size":
		return containerRequirementInline
	case "height", "min-height", "max-height", "block-size", "min-block-size", "max-block-size", "aspect-ratio", "min-aspect-ratio", "max-aspect-ratio", "orientation":
		return containerRequirementSize
	default:
		return containerRequirementNone
	}
}

func containerTypeSupportsQuery(containerType string, required containerRequirement) bool {
	containerType = strings.ToLower(strings.TrimSpace(containerType))
	switch required {
	case containerRequirementInline:
		return containerType == "inline-size" || containerType == "size"
	case containerRequirementSize:
		return containerType == "size"
	default:
		return false
	}
}

func splitQueryFeature(feature string) (string, string) {
	before, after, ok := strings.Cut(strings.ToLower(strings.TrimSpace(feature)), ":")
	if !ok {
		return strings.TrimSpace(strings.ToLower(feature)), ""
	}
	return strings.TrimSpace(before), strings.TrimSpace(after)
}

func parseQueryValue(raw string) (float64, bool) {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return 0, false
	}
	if strings.Contains(raw, "/") {
		parts := strings.SplitN(raw, "/", 2)
		if len(parts) != 2 {
			return 0, false
		}
		left, errLeft := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		right, errRight := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if errLeft != nil || errRight != nil || right == 0 {
			return 0, false
		}
		return left / right, true
	}
	if strings.HasSuffix(raw, "px") {
		value, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "px")), 64)
		return value, err == nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	return value, err == nil
}

func aspectRatio(width, height float64) float64 {
	if height == 0 {
		return 0
	}
	return width / height
}

// Property IDs and normalized values are prepared when declarations compile.
func updateCascadedValue(values *cascadedValues, entry cascadedValue) {
	id := entry.order.id
	if id == propertyInvalid || entry.value == "" {
		return
	}
	position := values.indices[id]
	if position != 0 && entry.compareWeight(&values.entries[position-1]) <= 0 {
		return
	}
	if position == 0 {
		if values.entries == nil {
			values.entries = make([]cascadedValue, 0, 16)
		}
		values.entries = append(values.entries, entry)
		values.indices[id] = uint8(len(values.entries))
	} else {
		values.entries[position-1] = entry
	}
}

func (left *cascadedValue) compareWeight(right *cascadedValue) int {
	if left.important != right.important {
		return boolInt(left.important) - boolInt(right.important)
	}
	if left.inline != right.inline {
		return boolInt(left.inline) - boolInt(right.inline)
	}
	if score := left.specificity.Compare(right.specificity); score != 0 {
		return score
	}
	return left.sourceOrder - right.sourceOrder
}

// Parsed inline styles own their source and share immutable declarations.
// Eviction drops the cache reference while active cascades retain their entries.
type inlineDeclarationCache struct {
	entries map[string][]preparedDeclaration
	bytes   int
	sync.Mutex
}

var inlineStyleCache inlineDeclarationCache

const (
	inlineStyleCacheLimit       = 4096
	inlineStyleCacheBytesLimit  = 4 << 20
	inlineStyleCacheSourceLimit = 64 << 10
)

func (cache *inlineDeclarationCache) parse(input string) []preparedDeclaration {
	if len(input) > inlineStyleCacheSourceLimit {
		declarations, _ := parseInlineDeclarations(input)
		return declarations
	}
	cache.Lock()
	cached, ok := cache.entries[input]
	cache.Unlock()
	if ok {
		return cached
	}
	// DOM attributes may borrow a whole HTML source or a reusable parser's
	// decoding buffer. Clone before parsing so every substring is also owned.
	input = strings.Clone(input)
	declarations, bytes := parseInlineDeclarations(input)
	if bytes > inlineStyleCacheBytesLimit {
		return declarations
	}
	cache.Lock()
	defer cache.Unlock()
	// Another miss may have finished while this input was being parsed.
	if cached, ok := cache.entries[input]; ok {
		return cached
	}
	if cache.entries == nil {
		cache.entries = make(map[string][]preparedDeclaration, 64)
	}
	if len(cache.entries) >= inlineStyleCacheLimit || cache.bytes+bytes > inlineStyleCacheBytesLimit {
		clear(cache.entries)
		cache.bytes = 0
	}
	cache.entries[input] = declarations
	cache.bytes += bytes
	return declarations
}

// Count backing storage conservatively: borrowed strings can be counted more
// than once, but stripped comments and prepared motion values
// must not disappear from the budget merely because they are separately owned.
func inlineDeclarationBytes(declaration preparedDeclaration) int {
	bytes := len(declaration.value)
	if parsed := declaration.parsed; parsed != nil {
		bytes += int(unsafe.Sizeof(*parsed)) + len(parsed.value.Keyword)
		if motion := parsed.motion; motion != nil {
			bytes += int(unsafe.Sizeof(*motion))
			for _, value := range motion.transition {
				bytes += len(value)
			}
			for _, value := range motion.animation {
				bytes += len(value)
			}
		}
	}
	return bytes
}

func parseInlineDeclarations(input string) ([]preparedDeclaration, int) {
	bytes := len(input)
	var declarations []preparedDeclaration
	for d := range css.InlineDeclarations(input) {
		if declaration, ok := prepareDeclaration(d.Property, d.Value, d.Important); ok {
			declaration.inline = true
			declarations = append(declarations, declaration)
			bytes += inlineDeclarationBytes(declaration)
		}
	}
	return declarations, bytes + cap(declarations)*int(unsafe.Sizeof(preparedDeclaration{}))
}

func applySpecifiedValues(node *uinode.Node, computed, parent *ComputedStyle, specified *cascadedValues, definitions filterDefinitions, ctx parseContext) error {
	ordered := specified.entries
	smallsort.SortFunc(ordered, func(left, right cascadedValue) int {
		if left.order.group != right.order.group {
			return int(left.order.group) - int(right.order.group)
		}
		if weight := left.compareWeight(&right); weight != 0 {
			return weight
		}
		return int(left.order.id) - int(right.order.id)
	})
	var fontLine string
	for i := range ordered {
		entry := &ordered[i]
		specified.indices[entry.order.id] = uint8(i + 1)
		if entry.order.id == propertyLineHeight {
			continue
		}
		id := entry.order.id
		ctx.FontSize = computed.FontSize.LengthPx
		if htmlfeatures.WideKeywords && entry.wide != wideNone {
			applyCSSWideKeyword(computed, parent, node, id, entry.wide)
			markAnimationImportance(computed, entry)
			continue
		}
		// The winning line-height depends on the final font-size, including any
		// longhand override that follows this shorthand.
		if !htmlfeatures.StaticCSS && id == propertyFont {
			line, err := applyFontShorthand(computed, entry.value, ctx)
			if err != nil {
				return err
			}
			fontLine = line
			continue
		}
		if parsed := entry.parsed; parsed != nil {
			if htmlfeatures.Motion && parsed.motion != nil {
				applyPreparedMotion(computed, id, parsed.motion)
			} else {
				switch id {
				case propertyBackground:
					computed.BackgroundColor = parsed.value
					computed.Background, computed.ExtraBackgroundLayers = initialStyle.Background, nil
				case propertyMargin:
					computed.Margin.setUniform(parsed.value)
				case propertyPadding:
					computed.Padding.setUniform(parsed.value)
				case propertyBorderRadius:
					computed.BorderRadius.setUniform(parsed.value)
				case propertyBorder:
					computed.BorderWidth.setUniform(parsed.value)
					computed.BorderStyle.setUniform(Keyword("solid"))
					computed.BorderColor.setUniform(currentColor)
				case propertyGap:
					computed.RowGap, computed.ColumnGap = parsed.value, parsed.value
				default:
					field := compiledValueField(computed, id)
					if field == nil {
						return errutil.String("style: invalid packed scalar for ", id.name())
					}
					*field = parsed.value
				}
			}
			markAnimationImportance(computed, entry)
			continue
		}
		if htmlfeatures.StaticCSS {
			if err := applyDeferredProperty(computed, id, entry.value, ctx); err != nil {
				return err
			}
			markAnimationImportance(computed, entry)
			continue
		}
		if err := applyProperty(computed, id, entry.value, definitions, ctx); err != nil {
			// Invalid declarations are ignored at property level, including the
			// properties with a narrower implementation-specific value grammar.
			if id == propertyOpacity || id == propertyScrollbarWidth || id == propertyTransform || id == propertyTransformOrigin || id.isTransition() || id.isAnimation() {
				continue
			}
			return err
		}
		markAnimationImportance(computed, entry)
	}
	return applyCascadedLineHeight(node, computed, parent, specified, fontLine, ctx)
}

func markAnimationImportance(computed *ComputedStyle, entry *cascadedValue) {
	if !htmlfeatures.Motion || !entry.important {
		return
	}
	computed.AnimationImportant |= AnimatedProperty(entry.order.id.name())
}

func applyCascadedLineHeight(node *uinode.Node, computed, parent *ComputedStyle, specified *cascadedValues, fontLine string, ctx parseContext) error {
	lineHeight := specified.get(propertyLineHeight)
	if font := specified.get(propertyFont); lineHeight == nil || font != nil && font.compareWeight(lineHeight) >= 0 {
		// A CSS-wide font shorthand already copied the complete font group.
		if fontLine == "" {
			return nil
		}
		return applyLineHeight(computed, fontLine, ctx)
	}
	if htmlfeatures.WideKeywords && lineHeight.wide != wideNone {
		if lineHeight.wide.inherits() && parent != nil {
			computed.LineHeight, computed.LineHeightNormal = parent.LineHeight, parent.LineHeightNormal
		} else {
			resetCSSProperty(computed, node, propertyLineHeight)
		}
		return nil
	}
	return applyLineHeight(computed, lineHeight.value, ctx)
}

func applyDeferredProperty(style *ComputedStyle, property propertyID, raw string, ctx parseContext) error {
	switch property {
	case propertyMargin, propertyPadding:
		edges, err := parseBoxValues(raw, property == propertyMargin, ctx)
		if err != nil {
			return err
		}
		if property == propertyMargin {
			style.Margin = edges
		} else {
			style.Padding = edges
		}
		return nil
	case propertyCursor:
		cursor, ok := parseCursor(raw)
		if !ok {
			return errutil.Quoted("invalid cursor ", raw)
		}
		style.Cursor = cursor
		return nil
	}
	value, err := parseLengthOrAuto(raw, true, ctx)
	if err == nil {
		*compiledValueField(style, property) = value
	}
	return err
}

func applyProperty(style *ComputedStyle, property propertyID, raw string, definitions filterDefinitions, ctx parseContext) error {
	if property != propertyLineHeight && deferredProperty(property) {
		return applyDeferredProperty(style, property, raw, ctx)
	}
	if allowed := property.keywords(); len(allowed) != 0 {
		value, err := parseKeyword(raw, allowed...)
		if err == nil {
			*compiledValueField(style, property) = value
		}
		return err
	}
	if htmlfeatures.Motion && (property.isTransition() || property.isAnimation()) {
		return applyMotionProperty(style, property, raw)
	}
	switch property {
	case propertyFont:
		line, err := applyFontShorthand(style, raw, ctx)
		if err != nil {
			return err
		}
		return applyLineHeight(style, line, ctx)
	case propertyBorderSpacing:
		var parts [2]string
		count, ok := cssValuesInto(raw, css.Whitespace, parts[:])
		if !ok || count == 0 {
			return errutil.Quoted("invalid border-spacing ", raw)
		}
		x, err := parseAbsoluteLength(parts[0], ctx)
		if err != nil || x.LengthPx < 0 {
			return errutil.Quoted("invalid border-spacing ", raw)
		}
		y := x
		if count == 2 {
			y, err = parseAbsoluteLength(parts[1], ctx)
			if err != nil || y.LengthPx < 0 {
				return errutil.Quoted("invalid border-spacing ", raw)
			}
		}
		style.BorderSpacingX, style.BorderSpacingY = x.LengthPx, y.LengthPx
	case propertyGridTemplateColumns:
		style.GridTemplateColumns = strings.TrimSpace(raw)
	case propertyGridTemplateRows:
		style.GridTemplateRows = strings.TrimSpace(raw)
	case propertyGridColumn:
		start, end, err := parseGridLineShorthand(raw)
		if err != nil {
			return err
		}
		style.GridColumnStart, style.GridColumnEnd = start, end
	case propertyGridRow:
		start, end, err := parseGridLineShorthand(raw)
		if err != nil {
			return err
		}
		style.GridRowStart, style.GridRowEnd = start, end
	case propertyGridColumnStart, propertyGridColumnEnd, propertyGridRowStart, propertyGridRowEnd:
		value, err := parseGridLine(raw)
		if err == nil {
			*style.gridLine(property) = value
		}
		return err
	case propertyPointerEvents:
		value, err := parseKeyword(raw, "auto", "none", "inherit", "initial", "unset")
		if err != nil {
			return err
		}
		switch value.Keyword {
		case "inherit", "unset":
		case "initial":
			style.PointerEvents = Keyword("auto")
		default:
			style.PointerEvents = value
		}
	case propertyFlex:
		grow, shrink, basis, err := parseFlex(raw, ctx)
		if err != nil {
			return err
		}
		style.FlexGrow = grow
		style.FlexShrink = shrink
		style.FlexBasis = basis
	case propertyFlexFlow:
		direction, wrap, err := parseFlexFlow(raw)
		if err != nil {
			return err
		}
		style.FlexDirection = direction
		style.FlexWrap = wrap
	case propertyFlexGrow, propertyFlexShrink, propertyOrder:
		value, err := parseNumber(raw)
		if err == nil {
			*compiledValueField(style, property) = value
		}
		return err
	case propertyGap:
		rowGap, columnGap, err := parseGap(raw, ctx)
		if err != nil {
			return err
		}
		style.RowGap = rowGap
		style.ColumnGap = columnGap
	case propertyRowGap, propertyColumnGap, propertyTextIndent,
		propertyPaddingTop, propertyPaddingRight, propertyPaddingBottom, propertyPaddingLeft,
		propertyBorderTopWidth, propertyBorderRightWidth, propertyBorderBottomWidth, propertyBorderLeftWidth:
		value, err := parseLength(raw, ctx)
		if err == nil {
			*compiledValueField(style, property) = value
		}
		return err
	case propertyContainer:
		name, containerType, err := parseContainerShorthand(raw)
		if err != nil {
			return err
		}
		style.ContainerName = name
		style.ContainerType = containerType
	case propertyContainerName:
		style.ContainerName = normalizeContainerName(raw)
	case propertyPosition:
		style.Position = Keyword(strings.ToLower(strings.TrimSpace(raw)))
	case propertyInset:
		edges, err := parseBoxValues(raw, true, ctx)
		if err != nil {
			return err
		}
		style.Top, style.Right, style.Bottom, style.Left = edges.Top, edges.Right, edges.Bottom, edges.Left
	case propertyOpacity:
		number, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(raw), "%"), 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return errutil.Quoted("invalid opacity ", raw)
		}
		if strings.HasSuffix(strings.TrimSpace(raw), "%") {
			number /= 100
		}
		style.Opacity = Number(max(0, min(1, number)))
	case propertyTransform:
		if !htmlfeatures.Transform {
			return nil
		}
		transform, err := parseTransform(raw, ctx)
		if err != nil {
			return err
		}
		style.TransformRotation = transform.Rotation
		style.TransformTranslateX = transform.TranslateX
		style.TransformTranslateY = transform.TranslateY
		style.TransformScaleX, style.TransformScaleY = transform.ScaleX, transform.ScaleY
		style.TransformSkewX = transform.SkewX
		style.TransformTranslateCrossX, style.TransformTranslateCrossY = transform.TranslateCrossX, transform.TranslateCrossY
	case propertyTransformOrigin:
		if !htmlfeatures.Transform {
			return nil
		}
		x, y, err := parseTransformOrigin(raw, ctx)
		if err != nil {
			return err
		}
		style.TransformOriginX, style.TransformOriginY = x, y

	case propertyZIndex:
		value, err := parseZIndex(raw)
		if err != nil {
			return err
		}
		style.ZIndex = value
	case propertyOverflow:
		overflowX, overflowY, err := parseOverflow(raw)
		if err != nil {
			return err
		}
		style.OverflowX = overflowX
		style.OverflowY = overflowY
	case propertyScrollbarWidth:
		value, err := parseScrollbarWidth(raw, ctx)
		if err != nil {
			return err
		}
		style.ScrollbarWidth = value
	case propertyScrollbarColor:
		thumb, track, err := parseScrollbarColors(raw)
		if err != nil {
			return err
		}
		style.ScrollbarThumbColor, style.ScrollbarTrackColor = thumb, track
	case propertyScrollbarTrackColor, propertyScrollbarThumbColor, propertyScrollbarThumbHoverColor:
		value, err := ParseColor(raw)
		if err == nil {
			*style.scrollbarColor(property) = ColorValue(value)
		}
		return err
	case propertyBorder, propertyBorderTop, propertyBorderRight, propertyBorderBottom, propertyBorderLeft:
		width, line, color, err := parseBorder(raw, ctx)
		if err != nil {
			return err
		}
		if property == propertyBorder {
			style.BorderWidth.setUniform(width)
			style.BorderStyle.setUniform(line)
			style.BorderColor.setUniform(color)
		} else {
			widthField, styleField, colorField := style.borderSide(property)
			*widthField, *styleField, *colorField = width, line, color
		}
	case propertyBorderWidth:
		edges, err := parseBoxValues(raw, false, ctx)
		if err != nil {
			return err
		}
		style.BorderWidth = edges
	case propertyBorderStyle:
		borderStyle, err := parseBorderStyle(raw)
		if err != nil {
			return err
		}
		style.BorderStyle = borderStyle
	case propertyBorderColor:
		colors, err := parseColorEdges(raw)
		if err != nil {
			return err
		}
		style.BorderColor = colors
	case propertyBorderRadius:
		corners, err := parseCornerValues(raw, ctx)
		if err != nil {
			return err
		}
		style.BorderRadius = corners
	case propertyBorderTopLeftRadius, propertyBorderTopRightRadius, propertyBorderBottomRightRadius, propertyBorderBottomLeftRadius:
		value, err := parseCornerRadius(raw, ctx)
		if err == nil {
			*style.cornerRadius(property) = value
		}
		return err
	case propertyBoxShadow:
		if !htmlfeatures.BoxShadow {
			return nil
		}
		shadow, err := parseBoxShadow(raw, ctx)
		if err != nil {
			return err
		}
		style.BoxShadow = shadow
	case propertyFilter:
		if !htmlfeatures.Filter {
			return nil
		}
		filters, err := parseFilter(raw, definitions, ctx)
		if err != nil {
			return err
		}
		style.Filters = filters
	case propertyBackground:
		if !htmlfeatures.BackgroundLayers {
			color, err := parseColorValue(strings.TrimSpace(raw))
			if err == nil {
				style.BackgroundColor = color
				style.Background, style.ExtraBackgroundLayers = initialStyle.Background, nil
			}
			return err
		}
		return applyLayerProperty(style, property, raw, ctx)
	case propertyColor, propertyPlaceholderColor, propertyBackgroundColor,
		propertyBorderTopColor, propertyBorderRightColor, propertyBorderBottomColor, propertyBorderLeftColor:
		value, err := parseColorValue(raw)
		if err == nil {
			*compiledValueField(style, property) = value
		}
		return err
	case propertyLetterSpacing:
		if strings.EqualFold(strings.TrimSpace(raw), "normal") {
			style.LetterSpacing = LengthPx(0)
			return nil
		}
		value, err := parseLength(raw, ctx)
		if err != nil {
			return err
		}
		style.LetterSpacing = value
	case propertyTextBoxEdge:
		value, err := parseTextBoxEdge(raw)
		if err != nil {
			return err
		}
		style.TextBoxEdge = value
	case propertyTabSize:
		value, err := parseNumber(raw)
		if err == nil {
			if value.Number < 0 || math.IsNaN(value.Number) || math.IsInf(value.Number, 0) {
				return errutil.Quoted("invalid tab-size ", raw)
			}
			style.TabSize = value
			return nil
		}
		value, err = parseAbsoluteLength(raw, ctx)
		if err != nil || value.Kind == ValueLengthPx && value.LengthPx < 0 || value.Kind == ValueLengthCalc && value.LengthPx < 0 {
			return errutil.Quoted("invalid tab-size ", raw)
		}
		style.TabSize = value
	case propertyFontSize:
		value, err := parseFontSize(raw, ctx)
		if err != nil {
			return err
		}
		style.FontSize = value
	case propertyLineHeight:
		return applyLineHeight(style, raw, ctx)
	case propertyFontFamily:
		style.FontFamily = Keyword(strings.Trim(strings.TrimSpace(raw), `"'`))
	case propertyFontStyle:
		value, err := parseKeyword(raw, "normal", "italic", "oblique")
		if err != nil {
			return err
		}
		style.FontStyle = fontStyleKeyword(value.Keyword)
	case propertyFontWeight:
		value, err := parseFontWeight(raw)
		if err != nil {
			return err
		}
		style.FontWeight = value
	case propertyBackgroundImage, propertyBackgroundPosition, propertyBackgroundRepeat, propertyBackgroundSize,
		propertyBackgroundOrigin, propertyBackgroundClip, propertyBackgroundAttachment, propertyObjectPosition:
		if htmlfeatures.BackgroundLayers {
			return applyLayerProperty(style, property, raw, ctx)
		}
	}
	return nil
}

func parseKeyword(input string, allowed ...string) (Value, error) {
	trimmed := strings.TrimSpace(input)
	if slices.Contains(allowed, trimmed) {
		return Keyword(trimmed), nil
	}
	if lower := strings.ToLower(trimmed); lower != trimmed && slices.Contains(allowed, lower) {
		return Keyword(lower), nil
	}
	return Value{}, errutil.Quoted("unsupported keyword ", input)
}

func parseNumber(input string) (Value, error) {
	trimmed := strings.TrimSpace(strings.ToLower(input))
	value, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return Value{}, errutil.Quoted("invalid number ", input)
	}
	return Number(value), nil
}

func parseZIndex(input string) (Value, error) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	if trimmed == "auto" {
		return Keyword("auto"), nil
	}
	value, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return Value{}, errutil.Quoted("invalid z-index ", input)
	}
	return Number(float64(value)), nil
}

func parseGridLine(input string) (int64, error) {
	trimmed := strings.TrimSpace(input)
	if strings.EqualFold(trimmed, "auto") {
		return 0, nil
	}
	line, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || line == 0 {
		return 0, errutil.Quoted("invalid grid line ", input)
	}
	return line, nil
}

func parseGridLineShorthand(input string) (int64, int64, error) {
	first, last, pair := strings.Cut(input, "/")
	start, err := parseGridLine(first)
	if err != nil || !pair {
		return start, 0, err
	}
	end, err := parseGridLine(last)
	return start, end, err
}

func parseFlexFlow(input string) (Value, Value, error) {
	direction := Keyword("row")
	wrap := Keyword("nowrap")
	for part := range css.Values(input, css.Whitespace) {
		part = strings.ToLower(part)
		switch part {
		case "row", "row-reverse", "column", "column-reverse":
			direction = Keyword(part)
		case "nowrap", "wrap", "wrap-reverse":
			wrap = Keyword(part)
		default:
			return Value{}, Value{}, errutil.Quoted("invalid flex-flow ", input)
		}
	}
	return direction, wrap, nil
}

func parseFlex(input string, ctx parseContext) (Value, Value, Value, error) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	switch trimmed {
	case "none":
		return Number(0), Number(0), Auto(), nil
	case "auto":
		return Number(1), Number(1), Auto(), nil
	case "initial":
		return Number(0), Number(1), Auto(), nil
	}

	var tokens [3]string
	count, ok := cssValuesInto(input, css.Whitespace, tokens[:])
	if !ok || count == 0 {
		return Value{}, Value{}, Value{}, errutil.Quoted("invalid flex shorthand ", input)
	}

	grow := Number(0)
	shrink := Number(1)
	basis := LengthPx(0)
	var numbers [2]Value
	numberCount := 0
	basisSet := false

	for _, part := range tokens[:count] {
		part = strings.ToLower(part)
		if part == "auto" || strings.HasPrefix(part, "calc(") || strings.HasSuffix(part, "px") || strings.HasSuffix(part, "em") || strings.HasSuffix(part, "vw") || strings.HasSuffix(part, "vh") || strings.HasSuffix(part, "%") {
			value, err := parseLengthOrAuto(part, true, ctx)
			if err != nil || basisSet {
				return Value{}, Value{}, Value{}, errutil.Quoted("invalid flex shorthand ", input)
			}
			basis, basisSet = value, true
			continue
		}
		if number, err := parseNumber(part); err == nil {
			if numberCount == len(numbers) {
				// After grow and shrink, a unitless zero denotes the basis.
				if part != "0" || basisSet {
					return Value{}, Value{}, Value{}, errutil.Quoted("invalid flex shorthand ", input)
				}
				basis, basisSet = LengthPx(0), true
				continue
			}
			numbers[numberCount] = number
			numberCount++
			continue
		}
		return Value{}, Value{}, Value{}, errutil.Quoted("invalid flex shorthand ", input)
	}

	if numberCount > 0 {
		grow = numbers[0]
	}
	if numberCount > 1 {
		shrink = numbers[1]
	}
	if numberCount == 1 && !basisSet {
		basis = LengthPx(0)
	}

	return grow, shrink, basis, nil
}

func parseGap(input string, ctx parseContext) (Value, Value, error) {
	var tokens [2]string
	count, ok := cssValuesInto(input, css.Whitespace, tokens[:])
	if !ok || count == 0 {
		return Value{}, Value{}, errutil.Quoted("invalid gap ", input)
	}
	first, err := parseLength(tokens[0], ctx)
	if err != nil {
		return Value{}, Value{}, err
	}
	second := first
	if count == 2 {
		second, err = parseLength(tokens[1], ctx)
		if err != nil {
			return Value{}, Value{}, err
		}
	}
	return first, second, nil
}

func parseOverflow(input string) (Value, Value, error) {
	var tokens [2]string
	count, ok := cssValuesInto(input, css.Whitespace, tokens[:])
	if !ok || count == 0 {
		return Value{}, Value{}, errutil.Quoted("invalid overflow ", input)
	}
	first, err := parseKeyword(tokens[0], propertyOverflowX.keywords()...)
	if err != nil {
		return Value{}, Value{}, err
	}
	second := first
	if count == 2 {
		second, err = parseKeyword(tokens[1], propertyOverflowY.keywords()...)
		if err != nil {
			return Value{}, Value{}, err
		}
	}
	return first, second, nil
}

func parseScrollbarWidth(input string, ctx parseContext) (Value, error) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	switch trimmed {
	case "auto", "thin", "none":
		return Keyword(trimmed), nil
	}
	return parseLength(input, ctx)
}

func parseScrollbarColors(input string) (Value, Value, error) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	if trimmed == "auto" {
		return Keyword("auto"), Keyword("auto"), nil
	}
	var parts [2]string
	if count, ok := cssValuesInto(trimmed, css.Whitespace, parts[:]); !ok || count != 2 {
		return Value{}, Value{}, errutil.Quoted("invalid scrollbar-color ", input)
	}
	thumb, err := ParseColor(parts[0])
	if err != nil {
		return Value{}, Value{}, err
	}
	track, err := ParseColor(parts[1])
	if err != nil {
		return Value{}, Value{}, err
	}
	return ColorValue(thumb), ColorValue(track), nil
}

func parseContainerShorthand(input string) (string, Value, error) {
	input = strings.TrimSpace(strings.ToLower(input))
	if input == "" {
		return "", Value{}, errutil.Quoted("invalid container shorthand ", input)
	}
	if input == "normal" || input == "inline-size" || input == "size" {
		containerType, err := parseKeyword(input, propertyContainerType.keywords()...)
		return "", containerType, err
	}
	namePart := input
	typePart := "normal"
	if before, after, ok := strings.Cut(input, "/"); ok {
		namePart = strings.TrimSpace(before)
		typePart = strings.TrimSpace(after)
	}
	if namePart == "none" {
		namePart = ""
	}
	containerType, err := parseKeyword(typePart, propertyContainerType.keywords()...)
	if err != nil {
		return "", Value{}, err
	}
	return normalizeContainerName(namePart), containerType, nil
}

func normalizeContainerName(input string) string {
	names := splitCSSValues(strings.ToLower(strings.TrimSpace(input)), css.Whitespace)
	return strings.Join(names, " ")
}

func parseLength(input string, ctx parseContext) (Value, error) {
	input = strings.ToLower(strings.TrimSpace(input))
	if htmlfeatures.Calc && strings.HasPrefix(input, "calc(") {
		return parseCalcLength(input, ctx)
	}
	if input == "0" {
		return LengthPx(0), nil
	}
	for _, unit := range []string{"rem", "em", "px", "vw", "vh", "%"} {
		if !strings.HasSuffix(input, unit) {
			continue
		}
		number := strings.TrimSpace(strings.TrimSuffix(input, unit))
		value, err := strconv.ParseFloat(number, 64)
		if err != nil {
			return Value{}, errutil.Wrap("parse length "+strconv.Quote(input)+": ", err)
		}
		switch unit {
		case "px":
			return LengthPx(value), nil
		case "%":
			return LengthPercent(value / 100), nil
		case "em":
			fontSize := ctx.FontSize
			if fontSize <= 0 {
				fontSize = 16
			}
			return LengthPx(value * fontSize), nil
		case "rem":
			rootFontSize := ctx.RootFontSize
			if rootFontSize <= 0 {
				rootFontSize = 16
			}
			return LengthPx(value * rootFontSize), nil
		case "vw":
			return LengthPx(ctx.Viewport.Width * value / 100), nil
		case "vh":
			return LengthPx(ctx.Viewport.Height * value / 100), nil
		}
	}
	return Value{}, errutil.Quoted("expected length, got ", input)
}

func parseAbsoluteLength(input string, ctx parseContext) (Value, error) {
	value, err := parseLength(input, ctx)
	if err != nil {
		return Value{}, err
	}
	if value.Kind == ValueLengthPercent || (value.Kind == ValueLengthCalc && value.Percent != 0) {
		return Value{}, errors.New("percentage length is not supported here")
	}
	return value, nil
}

func parseLengthOrAuto(input string, allowAuto bool, ctx parseContext) (Value, error) {
	if strings.EqualFold(strings.TrimSpace(input), "auto") {
		if !allowAuto {
			return Value{}, errors.New("auto is not supported here")
		}
		return Auto(), nil
	}
	return parseLength(input, ctx)
}

func parseFontSize(input string, ctx parseContext) (Value, error) {
	fontCtx := ctx
	fontCtx.FontSize = ctx.ParentFontSize
	value, err := parseLength(input, fontCtx)
	if err != nil {
		return Value{}, err
	}
	if value.Kind == ValueLengthPercent || value.Kind == ValueLengthCalc {
		fontSize := ctx.ParentFontSize
		if fontSize <= 0 {
			fontSize = 16
		}
		return LengthPx(value.LengthPx + fontSize*value.Percent), nil
	}
	return value, nil
}

func parseBoxValues(input string, allowAuto bool, ctx parseContext) (Edges, error) {
	return parseEdgeValues(input, "box shorthand", func(part string) (Value, error) {
		return parseLengthOrAuto(part, allowAuto, ctx)
	})
}

// The four shorthand values stay on the stack; expand them only after validation.
func parseEdgeValues(input, name string, parse func(string) (Value, error)) (Edges, error) {
	var values [4]Value
	count := 0
	for part := range css.Values(input, css.Whitespace) {
		if count == len(values) {
			return Edges{}, errors.New("invalid " + name + " " + strconv.Quote(input))
		}
		value, err := parse(part)
		if err != nil {
			return Edges{}, err
		}
		values[count] = value
		count++
	}
	switch count {
	case 0:
		return Edges{}, errors.New("invalid " + name + " " + strconv.Quote(input))
	case 1:
		return uniformEdges(values[0]), nil
	case 2:
		return Edges{Top: values[0], Right: values[1], Bottom: values[0], Left: values[1]}, nil
	case 3:
		return Edges{Top: values[0], Right: values[1], Bottom: values[2], Left: values[1]}, nil
	default:
		return Edges{Top: values[0], Right: values[1], Bottom: values[2], Left: values[3]}, nil
	}
}

// Callers supply nonempty, lowercased CSS components.
func startsLength(part string) bool {
	return part[0] >= '0' && part[0] <= '9' || part[0] == '.' || part[0] == '+' || part[0] == '-' || strings.HasPrefix(part, "calc(")
}

func parseBorder(input string, ctx parseContext) (Value, Value, Value, error) {
	width := LengthPx(0)
	borderStyle := Keyword("solid")
	color := currentColor

	for part := range css.Values(input, css.Whitespace) {
		// Only identifiers and functions need normalization before dispatch.
		if part[0] >= 'A' && part[0] <= 'Z' || part[0] >= 'a' && part[0] <= 'z' {
			part = strings.ToLower(part)
		}
		if part == "none" || part == "solid" {
			borderStyle = Keyword(part)
			continue
		}
		// Dispatch by token kind instead of allocating errors for each valid
		// style or color before trying the appropriate parser.
		if startsLength(part) {
			length, err := parseLength(part, ctx)
			if err != nil {
				return Value{}, Value{}, Value{}, err
			}
			width = length
			continue
		}
		paint, err := parseColorValue(part)
		if err != nil {
			return Value{}, Value{}, Value{}, err
		}
		color = paint
	}

	return width, borderStyle, color, nil
}

func parseBorderStyle(input string) (Edges, error) {
	return parseEdgeValues(input, "border-style", func(part string) (Value, error) {
		return parseKeyword(part, propertyBorderTopStyle.keywords()...)
	})
}

func parseFontWeight(input string) (Value, error) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	switch trimmed {
	case "normal":
		return Number(400), nil
	case "bold":
		return Number(700), nil
	}
	value, err := strconv.Atoi(trimmed)
	if err != nil || value < 100 || value > 900 || value%100 != 0 {
		return Value{}, errutil.Quoted("invalid font-weight ", input)
	}
	return Number(float64(value)), nil
}

func parseColorEdges(input string) (Edges, error) {
	return parseEdgeValues(input, "color shorthand", parseColorValue)
}

func parseCornerValues(input string, ctx parseContext) (Corners, error) {
	horizontalInput, verticalInput, hasVertical := splitCornerShorthand(input)
	horizontal, err := parseCornerAxis(horizontalInput, ctx)
	if err != nil {
		return Corners{}, err
	}
	vertical := horizontal
	if hasVertical {
		vertical, err = parseCornerAxis(verticalInput, ctx)
		if err != nil {
			return Corners{}, err
		}
	}

	return Corners{
		TopLeft:     Radius{Horizontal: horizontal.Top, Vertical: vertical.Top},
		TopRight:    Radius{Horizontal: horizontal.Right, Vertical: vertical.Right},
		BottomRight: Radius{Horizontal: horizontal.Bottom, Vertical: vertical.Bottom},
		BottomLeft:  Radius{Horizontal: horizontal.Left, Vertical: vertical.Left},
	}, nil
}

func parseCornerRadius(input string, ctx parseContext) (Radius, error) {
	var tokens [2]string
	count, ok := cssValuesInto(input, css.Whitespace, tokens[:])
	if !ok || count == 0 {
		return Radius{}, errutil.Quoted("invalid corner radius ", input)
	}

	horizontal, err := parseLength(tokens[0], ctx)
	if err != nil {
		return Radius{}, err
	}
	vertical := horizontal
	if count == 2 {
		vertical, err = parseLength(tokens[1], ctx)
		if err != nil {
			return Radius{}, err
		}
	}

	return Radius{Horizontal: horizontal, Vertical: vertical}, nil
}

func splitCornerShorthand(input string) (string, string, bool) {
	trimmed := strings.TrimSpace(input)
	before, after, found := strings.Cut(trimmed, "/")
	if !found {
		return trimmed, "", false
	}
	return strings.TrimSpace(before), strings.TrimSpace(after), true
}

func parseCornerAxis(input string, ctx parseContext) (Edges, error) {
	return parseEdgeValues(input, "corner shorthand", func(part string) (Value, error) {
		return parseLength(part, ctx)
	})
}

func parseBoxShadow(input string, ctx parseContext) ([]Shadow, error) {
	trimmed := strings.TrimSpace(strings.ToLower(input))
	if trimmed == "" || trimmed == "none" {
		return nil, nil
	}

	parts := splitCSSValues(trimmed, css.Commas)
	shadows := make([]Shadow, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) == "none" {
			return nil, errors.New("box-shadow cannot mix none with other values")
		}

		shadow, err := parseShadow(part, ctx, false)
		if err != nil {
			return nil, err
		}
		shadows = append(shadows, shadow)
	}
	return shadows, nil
}

// Only box-shadow accepts inset and spread. A drop-shadow requires
// absolute lengths and a nonnegative blur radius.
func parseShadow(input string, ctx parseContext, drop bool) (Shadow, error) {
	shadow := Shadow{BlurRadius: LengthPx(0), SpreadRadius: LengthPx(0), Color: Color{A: 255}}
	var lengths [4]Value
	n := 0
	fields := input
	if drop {
		fields = strings.ToLower(input)
	}
	for part := range css.Values(fields, css.Whitespace) {
		if part == "inset" {
			if drop {
				return Shadow{}, errors.New("drop-shadow does not support inset")
			}
			shadow.Inset = true
			continue
		}
		if !startsLength(part) {
			if color, err := ParseColor(part); err == nil {
				shadow.Color = color
				continue
			}
		}
		var length Value
		var err error
		if drop {
			length, err = parseAbsoluteLength(part, ctx)
			if err != nil {
				return Shadow{}, errutil.Quoted("invalid drop-shadow ", input)
			}
			if math.IsNaN(length.LengthPx) || math.IsInf(length.LengthPx, 0) {
				return Shadow{}, errutil.Quoted("invalid drop-shadow length ", part)
			}
		} else {
			length, err = parseLength(part, ctx)
			if err != nil {
				return Shadow{}, errutil.Quoted("invalid box-shadow ", input)
			}
		}
		if n < len(lengths) {
			lengths[n] = length
		}
		n++
	}
	if drop && (n < 2 || n > 3) {
		return Shadow{}, errutil.Quoted("drop-shadow expects 2-3 lengths, got ", input)
	}
	if n < 2 || n > 4 {
		return Shadow{}, errutil.Quoted("box-shadow expects 2-4 lengths, got ", input)
	}
	shadow.OffsetX, shadow.OffsetY = lengths[0], lengths[1]
	if n >= 3 {
		if drop && lengths[2].LengthPx < 0 {
			return Shadow{}, errors.New("drop-shadow blur must be nonnegative")
		}
		shadow.BlurRadius = lengths[2]
	}
	if n == 4 {
		shadow.SpreadRadius = lengths[3]
	}
	return shadow, nil
}

func parseFilter(input string, definitions filterDefinitions, ctx parseContext) ([]Filter, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || strings.EqualFold(trimmed, "none") {
		return nil, nil
	}

	parts := splitCSSValues(trimmed, css.Whitespace)
	filters := make([]Filter, 0, len(parts))
	for _, part := range parts {
		resolved, err := parseFilterToken(part, definitions, ctx)
		if err != nil {
			return nil, err
		}
		filters = append(filters, resolved...)
	}
	return filters, nil
}

func parseFilterToken(input string, definitions filterDefinitions, ctx parseContext) ([]Filter, error) {
	trimmed := strings.TrimSpace(input)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "url(") && strings.HasSuffix(trimmed, ")") {
		reference, err := parseFilterURLReference(trimmed)
		if err != nil {
			return nil, err
		}
		resolved, ok := definitions[reference]
		if !ok {
			return nil, errutil.Quoted("unknown filter reference ", reference)
		}
		return append([]Filter(nil), resolved...), nil
	}

	filter, err := parseFilterFunction(trimmed, ctx)
	if err != nil {
		return nil, err
	}
	return []Filter{filter}, nil
}

func parseFilterFunction(input string, ctx parseContext) (Filter, error) {
	open := strings.IndexByte(input, '(')
	close := strings.LastIndexByte(input, ')')
	if open <= 0 || close != len(input)-1 {
		return Filter{}, errutil.Quoted("unsupported filter ", input)
	}

	name := strings.ToLower(strings.TrimSpace(input[:open]))
	arg := strings.TrimSpace(input[open+1 : close])
	var kind FilterKind
	switch name {
	case "blur":
		if arg == "" {
			arg = "0px"
		}
		value, err := parseAbsoluteLength(arg, ctx)
		if err != nil {
			return Filter{}, err
		}
		if value.LengthPx < 0 || math.IsNaN(value.LengthPx) || math.IsInf(value.LengthPx, 0) {
			return Filter{}, errutil.Quoted("invalid blur length ", arg)
		}
		return Filter{Kind: FilterBlur, Amount: value.LengthPx}, nil
	case "brightness":
		kind = FilterBrightness
	case "opacity":
		kind = FilterOpacity
	case "contrast":
		kind = FilterContrast
	case "grayscale":
		kind = FilterGrayscale
	case "saturate":
		kind = FilterSaturate
	case "sepia":
		kind = FilterSepia
	case "invert":
		kind = FilterInvert
	case "hue-rotate":
		if arg == "" {
			arg = "0deg"
		}
		amount, err := ParseAngleDegrees(arg)
		if err != nil {
			return Filter{}, err
		}
		return Filter{Kind: FilterHueRotate, Amount: amount}, nil
	case "drop-shadow":
		shadow, err := parseShadow(arg, ctx, true)
		if err != nil {
			return Filter{}, err
		}
		return Filter{Kind: FilterDropShadow, Shadow: shadow}, nil
	default:
		return Filter{}, errutil.Quoted("unsupported filter ", input)
	}
	if arg == "" {
		arg = "1"
	}
	amount, err := parseFilterMultiplier(arg)
	if err != nil {
		return Filter{}, err
	}
	return Filter{Kind: kind, Amount: amount}, nil
}

func parseFilterURLReference(input string) (string, error) {
	inner, err := parseImageURL(input)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(inner, "#") || len(inner) == 1 {
		return "", errutil.Quoted("unsupported filter url ", input)
	}
	return inner[1:], nil
}

func parseImageURL(input string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || strings.EqualFold(trimmed, "none") {
		return "", nil
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "url(") || !strings.HasSuffix(trimmed, ")") || !balancedCSSFunction(trimmed[3:]) {
		return "", errutil.Quoted("unsupported image ", input)
	}
	inner := strings.TrimSpace(trimmed[len("url(") : len(trimmed)-1])
	inner = strings.Trim(inner, `"'`)
	if inner == "" {
		return "", errutil.Quoted("unsupported image ", input)
	}
	return inner, nil
}

// isBackgroundImageFunction recognizes CSS image functions that can occupy
// the image slot of a background shorthand. Keep the raw function text in
// computed style so the paint layer can select the appropriate image
// implementation without mistaking its arguments for background-position.
func isBackgroundImageFunction(input string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(input))
	open := strings.IndexByte(trimmed, '(')
	if open <= 0 || !strings.HasSuffix(trimmed, ")") || !balancedCSSFunction(trimmed[open:]) {
		return false
	}
	name := trimmed[:open]
	switch {
	case name == "linear-gradient":
		return true
	case name == "repeating-linear-gradient":
		return true
	case name == "radial-gradient":
		return true
	case name == "repeating-radial-gradient":
		return true
	case name == "conic-gradient":
		return true
	case name == "repeating-conic-gradient":
		return true
	default:
		return false
	}
}

func balancedCSSFunction(input string) bool {
	depth := 0
	var quote byte
	comment := false
	escaped := false
	for index := 0; index < len(input); index++ {
		ch := input[index]
		if comment {
			if ch == '*' && index+1 < len(input) && input[index+1] == '/' {
				comment = false
				index++
			}
			continue
		}
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			switch ch {
			case '\\':
				escaped = true
			case quote:
				quote = 0
			}
			continue
		}
		if ch == '/' && index+1 < len(input) && input[index+1] == '*' {
			comment = true
			index++
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return false
			}
			depth--
			if depth == 0 && index+1 != len(input) {
				return false
			}
		}
	}
	return !comment && quote == 0 && depth == 0
}

func parseBackgroundRepeat(input string, parts []string) (Value, Value, error) {
	if len(parts) == 0 || len(parts) > 2 {
		return Value{}, Value{}, errutil.Quoted("invalid background-repeat ", input)
	}
	if len(parts) == 1 {
		switch parts[0] {
		case "repeat-x":
			return Keyword("repeat"), Keyword("no-repeat"), nil
		case "repeat-y":
			return Keyword("no-repeat"), Keyword("repeat"), nil
		case "repeat", "no-repeat":
			return Keyword(parts[0]), Keyword(parts[0]), nil
		default:
			return Value{}, Value{}, errutil.Quoted("invalid background-repeat ", input)
		}
	}
	x, err := parseKeyword(parts[0], "repeat", "no-repeat")
	if err != nil {
		return Value{}, Value{}, err
	}
	y, err := parseKeyword(parts[1], "repeat", "no-repeat")
	if err != nil {
		return Value{}, Value{}, err
	}
	return x, y, nil
}

func parseBackgroundPosition(input string, parts []string, ctx parseContext) (Value, Value, string, string, error) {
	if len(parts) == 0 || len(parts) > 4 {
		return Value{}, Value{}, "", "", errutil.Quoted("invalid background-position ", input)
	}
	x := LengthPx(0)
	y := LengthPx(0)
	xOrigin := "left"
	yOrigin := "top"
	xSet := false
	ySet := false
	if len(parts) == 1 {
		value, axis, origin, err := parseBackgroundPositionToken(parts[0], ctx)
		if err != nil {
			return Value{}, Value{}, "", "", err
		}
		if axis == "y" {
			return Keyword("center"), value, "center", origin, nil
		}
		if axis == "x" {
			return value, Keyword("center"), origin, "center", nil
		}
		return value, Keyword("center"), origin, "center", nil
	}
	if len(parts) == 2 {
		if parts[0] == "center" {
			if isBackgroundHorizontalKeyword(parts[1]) {
				return LengthPx(0), Keyword("center"), parts[1], "center", nil
			}
			if isBackgroundVerticalKeyword(parts[1]) {
				return Keyword("center"), LengthPx(0), "center", parts[1], nil
			}
		}
		if parts[1] == "center" {
			if isBackgroundHorizontalKeyword(parts[0]) {
				return LengthPx(0), Keyword("center"), parts[0], "center", nil
			}
			if isBackgroundVerticalKeyword(parts[0]) {
				return Keyword("center"), LengthPx(0), "center", parts[0], nil
			}
		}
	}
	for i := 0; i < len(parts); i++ {
		value, axis, origin, err := parseBackgroundPositionToken(parts[i], ctx)
		if err != nil {
			return Value{}, Value{}, "", "", err
		}
		switch axis {
		case "x":
			if xSet {
				return Value{}, Value{}, "", "", errutil.Quoted("invalid background-position ", input)
			}
			x = value
			xOrigin = origin
			xSet = true
			if len(parts) > 2 && i+1 < len(parts) && !isBackgroundKeyword(parts[i+1]) {
				if offset, ok := parseBackgroundPositionOffset(parts[i+1], ctx); ok {
					x = offset
					i++
				}
			}
		case "y":
			if ySet {
				return Value{}, Value{}, "", "", errutil.Quoted("invalid background-position ", input)
			}
			y = value
			yOrigin = origin
			ySet = true
			if len(parts) > 2 && i+1 < len(parts) && !isBackgroundKeyword(parts[i+1]) {
				if offset, ok := parseBackgroundPositionOffset(parts[i+1], ctx); ok {
					y = offset
					i++
				}
			}
		default:
			if !xSet {
				x = value
				xOrigin = origin
				xSet = true
			} else if !ySet {
				y = value
				yOrigin = origin
				ySet = true
			} else {
				return Value{}, Value{}, "", "", errutil.Quoted("invalid background-position ", input)
			}
		}
	}
	if !xSet {
		x = Keyword("center")
		xOrigin = "center"
	}
	if !ySet {
		y = Keyword("center")
		yOrigin = "center"
	}
	return x, y, xOrigin, yOrigin, nil
}

func parseBackgroundPositionToken(input string, ctx parseContext) (Value, string, string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	switch trimmed {
	case "left", "right":
		return LengthPx(0), "x", trimmed, nil
	case "top", "bottom":
		return LengthPx(0), "y", trimmed, nil
	case "center":
		return Number(0.5), "both", "center", nil
	}
	if strings.HasSuffix(trimmed, "%") {
		value, err := strconv.ParseFloat(strings.TrimSuffix(trimmed, "%"), 64)
		if err != nil {
			return Value{}, "", "", errutil.Quoted("invalid background-position ", input)
		}
		return Number(value / 100), "both", "left", nil
	}
	value, err := parseLength(trimmed, ctx)
	if err != nil {
		return Value{}, "", "", errutil.Quoted("invalid background-position ", input)
	}
	return value, "both", "left", nil
}

func parseBackgroundPositionOffset(input string, ctx parseContext) (Value, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	if strings.HasSuffix(trimmed, "%") {
		value, err := strconv.ParseFloat(strings.TrimSuffix(trimmed, "%"), 64)
		if err != nil {
			return Value{}, false
		}
		return Number(value / 100), true
	}
	value, err := parseLength(input, ctx)
	if err != nil {
		return Value{}, false
	}
	return value, true
}

func isBackgroundHorizontalKeyword(input string) bool {
	return input == "left" || input == "right"
}

func isBackgroundVerticalKeyword(input string) bool {
	return input == "top" || input == "bottom"
}

func isBackgroundKeyword(input string) bool {
	return isBackgroundHorizontalKeyword(input) || isBackgroundVerticalKeyword(input) || input == "center"
}

func parseBackgroundSize(input string, parts []string, ctx parseContext) (Value, Value, error) {
	if len(parts) == 0 || len(parts) > 2 {
		return Value{}, Value{}, errutil.Quoted("invalid background-size ", input)
	}
	if len(parts) == 1 {
		value, err := parseBackgroundSizeToken(parts[0], ctx)
		if err != nil {
			return Value{}, Value{}, err
		}
		if value.Kind == ValueKeyword && (value.Keyword == "cover" || value.Keyword == "contain") {
			return value, value, nil
		}
		return value, Keyword("auto"), nil
	}
	x, err := parseBackgroundSizeToken(parts[0], ctx)
	if err != nil {
		return Value{}, Value{}, err
	}
	y, err := parseBackgroundSizeToken(parts[1], ctx)
	if err != nil {
		return Value{}, Value{}, err
	}
	return x, y, nil
}

func parseBackgroundSizeToken(input string, ctx parseContext) (Value, error) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	if trimmed == "auto" || trimmed == "cover" || trimmed == "contain" {
		return Keyword(trimmed), nil
	}
	if strings.HasSuffix(trimmed, "%") {
		value, err := strconv.ParseFloat(strings.TrimSuffix(trimmed, "%"), 64)
		if err != nil {
			return Value{}, errutil.Quoted("invalid background-size ", input)
		}
		return Number(value / 100), nil
	}
	value, err := parseLength(trimmed, ctx)
	if err != nil {
		return Value{}, errutil.Quoted("invalid background-size ", input)
	}
	return value, nil
}

func parseFilterMultiplier(input string) (float64, error) {
	trimmed := strings.TrimSpace(strings.ToLower(input))
	percentage := strings.HasSuffix(trimmed, "%")
	value, err := strconv.ParseFloat(strings.TrimSuffix(trimmed, "%"), 64)
	if err != nil || value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, errutil.Quoted("invalid filter amount ", input)
	}
	if percentage {
		value /= 100
	}
	return value, nil
}

// ParseAngleDegrees converts a CSS angle to degrees.
func ParseAngleDegrees(input string) (float64, error) {
	trimmed := strings.TrimSpace(strings.ToLower(input))
	if trimmed == "0" {
		return 0, nil
	}

	for _, suffix := range []string{"deg", "grad", "rad", "turn"} {
		if !strings.HasSuffix(trimmed, suffix) {
			continue
		}
		number := strings.TrimSpace(strings.TrimSuffix(trimmed, suffix))
		value, err := strconv.ParseFloat(number, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, errutil.Quoted("invalid angle ", input)
		}
		switch suffix {
		case "deg":
			return value, nil
		case "rad":
			return value * 180 / math.Pi, nil
		case "turn":
			return value * 360, nil
		case "grad":
			return value * 0.9, nil
		}
	}

	return 0, errutil.Quoted("invalid angle ", input)
}

func collectFilterDefinitions(root *uinode.Node) (filterDefinitions, error) {
	if !htmlfeatures.Filter {
		return nil, nil
	}
	_, definitions, err := collectFilterDefinitionsAndCount(root)
	return definitions, err
}

func collectFilterDefinitionsAndCount(root *uinode.Node) (int, filterDefinitions, error) {
	var definitions filterDefinitions
	nodeCount, err := collectFilterDefinitionsAndCountInto(root, &definitions)
	if err != nil {
		return 0, nil, err
	}
	return nodeCount, definitions, nil
}

func collectFilterDefinitionsAndCountInto(node *uinode.Node, definitions *filterDefinitions) (int, error) {
	if node == nil {
		return 0, nil
	}
	nodeCount := 1
	if err := collectFilterDefinition(node, definitions); err != nil {
		return 0, err
	}
	for _, child := range node.Children {
		childCount, err := collectFilterDefinitionsAndCountInto(child, definitions)
		if err != nil {
			return 0, err
		}
		nodeCount += childCount
	}
	return nodeCount, nil
}

func collectFilterDefinition(node *uinode.Node, definitions *filterDefinitions) error {
	if !htmlfeatures.Filter || node.Type != uinode.ElementNode || !strings.EqualFold(node.Data, "filter") {
		return nil
	}
	id, ok := node.Attr("id")
	id = strings.TrimSpace(id)
	if !ok || id == "" {
		return nil
	}
	compiled, err := compileFilterDefinition(node)
	if err != nil {
		return err
	}
	if *definitions == nil {
		*definitions = make(filterDefinitions)
	}
	(*definitions)[id] = compiled
	return nil
}

func compileFilterDefinition(node *uinode.Node) ([]Filter, error) {
	filters := make([]Filter, 0, len(node.Children))
	for _, child := range node.Children {
		if child == nil || child.Type != uinode.ElementNode {
			continue
		}
		compiled, err := compileFilterPrimitive(child)
		if err != nil {
			return nil, err
		}
		filters = append(filters, compiled...)
	}
	return filters, nil
}

func compileFilterPrimitive(node *uinode.Node) ([]Filter, error) {
	switch {
	case strings.EqualFold(node.Data, "fegaussianblur"):
		value, err := parseSVGNumberPair(firstAttr(node, "stdDeviation", "stddeviation"))
		if err != nil {
			return nil, err
		}
		return []Filter{{Kind: FilterBlur, Amount: value}}, nil
	case strings.EqualFold(node.Data, "fecolormatrix"):
		return compileColorMatrixPrimitive(node)
	case strings.EqualFold(node.Data, "fecomponenttransfer"):
		filter, err := compileComponentTransferPrimitive(node)
		if err != nil {
			return nil, err
		}
		return []Filter{filter}, nil
	case strings.EqualFold(node.Data, "fedropshadow"):
		shadow, err := compileDropShadowPrimitive(node)
		if err != nil {
			return nil, err
		}
		return []Filter{{Kind: FilterDropShadow, Shadow: shadow}}, nil
	default:
		return nil, errors.New("unsupported svg filter primitive <" + node.Data + ">")
	}
}

func compileColorMatrixPrimitive(node *uinode.Node) ([]Filter, error) {
	typeValue := strings.ToLower(strings.TrimSpace(firstAttr(node, "type")))
	if typeValue == "" || typeValue == "matrix" {
		matrix, err := parseColorMatrixValues(firstAttr(node, "values"))
		if err != nil {
			return nil, err
		}
		return []Filter{{Kind: FilterColorMatrix, Matrix: matrix}}, nil
	}
	if typeValue == "saturate" {
		amount, err := parseSVGNumber(firstAttr(node, "values"))
		if err != nil {
			return nil, err
		}
		return []Filter{{Kind: FilterSaturate, Amount: amount}}, nil
	}
	if typeValue == "huerotate" || typeValue == "hue-rotate" {
		amount, err := parseSVGNumber(firstAttr(node, "values"))
		if err != nil {
			return nil, err
		}
		return []Filter{{Kind: FilterHueRotate, Amount: amount}}, nil
	}
	return nil, errutil.Quoted("unsupported feColorMatrix type ", typeValue)
}

func compileComponentTransferPrimitive(node *uinode.Node) (Filter, error) {
	matrix := identityColorMatrix()
	for _, child := range node.Children {
		if child == nil || child.Type != uinode.ElementNode {
			continue
		}
		channel, ok := componentTransferChannel(child.Data)
		if !ok {
			continue
		}
		typeValue := strings.ToLower(strings.TrimSpace(firstAttr(child, "type")))
		if typeValue == "" || typeValue == "identity" {
			continue
		}
		if typeValue != "linear" {
			return Filter{}, errutil.Quoted("unsupported feComponentTransfer type ", typeValue)
		}
		slope, err := parseSVGNumberOrDefault(firstAttr(child, "slope"), 1)
		if err != nil {
			return Filter{}, err
		}
		intercept, err := parseSVGNumberOrDefault(firstAttr(child, "intercept"), 0)
		if err != nil {
			return Filter{}, err
		}
		for i := channel * 5; i < channel*5+5; i++ {
			matrix[i] = 0
		}
		matrix[channel*5+channel] = slope
		matrix[channel*5+4] = intercept
	}
	return Filter{Kind: FilterColorMatrix, Matrix: matrix}, nil
}

func compileDropShadowPrimitive(node *uinode.Node) (Shadow, error) {
	dx, err := parseSVGNumberOrDefault(firstAttr(node, "dx"), 0)
	if err != nil {
		return Shadow{}, err
	}
	dy, err := parseSVGNumberOrDefault(firstAttr(node, "dy"), 0)
	if err != nil {
		return Shadow{}, err
	}
	stdDeviation, err := parseSVGNumberOrDefault(firstAttr(node, "stdDeviation", "stddeviation"), 0)
	if err != nil {
		return Shadow{}, err
	}
	color, err := parseColorOrDefault(firstAttr(node, "flood-color", "floodcolor"), Color{R: 0, G: 0, B: 0, A: 255})
	if err != nil {
		return Shadow{}, err
	}
	if opacityAttr := firstAttr(node, "flood-opacity", "floodopacity"); strings.TrimSpace(opacityAttr) != "" {
		opacity, err := parseFilterMultiplier(opacityAttr)
		if err != nil {
			return Shadow{}, err
		}
		color.A = uint8(math.Round(opacity * 255))
	}
	return Shadow{
		OffsetX:    LengthPx(dx),
		OffsetY:    LengthPx(dy),
		BlurRadius: LengthPx(stdDeviation),
		Color:      color,
	}, nil
}

// SVG number lists use comma-wsp separators. Write directly into the
// destination so an extra component or an empty comma field is rejected.
func parseSVGNumbers(input string, dst []float64) (int, error) {
	count := 0
	input = strings.Trim(input, " \t\r\n")
	for input != "" {
		if count == len(dst) {
			return 0, errors.New("too many SVG numbers")
		}
		end := 0
		for end < len(input) && input[end] != ',' && !isCSSWhitespace(input[end]) {
			end++
		}
		number, err := parseSVGNumber(input[:end])
		if err != nil {
			return 0, err
		}
		dst[count] = number
		count++
		input = strings.TrimLeft(input[end:], " \t\r\n")
		if len(input) > 0 && input[0] == ',' {
			input = strings.TrimLeft(input[1:], " \t\r\n")
			if input == "" {
				return 0, errors.New("missing SVG number after comma")
			}
		}
	}
	return count, nil
}

func parseColorMatrixValues(input string) ([20]float64, error) {
	var matrix [20]float64
	n, err := parseSVGNumbers(input, matrix[:])
	if err != nil || n != len(matrix) {
		return [20]float64{}, errutil.Quoted("feColorMatrix expects 20 numbers, got ", input)
	}
	return matrix, nil
}

func parseSVGNumberPair(input string) (float64, error) {
	var pair [2]float64
	n, err := parseSVGNumbers(input, pair[:])
	if err != nil {
		return 0, err
	}
	if pair[0] < 0 || pair[1] < 0 {
		return 0, errors.New("negative SVG standard deviation")
	}
	if n < 2 {
		return pair[0], nil
	}
	return pair[0]/2 + pair[1]/2, nil
}

func parseSVGNumberOrDefault(input string, fallback float64) (float64, error) {
	if strings.TrimSpace(input) == "" {
		return fallback, nil
	}
	return parseSVGNumber(input)
}

func parseSVGNumber(input string) (float64, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || strings.ContainsAny(trimmed, "xX_") {
		return 0, errutil.Quoted("invalid svg number ", input)
	}
	value, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsInf(value, 0) || math.IsNaN(value) {
		return 0, errutil.Quoted("invalid svg number ", input)
	}
	return value, nil
}

func parseColorOrDefault(input string, fallback Color) (Color, error) {
	if strings.TrimSpace(input) == "" {
		return fallback, nil
	}
	return ParseColor(input)
}

func firstAttr(node *uinode.Node, names ...string) string {
	for _, name := range names {
		if value, ok := node.Attr(name); ok {
			return value
		}
	}
	return ""
}

func identityColorMatrix() [20]float64 {
	return [20]float64{
		1, 0, 0, 0, 0,
		0, 1, 0, 0, 0,
		0, 0, 1, 0, 0,
		0, 0, 0, 1, 0,
	}
}

func componentTransferChannel(name string) (int, bool) {
	switch strings.ToLower(name) {
	case "fefuncr":
		return 0, true
	case "fefuncg":
		return 1, true
	case "fefuncb":
		return 2, true
	case "fefunca":
		return 3, true
	default:
		return 0, false
	}
}

func cssValuesInto(input string, separator css.ValueSeparator, fields []string) (int, bool) {
	count := 0
	for part := range css.Values(input, separator) {
		if count == len(fields) {
			return count, false
		}
		fields[count] = part
		count++
	}
	return count, true
}

func splitCSSValues(input string, separator css.ValueSeparator) []string {
	if strings.TrimSpace(input) == "" {
		return nil
	}
	parts := make([]string, 0, 4)
	for part := range css.Values(input, separator) {
		parts = append(parts, part)
	}
	return parts
}

// ParseColor parses an absolute CSS color. color-mix() supports the sRGB
// interpolation space. currentcolor requires an element's paint context.
func ParseColor(input string) (Color, error) {
	input = strings.TrimSpace(input)
	hex, ok := strings.CutPrefix(input, "#")
	if !ok {
		if isColorMix(input) {
			mixed, err := parseMixedColor(input, 0)
			if err != nil {
				return Color{}, err
			}
			if mixed.Current != 0 {
				return Color{}, errCSSColor
			}
			return mixed.Color(), nil
		}
		if len(input) >= 4 && strings.EqualFold(input[:4], "rgb(") || len(input) >= 5 && strings.EqualFold(input[:5], "rgba(") {
			return parseFunctionalColor(input)
		}

		switch {
		case strings.EqualFold(input, "black"):
			return Color{R: 0, G: 0, B: 0, A: 255}, nil
		case strings.EqualFold(input, "white"):
			return Color{R: 255, G: 255, B: 255, A: 255}, nil
		case strings.EqualFold(input, "red"):
			return Color{R: 255, G: 0, B: 0, A: 255}, nil
		case strings.EqualFold(input, "green"):
			return Color{R: 0, G: 128, B: 0, A: 255}, nil
		case strings.EqualFold(input, "blue"):
			return Color{R: 0, G: 0, B: 255, A: 255}, nil
		case strings.EqualFold(input, "transparent"):
			return Color{A: 0}, nil
		}

		return Color{}, errutil.Quoted("unsupported color ", input)
	}
	if len(hex) == 3 || len(hex) == 4 {
		value, err := strconv.ParseUint(hex, 16, 16)
		if err != nil {
			return Color{}, err
		}
		a := uint8(255)
		if len(hex) == 4 {
			a = uint8(value&15) * 17
			value >>= 4
		}
		return Color{R: uint8(value>>8) * 17, G: uint8(value>>4&15) * 17, B: uint8(value&15) * 17, A: a}, nil
	}

	if len(hex) == 8 {
		value, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return Color{}, errutil.Wrap("parse color "+strconv.Quote(input)+": ", err)
		}

		return Color{
			R: uint8(value >> 24),
			G: uint8(value >> 16),
			B: uint8(value >> 8),
			A: uint8(value),
		}, nil
	}

	if len(hex) != 6 {
		return Color{}, errutil.Quoted("unsupported hex color ", input)
	}

	value, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return Color{}, errutil.Wrap("parse color "+strconv.Quote(input)+": ", err)
	}

	return Color{
		R: uint8(value >> 16),
		G: uint8(value >> 8),
		B: uint8(value),
		A: 255,
	}, nil
}

func parseFunctionalColor(input string) (Color, error) {
	r, g, b, a, err := parseRGBComponents(input)
	if err != nil {
		return Color{}, err
	}
	return Color{R: uint8(math.Round(r * 255)), G: uint8(math.Round(g * 255)), B: uint8(math.Round(b * 255)), A: uint8(math.Round(a * 255))}, nil
}
