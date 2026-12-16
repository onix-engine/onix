package style

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/onix-engine/onix/html/css"
	"github.com/onix-engine/onix/internal/errutil"
)

type transformValue struct {
	TranslateX                       Value
	TranslateY                       Value
	Rotation                         float64
	ScaleX, ScaleY                   float64
	SkewX                            float64
	TranslateCrossX, TranslateCrossY float64
}

func parseTransform(input string, ctx parseContext) (transformValue, error) {
	trimmed := strings.TrimSpace(input)
	result := transformValue{TranslateX: LengthPx(0), TranslateY: LengthPx(0), ScaleX: 1, ScaleY: 1}
	if strings.EqualFold(trimmed, "none") {
		return result, nil
	}
	if trimmed == "" {
		return result, errutil.Quoted("unsupported transform ", input)
	}
	a, b, c, d := float64(1), float64(0), float64(0), float64(1)
	decompose := false
	for offset := 0; offset < len(trimmed); {
		for offset < len(trimmed) && isCSSWhitespace(trimmed[offset]) {
			offset++
		}
		if offset == len(trimmed) {
			break
		}
		open := strings.IndexByte(trimmed[offset:], '(')
		if open < 0 {
			return result, errutil.Quoted("unsupported transform ", input)
		}
		open += offset
		name := strings.TrimSpace(trimmed[offset:open])
		close := transformFunctionEnd(trimmed, open)
		if close < 0 {
			return result, errutil.Quoted("unsupported transform ", input)
		}
		args := trimmed[open+1 : close]
		switch {
		case strings.EqualFold(name, "rotate"):
			rotation, err := ParseAngleDegrees(strings.TrimSpace(args))
			if err != nil {
				return result, err
			}
			decompose = decompose || result.ScaleX != result.ScaleY
			sn, cs := math.Sincos(rotation * math.Pi / 180)
			a, b, c, d = a*cs+c*sn, b*cs+d*sn, c*cs-a*sn, d*cs-b*sn
			if math.IsNaN(rotation) || math.IsInf(rotation, 0) {
				return result, errutil.Quoted("invalid rotation ", args)
			}
			result.Rotation += rotation
		case strings.EqualFold(name, "translatex"), strings.EqualFold(name, "translatey"), strings.EqualFold(name, "translate"):
			var values [2]string
			count, ok := cssValuesInto(args, css.Commas, values[:])
			isTranslate := strings.EqualFold(name, "translate")
			if !ok || count == 0 || !isTranslate && count != 1 {
				return result, errors.New("invalid " + name + " arguments " + strconv.Quote(args))
			}
			x, err := parseLength(values[0], ctx)
			if err != nil {
				return result, err
			}
			y := LengthPx(0)
			if strings.EqualFold(name, "translatey") {
				y, x = x, LengthPx(0)
			} else if isTranslate && count == 2 {
				y, err = parseLength(values[1], ctx)
				if err != nil {
					return result, err
				}
			}
			// Compose in authored order: an earlier rotation/scale also acts on a later translation.
			result.TranslateX = addTransformLengths(result.TranslateX, x, a, stylePixelLength(y), c)
			result.TranslateY = addTransformLengths(result.TranslateY, y, d, stylePixelLength(x), b)
			result.TranslateCrossX += y.Percent * c
			result.TranslateCrossY += x.Percent * b
		case strings.EqualFold(name, "scale"), strings.EqualFold(name, "scalex"), strings.EqualFold(name, "scaley"):
			var values [2]string
			count, ok := cssValuesInto(args, css.Commas, values[:])
			isScale := strings.EqualFold(name, "scale")
			if !ok || count == 0 || !isScale && count != 1 {
				return result, errutil.Quoted("invalid scale ", input)
			}
			x, err := parseScale(values[0])
			if err != nil {
				return result, err
			}
			y := x
			if count == 2 {
				y, err = parseScale(values[1])
				if err != nil {
					return result, err
				}
			}
			if isScale || strings.EqualFold(name, "scalex") {
				result.ScaleX *= x
				a, b = a*x, b*x
			}
			if isScale || strings.EqualFold(name, "scaley") {
				result.ScaleY *= y
				c, d = c*y, d*y
			}
		default:
			return result, errutil.Quoted("unsupported transform ", input)
		}
		offset = close + 1
	}
	if decompose {
		sx := math.Hypot(a, b)
		determinant := a*d - b*c
		if sx == 0 || determinant == 0 {
			return result, errutil.Quoted("singular composed transform ", input)
		}
		rotation := math.Atan2(b, a) * 180 / math.Pi
		result.Rotation = rotation + 360*math.Round((result.Rotation-rotation)/360)
		result.ScaleX, result.ScaleY = sx, determinant/sx
		result.SkewX = math.Atan((a*c+b*d)/determinant) * 180 / math.Pi
	}
	return result, nil
}

func stylePixelLength(value Value) Value { return LengthPx(value.LengthPx) }

func transformFunctionEnd(input string, open int) int {
	depth := 0
	for index := open; index < len(input); index++ {
		switch input[index] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

func isCSSWhitespace(value byte) bool {
	switch value {
	case ' ', '\t', '\n', '\r', '\f':
		return true
	default:
		return false
	}
}

func parseCSSTime(input string) (float64, bool, error) {
	trimmed := strings.ToLower(strings.TrimSpace(input))
	if len(trimmed) == 0 {
		return 0, false, nil
	}
	start := 0
	if trimmed[0] == '-' || trimmed[0] == '+' {
		start++
	}
	if start == len(trimmed) || !(trimmed[start] >= '0' && trimmed[start] <= '9' || trimmed[start] == '.') {
		return 0, false, nil
	}
	unit := ""
	switch {
	case strings.HasSuffix(trimmed, "ms"):
		unit = "ms"
	case strings.HasSuffix(trimmed, "s"):
		unit = "s"
	default:
		return 0, false, nil
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(trimmed, unit)), 64)
	if err != nil {
		return 0, true, errutil.Quoted("invalid transition time ", input)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, true, errutil.Quoted("invalid transition time ", input)
	}
	if unit == "ms" {
		value /= 1000
	}
	return value, true, nil
}

func parseScale(input string) (float64, error) {
	value := strings.TrimSpace(input)
	percent := strings.HasSuffix(value, "%")
	number, err := strconv.ParseFloat(strings.TrimSuffix(value, "%"), 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, errutil.Quoted("invalid scale ", input)
	}
	if percent {
		number /= 100
	}
	return number, nil
}

func addTransformLengths(base, x Value, cx float64, y Value, cy float64) Value {
	px, percent := base.LengthPx, base.Percent
	if x.Kind == ValueLengthPx || x.Kind == ValueLengthCalc {
		px += x.LengthPx * cx
	}
	if x.Kind == ValueLengthPercent || x.Kind == ValueLengthCalc {
		percent += x.Percent * cx
	}
	if y.Kind == ValueLengthPx || y.Kind == ValueLengthCalc {
		px += y.LengthPx * cy
	}
	if y.Kind == ValueLengthPercent || y.Kind == ValueLengthCalc {
		percent += y.Percent * cy
	}
	if percent == 0 {
		return LengthPx(px)
	}
	if px == 0 {
		return LengthPercent(percent)
	}
	return LengthCalc(px, percent)
}

func parseTransformOrigin(input string, ctx parseContext) (Value, Value, error) {
	var fields [2]string
	count, ok := cssValuesInto(input, css.Whitespace, fields[:])
	if !ok || count == 0 {
		return Value{}, Value{}, errutil.Quoted("invalid transform-origin ", input)
	}
	x, y := strings.ToLower(fields[0]), "center"
	if count == 2 {
		y = strings.ToLower(fields[1])
	}
	if x == "top" || x == "bottom" || y == "left" || y == "right" {
		x, y = y, x
	}
	resolve := func(raw string, vertical bool) (Value, error) {
		switch strings.ToLower(raw) {
		case "center":
			return LengthPercent(.5), nil
		case "left":
			if !vertical {
				return LengthPercent(0), nil
			}
		case "right":
			if !vertical {
				return LengthPercent(1), nil
			}
		case "top":
			if vertical {
				return LengthPercent(0), nil
			}
		case "bottom":
			if vertical {
				return LengthPercent(1), nil
			}
		default:
			return parseLength(raw, ctx)
		}
		return Value{}, errutil.Quoted("invalid transform-origin ", input)
	}
	xv, err := resolve(x, false)
	if err != nil {
		return Value{}, Value{}, err
	}
	yv, err := resolve(y, true)
	return xv, yv, err
}
