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
	entry.wide = classifyWideKeyword(raw)
	if entry.wide != wideNone {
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
