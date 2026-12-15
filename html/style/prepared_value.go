package style

import (
	"strings"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/internal/htmlfeatures"
)

type preparedValue struct {
	motion *motionInputs
	value  Value
}

// Validate each declaration once. Cache a computed value only when it is
// independent of its element's font, viewport and filter definitions.
func prepareDeclaration(name, raw string, important bool) (preparedDeclaration, bool) {
	order := lookupCascadeProperty(name)
	entry := preparedDeclaration{order: order, value: raw, important: important}
	id := order.id
	if id == propertyInvalid || raw == "" || !htmlfeatures.Motion && (id.isTransition() || id.isAnimation()) {
		return entry, false
	}
	if isCSSWideKeyword(raw) {
		return entry, true
	}
	ctx := parseContext{FontSize: 16, ParentFontSize: 16, RootFontSize: 16}
	computed := defaultStyle(nil)
	err := applyProperty(&computed, id, raw, nil, ctx)
	if err != nil {
		// SVG filters resolve against the document at cascade time.
		return entry, id == propertyFilter && strings.Contains(strings.ToLower(raw), "url(")
	}
	if id.isTransition() || id.isAnimation() {
		inputs := computed.motion.motionInputs
		entry.parsed = &preparedValue{motion: &inputs}
		return entry, true
	}
	switch id {
	case propertyMargin, propertyPadding, propertyBorderRadius, propertyGap:
		// A single fixed argument completely describes these shorthands.
		// Keep the original declaration and its cascade position intact.
		if strings.ContainsAny(raw, " \t\r\n\f/(") || relativeLength(raw) {
			return entry, true
		}
		var value Value
		switch id {
		case propertyMargin:
			value = computed.Margin.Top
		case propertyPadding:
			value = computed.Padding.Top
		case propertyBorderRadius:
			value = computed.BorderRadius.TopLeft.Horizontal
		case propertyGap:
			value = computed.RowGap
		}
		entry.parsed = &preparedValue{value: value}
		return entry, true
	case propertyBackground:
		// A single color resets the other background layers.
		if computed.Background == initialStyle.Background && len(computed.ExtraBackgroundLayers) == 0 {
			entry.parsed = &preparedValue{value: computed.BackgroundColor}
		}
		return entry, true
	case propertyFontSize:
		// Percentages, font-relative units and expressions resolve against the parent.
		if raw != "0" && !strings.HasSuffix(strings.ToLower(raw), "px") {
			return entry, true
		}
	case propertyMarginTop, propertyMarginRight, propertyMarginBottom, propertyMarginLeft,
		propertyPaddingTop, propertyPaddingRight, propertyPaddingBottom, propertyPaddingLeft,
		propertyBorderTopWidth, propertyBorderRightWidth, propertyBorderBottomWidth, propertyBorderLeftWidth,
		propertyWidth, propertyHeight, propertyMinWidth, propertyMinHeight, propertyMaxWidth, propertyMaxHeight,
		propertyTop, propertyRight, propertyBottom, propertyLeft, propertyFlexBasis, propertyRowGap, propertyColumnGap,
		propertyTextIndent, propertyLetterSpacing, propertyTabSize, propertyScrollbarWidth:
		if strings.Contains(raw, "(") || relativeLength(raw) {
			return entry, true
		}
	}
	if field := compiledValueField(&computed, id); field != nil {
		entry.parsed = &preparedValue{value: *field}
	}
	return entry, true
}

func relativeLength(raw string) bool {
	value := strings.ToLower(raw)
	return strings.HasSuffix(value, "em") || strings.HasSuffix(value, "vw") || strings.HasSuffix(value, "vh")
}

// PrecompileConstants prepares scalar declarations for serialization. Keep the
// source for CSSOM and for values that require an element or viewport.
func PrecompileConstants(sheet *css.Stylesheet) {
	for _, rule := range sheet.Rules {
		for i := range rule.Declarations {
			d := &rule.Declarations[i]
			d.Constant = nil
			entry, ok := prepareDeclaration(d.Property, d.Value, d.Important)
			if !ok || entry.parsed == nil || entry.parsed.motion != nil {
				continue
			}
			v := entry.parsed.value
			c := css.Constant{Kind: uint8(v.Kind)}
			switch v.Kind {
			case ValueKeyword:
				c.Keyword = v.Keyword
			case ValueLengthPx:
				c.Magnitude = v.LengthPx
			case ValueLengthPercent:
				c.Magnitude = v.Percent
			case ValueNumber:
				c.Magnitude = v.Number
			case ValueColor:
				// color-mix() can still reference the element's currentColor.
				if v.Keyword != "" {
					continue
				}
				c.Color = [4]byte{v.Color.R, v.Color.G, v.Color.B, v.Color.A}
			case ValueAuto:
			default:
				continue
			}
			d.Constant = &c
		}
	}
}

func unpackConstant(c *css.Constant) (Value, bool) {
	switch ValueKind(c.Kind) {
	case ValueKeyword:
		return Keyword(c.Keyword), true
	case ValueLengthPx:
		return LengthPx(c.Magnitude), true
	case ValueLengthPercent:
		return LengthPercent(c.Magnitude), true
	case ValueNumber:
		return Number(c.Magnitude), true
	case ValueColor:
		return ColorValue(Color{c.Color[0], c.Color[1], c.Color[2], c.Color[3]}), true
	case ValueAuto:
		return Auto(), true
	}
	return Value{}, false
}

// These longhands each accept one keyword and write one computed Value.
var propertyKeywords = [propertyCount][]string{
	propertyBorderTopStyle:     {"none", "solid"},
	propertyBorderRightStyle:   {"none", "solid"},
	propertyBorderBottomStyle:  {"none", "solid"},
	propertyBorderLeftStyle:    {"none", "solid"},
	propertyDisplay:            {"none", "contents", "block", "inline", "inline-block", "flow-root", "flex", "inline-flex", "grid", "inline-grid", "list-item", "table", "inline-table", "table-caption", "table-column", "table-column-group", "table-row", "table-row-group", "table-header-group", "table-footer-group", "table-cell"},
	propertyFloat:              {"none", "left", "right"},
	propertyClear:              {"none", "left", "right", "both"},
	propertyTableLayout:        {"auto", "fixed"},
	propertyVerticalAlign:      {"baseline", "top", "middle", "bottom"},
	propertyListStyleType:      {"disc", "circle", "square", "decimal", "decimal-leading-zero", "lower-alpha", "upper-alpha", "lower-latin", "upper-latin", "lower-roman", "upper-roman", "none"},
	propertyVisibility:         {"visible", "hidden", "collapse"},
	propertyAppearance:         {"auto", "none"},
	propertyBoxSizing:          {"content-box", "border-box"},
	propertyFlexDirection:      {"row", "row-reverse", "column", "column-reverse"},
	propertyFlexWrap:           {"nowrap", "wrap", "wrap-reverse"},
	propertyJustifyContent:     {"flex-start", "flex-end", "start", "end", "center", "space-between", "space-around", "space-evenly"},
	propertyJustifyItems:       {"stretch", "start", "end", "center"},
	propertyJustifySelf:        {"auto", "stretch", "start", "end", "center"},
	propertyAlignItems:         {"stretch", "flex-start", "flex-end", "start", "end", "center", "baseline"},
	propertyAlignSelf:          {"auto", "stretch", "flex-start", "flex-end", "start", "end", "center", "baseline"},
	propertyAlignContent:       {"stretch", "flex-start", "flex-end", "start", "end", "center", "space-between", "space-around", "space-evenly"},
	propertyContainerType:      {"normal", "inline-size", "size"},
	propertyOverflowX:          {"visible", "hidden", "clip", "auto", "scroll"},
	propertyOverflowY:          {"visible", "hidden", "clip", "auto", "scroll"},
	propertyTextAlign:          {"left", "right", "center"},
	propertyTextDecorationLine: {"none", "line-through"},
	propertyWordBreak:          {"normal", "break-all", "keep-all"},
	propertyOverflowWrap:       {"normal", "break-word", "anywhere"},
	propertyWordWrap:           {"normal", "break-word", "anywhere"},
	propertyTextOverflow:       {"clip", "ellipsis"},
	propertyTextBoxTrim:        {"none", "trim-start", "trim-end", "trim-both"},
	propertyWhiteSpace:         {"normal", "nowrap", "pre", "pre-wrap", "pre-line"},
	propertyObjectFit:          {"fill", "contain", "cover", "none", "scale-down"},
}

func compiledValueField(computed *ComputedStyle, property propertyID) *Value {
	switch property {
	case propertyFontSize:
		return &computed.FontSize
	case propertyFontWeight:
		return &computed.FontWeight
	case propertyBackgroundColor:
		return &computed.BackgroundColor
	case propertyMarginTop:
		return &computed.Margin.Top
	case propertyPaddingTop:
		return &computed.Padding.Top
	case propertyBorderTopWidth:
		return &computed.BorderWidth.Top
	case propertyBorderTopColor:
		return &computed.BorderColor.Top
	case propertyBorderTopStyle:
		return &computed.BorderStyle.Top
	case propertyMarginRight:
		return &computed.Margin.Right
	case propertyPaddingRight:
		return &computed.Padding.Right
	case propertyBorderRightWidth:
		return &computed.BorderWidth.Right
	case propertyBorderRightColor:
		return &computed.BorderColor.Right
	case propertyBorderRightStyle:
		return &computed.BorderStyle.Right
	case propertyMarginBottom:
		return &computed.Margin.Bottom
	case propertyPaddingBottom:
		return &computed.Padding.Bottom
	case propertyBorderBottomWidth:
		return &computed.BorderWidth.Bottom
	case propertyBorderBottomColor:
		return &computed.BorderColor.Bottom
	case propertyBorderBottomStyle:
		return &computed.BorderStyle.Bottom
	case propertyMarginLeft:
		return &computed.Margin.Left
	case propertyPaddingLeft:
		return &computed.Padding.Left
	case propertyBorderLeftWidth:
		return &computed.BorderWidth.Left
	case propertyBorderLeftColor:
		return &computed.BorderColor.Left
	case propertyBorderLeftStyle:
		return &computed.BorderStyle.Left
	case propertyDisplay:
		return &computed.Display
	case propertyTableLayout:
		return &computed.TableLayout
	case propertyVerticalAlign:
		return &computed.VerticalAlign
	case propertyAppearance:
		return &computed.Appearance
	case propertyVisibility:
		return &computed.Visibility
	case propertyPointerEvents:
		return &computed.PointerEvents
	case propertyBoxSizing:
		return &computed.BoxSizing
	case propertyWidth:
		return &computed.Width
	case propertyHeight:
		return &computed.Height
	case propertyMinWidth:
		return &computed.MinWidth
	case propertyMinHeight:
		return &computed.MinHeight
	case propertyMaxWidth:
		return &computed.MaxWidth
	case propertyMaxHeight:
		return &computed.MaxHeight
	case propertyTop:
		return &computed.Top
	case propertyRight:
		return &computed.Right
	case propertyBottom:
		return &computed.Bottom
	case propertyLeft:
		return &computed.Left
	case propertyPosition:
		return &computed.Position
	case propertyFloat:
		return &computed.Float
	case propertyClear:
		return &computed.Clear
	case propertyZIndex:
		return &computed.ZIndex
	case propertyOpacity:
		return &computed.Opacity
	case propertyFlexDirection:
		return &computed.FlexDirection
	case propertyFlexWrap:
		return &computed.FlexWrap
	case propertyFlexGrow:
		return &computed.FlexGrow
	case propertyFlexShrink:
		return &computed.FlexShrink
	case propertyFlexBasis:
		return &computed.FlexBasis
	case propertyRowGap:
		return &computed.RowGap
	case propertyColumnGap:
		return &computed.ColumnGap
	case propertyOrder:
		return &computed.Order
	case propertyJustifyContent:
		return &computed.JustifyContent
	case propertyJustifyItems:
		return &computed.JustifyItems
	case propertyJustifySelf:
		return &computed.JustifySelf
	case propertyAlignItems:
		return &computed.AlignItems
	case propertyAlignSelf:
		return &computed.AlignSelf
	case propertyAlignContent:
		return &computed.AlignContent
	case propertyColor:
		return &computed.Color
	case propertyPlaceholderColor:
		return &computed.PlaceholderColor
	case propertyFontFamily:
		return &computed.FontFamily
	case propertyTextAlign:
		return &computed.TextAlign
	case propertyTextBoxTrim:
		return &computed.TextBoxTrim
	case propertyTextBoxEdge:
		return &computed.TextBoxEdge
	case propertyTextDecorationLine:
		return &computed.TextDecorationLine
	case propertyTextIndent:
		return &computed.TextIndent
	case propertyLetterSpacing:
		return &computed.LetterSpacing
	case propertyTabSize:
		return &computed.TabSize
	case propertyWhiteSpace:
		return &computed.WhiteSpace
	case propertyWordBreak:
		return &computed.WordBreak
	case propertyOverflowWrap, propertyWordWrap:
		return &computed.OverflowWrap
	case propertyTextOverflow:
		return &computed.TextOverflow
	case propertyListStyleType:
		return &computed.ListStyleType
	case propertyOverflowX:
		return &computed.OverflowX
	case propertyOverflowY:
		return &computed.OverflowY
	case propertyScrollbarWidth:
		return &computed.ScrollbarWidth
	case propertyContainerType:
		return &computed.ContainerType
	case propertyObjectFit:
		return &computed.ObjectFit
	}
	return nil
}
