package style

import (
	"strconv"
	"strings"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/internal/errutil"
)

// applyFontShorthand returns the line-height token for resolution after font-size.
func applyFontShorthand(computed *ComputedStyle, raw string, ctx parseContext) (string, error) {
	weight := Number(400)
	fontStyle := FontNormal
	var size Value
	var line string
	var names [4]string
	family := names[:0]
	weightSeen := false
	for token := range css.Values(strings.TrimSpace(raw), css.Whitespace) {
		if line != "" {
			family = append(family, token)
			continue
		}
		part := strings.ToLower(token)
		if part == "normal" {
			continue
		}
		if (part == "italic" || part == "oblique") && fontStyle == FontNormal {
			fontStyle = fontStyleKeyword(part)
			continue
		}
		candidate, height, hasSlash := strings.Cut(part, "/")
		if !hasSlash && !weightSeen && (part == "bold" || part != "0" && endsInDigit(part)) {
			if value, err := parseFontWeight(part); err == nil {
				weight, weightSeen = value, true
				continue
			}
		}
		var err error
		size, err = parseFontSize(candidate, ctx)
		if err != nil || size.Kind != ValueLengthPx {
			break
		}
		line = height
		if line == "" {
			line = "normal"
		}
	}
	name := strings.Trim(strings.TrimSpace(strings.Join(family, " ")), `"'`)
	if name == "" {
		return "", errutil.Quoted("invalid font shorthand ", raw)
	}
	computed.FontStyle, computed.FontWeight = fontStyle, weight
	computed.FontSize, computed.FontFamily = size, Keyword(name)
	return line, nil
}

func applyLineHeight(computed *ComputedStyle, raw string, ctx parseContext) error {
	input := strings.TrimSpace(strings.ToLower(raw))
	ctx.FontSize = computed.FontSize.LengthPx
	if input == "normal" {
		computed.LineHeight = LengthPx(ctx.FontSize * 1.2)
		computed.LineHeightNormal = true
		return nil
	}
	// Unitless multipliers are common. Avoid constructing a failed length parse.
	if !endsInDigit(input) {
		if value, err := parseLength(input, ctx); err == nil {
			computed.LineHeight = LengthPx(ResolveLength(value, ctx.FontSize))
			computed.LineHeightNormal = false
			return nil
		}
	}
	multiplier, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return errutil.Quoted("invalid line-height ", raw)
	}
	computed.LineHeight = LengthPx(ctx.FontSize * multiplier)
	computed.LineHeightNormal = false
	return nil
}

func endsInDigit(s string) bool {
	return len(s) != 0 && s[len(s)-1] >= '0' && s[len(s)-1] <= '9'
}
