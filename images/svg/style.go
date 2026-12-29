package svg

import (
	"encoding/xml"
	"image/color"
	"math"
	"strings"
	"unicode"

	"github.com/onix-engine/onix/internal/hexcolor"
)

type paintKind int

const (
	paintUnset paintKind = iota
	paintNone
	paintColor
	paintCurrentColor
	paintReference
)

type paint struct {
	reference string
	kind      paintKind
	color     color.NRGBA
}

type strokeLineCap uint8

const (
	strokeLineCapButt strokeLineCap = iota
	strokeLineCapRound
	strokeLineCapSquare
)

type strokeLineJoin uint8

const (
	strokeLineJoinMiter strokeLineJoin = iota
	strokeLineJoinRound
	strokeLineJoinBevel
)

type computedStyle struct {
	fill             paint
	stroke           paint
	strokeWidth      float64
	strokeMiterLimit float64
	fillOpacity      float64
	strokeOpacity    float64
	color            color.NRGBA
	strokeLineCap    strokeLineCap
	strokeLineJoin   strokeLineJoin
	hidden           bool
}

func defaultStyle() computedStyle {
	return computedStyle{
		fill:             paint{kind: paintColor, color: color.NRGBA{A: 255}},
		stroke:           paint{kind: paintNone},
		color:            color.NRGBA{A: 255},
		strokeWidth:      1,
		strokeMiterLimit: 4,
		fillOpacity:      1,
		strokeOpacity:    1,
	}
}

type stylePatch struct {
	stroke              paint
	fill                paint
	strokeMiterLimit    float64
	strokeOpacity       float64
	fillOpacity         float64
	opacity             float64
	strokeWidth         float64
	color               color.NRGBA
	strokeLineCap       strokeLineCap
	opacitySet          bool
	strokeWidthSet      bool
	strokeLineCapSet    bool
	strokeLineJoin      strokeLineJoin
	strokeLineJoinSet   bool
	colorSet            bool
	strokeMiterLimitSet bool
	strokeSet           bool
	fillOpacitySet      bool
	fillSet             bool
	strokeOpacitySet    bool
	hidden              bool
	hiddenSet           bool
}

func (p stylePatch) apply(base computedStyle) computedStyle {
	if p.fillSet {
		base.fill = p.fill
	}
	if p.strokeSet {
		base.stroke = p.stroke
	}
	if p.colorSet {
		base.color = p.color
	}
	if p.strokeWidthSet {
		base.strokeWidth = p.strokeWidth
	}
	if p.strokeMiterLimitSet {
		base.strokeMiterLimit = p.strokeMiterLimit
	}
	if p.strokeLineCapSet {
		base.strokeLineCap = p.strokeLineCap
	}
	if p.strokeLineJoinSet {
		base.strokeLineJoin = p.strokeLineJoin
	}
	if p.fillOpacitySet {
		base.fillOpacity = p.fillOpacity
	}
	if p.strokeOpacitySet {
		base.strokeOpacity = p.strokeOpacity
	}
	if p.hiddenSet {
		base.hidden = p.hidden
	}
	return base
}

func (p stylePatch) opacityValue() float64 {
	if p.opacitySet {
		return p.opacity
	}
	return 1
}

func parseStylePatch(attrs []xml.Attr) stylePatch {
	var patch stylePatch
	var inline string
	for _, attr := range attrs {
		if localName(attr.Name) == "style" {
			inline = attr.Value
			continue
		}
		patch.applyProperty(localName(attr.Name), attr.Value)
	}
	if inline != "" {
		for property := range strings.SplitSeq(inline, ";") {
			key, value, ok := strings.Cut(property, ":")
			if !ok {
				continue
			}
			patch.applyProperty(strings.TrimSpace(key), strings.TrimSpace(value))
		}
	}
	return patch
}

func (p *stylePatch) applyProperty(name, raw string) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return
	}
	switch name {
	case "fill":
		if paint, ok := parsePaint(value); ok {
			p.fill = paint
			p.fillSet = true
		}
	case "stroke":
		if paint, ok := parsePaint(value); ok {
			p.stroke = paint
			p.strokeSet = true
		}
	case "color":
		if clr, ok := parseColor(value); ok {
			p.color = clr
			p.colorSet = true
		}
	case "stroke-width":
		p.strokeWidth = math.Max(0, parseLength(value, 1))
		p.strokeWidthSet = true
	case "stroke-miterlimit":
		p.strokeMiterLimit = math.Max(1, parseLength(value, 4))
		p.strokeMiterLimitSet = true
	case "stroke-linecap":
		switch strings.ToLower(value) {
		case "butt":
			p.strokeLineCap = strokeLineCapButt
		case "round":
			p.strokeLineCap = strokeLineCapRound
		case "square":
			p.strokeLineCap = strokeLineCapSquare
		default:
			return
		}
		p.strokeLineCapSet = true
	case "stroke-linejoin":
		switch strings.ToLower(value) {
		case "miter":
			p.strokeLineJoin = strokeLineJoinMiter
		case "round":
			p.strokeLineJoin = strokeLineJoinRound
		case "bevel":
			p.strokeLineJoin = strokeLineJoinBevel
		default:
			return
		}
		p.strokeLineJoinSet = true
	case "opacity":
		p.opacity = clamp01(parseLength(value, 1))
		p.opacitySet = true
	case "fill-opacity":
		p.fillOpacity = clamp01(parseLength(value, 1))
		p.fillOpacitySet = true
	case "stroke-opacity":
		p.strokeOpacity = clamp01(parseLength(value, 1))
		p.strokeOpacitySet = true
	case "display":
		p.hidden = value == "none"
		p.hiddenSet = true
	case "visibility":
		p.hidden = value == "hidden" || value == "collapse"
		p.hiddenSet = true
	}
}

func parsePaint(raw string) (paint, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return paint{}, false
	}
	// A paint server reference is resolved against the document gradients when
	// the shape is painted; an unknown reference paints nothing. Only url(#...)
	// is a reference, because a bare "#f00" is a hex color.
	if strings.HasPrefix(value, "url(") {
		if reference := localURLReference(value); reference != "" {
			return paint{kind: paintReference, reference: reference}, true
		}
		return paint{kind: paintNone}, true
	}
	switch {
	case strings.EqualFold(value, "none"):
		return paint{kind: paintNone}, true
	case strings.EqualFold(value, "currentcolor"):
		return paint{kind: paintCurrentColor}, true
	}
	clr, ok := parseColor(value)
	if !ok {
		return paint{}, false
	}
	return paint{kind: paintColor, color: clr}, true
}

func parseColor(raw string) (color.NRGBA, bool) {
	value := strings.TrimSpace(raw)
	if digits, ok := strings.CutPrefix(value, "#"); ok {
		return hexcolor.Parse(digits)
	}
	if strings.HasSuffix(value, ")") {
		if len(value) > 4 && strings.EqualFold(value[:4], "rgb(") {
			return parseFunctionalColor(value[4 : len(value)-1])
		}
		if len(value) > 5 && strings.EqualFold(value[:5], "rgba(") {
			return parseFunctionalColor(value[5 : len(value)-1])
		}
	}
	clr, ok := namedColors[strings.ToLower(value)]
	return clr, ok
}

func parseFunctionalColor(raw string) (color.NRGBA, bool) {
	channels := [4]uint8{0, 0, 0, 255}
	n := 0
	for part := range strings.FieldsFuncSeq(raw, func(r rune) bool {
		return r == ',' || r == '/' || unicode.IsSpace(r)
	}) {
		if n == len(channels) {
			return color.NRGBA{}, false
		}
		channel, ok := parseColorChannel(part, n == 3)
		if !ok {
			return color.NRGBA{}, false
		}
		channels[n] = channel
		n++
	}
	if n < 3 {
		return color.NRGBA{}, false
	}
	return color.NRGBA{R: channels[0], G: channels[1], B: channels[2], A: channels[3]}, true
}

func parseAlphaComponent(raw string) (uint8, bool) {
	return parseColorChannel(strings.TrimSpace(raw), true)
}

func parseColorChannel(value string, alpha bool) (uint8, bool) {
	raw, percent := strings.CutSuffix(value, "%")
	number, err := parseFloat(raw)
	if err != nil {
		return 0, false
	}
	if percent {
		number = number / 100 * 255
	} else if alpha && number <= 1 {
		number *= 255
	}
	return uint8(math.Round(min(255, max(0, number)))), true
}

func multiplyAlpha(clr color.NRGBA, opacity float64) color.NRGBA {
	clr.A = uint8(math.Round(float64(clr.A) * clamp01(opacity)))
	return clr
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

var namedColors = map[string]color.NRGBA{
	"black":       {A: 255},
	"silver":      {R: 192, G: 192, B: 192, A: 255},
	"gray":        {R: 128, G: 128, B: 128, A: 255},
	"white":       {R: 255, G: 255, B: 255, A: 255},
	"maroon":      {R: 128, A: 255},
	"red":         {R: 255, A: 255},
	"purple":      {R: 128, B: 128, A: 255},
	"fuchsia":     {R: 255, B: 255, A: 255},
	"green":       {G: 128, A: 255},
	"lime":        {G: 255, A: 255},
	"olive":       {R: 128, G: 128, A: 255},
	"yellow":      {R: 255, G: 255, A: 255},
	"navy":        {B: 128, A: 255},
	"blue":        {B: 255, A: 255},
	"teal":        {G: 128, B: 128, A: 255},
	"aqua":        {G: 255, B: 255, A: 255},
	"transparent": {},
	"orange":      {R: 255, G: 165, A: 255},
	"pink":        {R: 255, G: 192, B: 203, A: 255},
	"brown":       {R: 165, G: 42, B: 42, A: 255},
	"cyan":        {G: 255, B: 255, A: 255},
	"magenta":     {R: 255, B: 255, A: 255},
}
