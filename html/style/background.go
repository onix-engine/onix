package style

import (
	"errors"
	"strings"

	"github.com/onix-engine/onix/html/css"
)

// BackgroundLayerCount includes the primary layer, whose image may be none.
func (computed *ComputedStyle) BackgroundLayerCount() int {
	return 1 + len(computed.ExtraBackgroundLayers)
}

// BackgroundLayer returns a borrowed layer. Interned styles must not be mutated.
func (computed *ComputedStyle) BackgroundLayer(index int) *BackgroundLayer {
	if index == 0 {
		return &computed.Background
	}
	return &computed.ExtraBackgroundLayers[index-1]
}

func ensureBackgroundLayerCount(computed *ComputedStyle, count int) {
	for computed.BackgroundLayerCount() < count {
		computed.ExtraBackgroundLayers = append(computed.ExtraBackgroundLayers, initialStyle.Background)
	}
}

var errBackground = errors.New("invalid CSS background")

// Stage a declaration until every layer is valid. The common one-layer case
// needs no temporary lists. Longhands preserve the other properties.
func applyLayerProperty(style *ComputedStyle, property propertyID, raw string, ctx parseContext) error {
	var first BackgroundLayer
	var extra []BackgroundLayer
	color := initialStyle.BackgroundColor
	hasColor := false
	count := 0
	for part := range css.Values(raw, css.Commas) {
		if part == "" || hasColor {
			return errBackground
		}
		layer := initialStyle.Background
		if property == propertyBackground {
			var err error
			color, hasColor, err = parseBackground(part, &layer, ctx)
			if err != nil {
				return err
			}
		} else {
			if count < style.BackgroundLayerCount() {
				layer = *style.BackgroundLayer(count)
			}
			if err := parseLayerField(&layer, property, part, ctx); err != nil {
				return err
			}
		}
		if count == 0 {
			first = layer
		} else {
			extra = append(extra, layer)
		}
		count++
	}
	if count == 0 {
		return errBackground
	}
	if property == propertyObjectPosition {
		if count != 1 {
			return errBackground
		}
		style.ObjectPosX, style.ObjectPosY = first.PosX, first.PosY
		style.ObjectPosXOrigin, style.ObjectPosYOrigin = first.PosXOrigin, first.PosYOrigin
		return nil
	}
	style.Background = first
	if property == propertyBackground {
		style.BackgroundColor, style.ExtraBackgroundLayers = color, extra
	} else if len(extra) > 0 {
		if len(extra) < len(style.ExtraBackgroundLayers) {
			extra = append(extra, style.ExtraBackgroundLayers[len(extra):]...)
		}
		style.ExtraBackgroundLayers = extra
	}
	return nil
}

func parseLayerField(layer *BackgroundLayer, property propertyID, part string, ctx parseContext) (err error) {
	if property == propertyBackgroundImage {
		layer.Image, err = backgroundImage(part)
		return err
	}
	value := strings.ToLower(part)
	switch property {
	case propertyBackgroundOrigin, propertyBackgroundClip:
		if !backgroundBox(value) {
			return errBackground
		}
		if property == propertyBackgroundOrigin {
			layer.Origin = value
		} else {
			layer.Clip = value
		}
	case propertyBackgroundAttachment:
		if !backgroundAttachment(value) {
			return errBackground
		}
		layer.Attachment = value
	default:
		var tokens [4]string
		n, ok := cssValuesInto(value, css.Whitespace, tokens[:])
		if !ok {
			return errBackground
		}
		switch property {
		case propertyBackgroundPosition, propertyObjectPosition:
			layer.PosX, layer.PosY, layer.PosXOrigin, layer.PosYOrigin, err = parseBackgroundPosition(part, tokens[:n], ctx)
		case propertyBackgroundRepeat:
			layer.RepeatX, layer.RepeatY, err = parseBackgroundRepeat(part, tokens[:n])
		case propertyBackgroundSize:
			layer.SizeX, layer.SizeY, err = parseBackgroundSize(part, tokens[:n], ctx)
		}
	}
	return err
}

func backgroundImage(part string) (string, error) {
	if isBackgroundImageFunction(part) {
		return part, nil
	}
	return parseImageURL(part)
}

func backgroundBox(value string) bool {
	return value == "border-box" || value == "padding-box" || value == "content-box"
}

func backgroundAttachment(value string) bool {
	return value == "scroll" || value == "fixed" || value == "local"
}

// Parse the slash-delimited size and the position directly from the original
// tokens. Only the last layer may include a color, in any component order.
func parseBackground(input string, layer *BackgroundLayer, ctx parseContext) (Value, bool, error) {
	var position [4]string
	var size, repeat [2]string
	var np, ns, nr, boxes int
	var image, attachment, slash, hasColor bool
	color := initialStyle.BackgroundColor
	for part := range css.Values(input, css.WhitespaceOrSlash) {
		value := strings.ToLower(part)
		switch {
		case value == "/":
			if slash || np == 0 {
				return Value{}, false, errBackground
			}
			slash = true
		case value == "none" || strings.HasPrefix(value, "url(") || strings.Contains(value, "gradient("):
			if image {
				return Value{}, false, errBackground
			}
			var err error
			layer.Image, err = backgroundImage(part)
			if err != nil {
				return Value{}, false, err
			}
			image = true
		case value == "repeat" || value == "no-repeat" || value == "repeat-x" || value == "repeat-y":
			if nr == len(repeat) {
				return Value{}, false, errBackground
			}
			repeat[nr] = value
			nr++
		case backgroundAttachment(value):
			if attachment {
				return Value{}, false, errBackground
			}
			attachment, layer.Attachment = true, value
		case backgroundBox(value):
			if boxes == 2 {
				return Value{}, false, errBackground
			}
			if boxes == 0 {
				layer.Origin = value
			}
			layer.Clip = value
			boxes++
		case isBackgroundKeyword(value) || value == "auto" || value == "cover" || value == "contain" ||
			strings.ContainsAny(value[:1], "+-.0123456789") || strings.HasPrefix(value, "calc("):
			if slash {
				if ns == len(size) {
					return Value{}, false, errBackground
				}
				size[ns] = value
				ns++
			} else {
				if np == len(position) {
					return Value{}, false, errBackground
				}
				position[np] = value
				np++
			}
		default:
			if hasColor {
				return Value{}, false, errBackground
			}
			var err error
			color, err = parseColorValue(part)
			if err != nil {
				return Value{}, false, err
			}
			hasColor = true
		}
	}
	var err error
	if np > 0 {
		layer.PosX, layer.PosY, layer.PosXOrigin, layer.PosYOrigin, err = parseBackgroundPosition(input, position[:np], ctx)
	}
	if err == nil && slash {
		layer.SizeX, layer.SizeY, err = parseBackgroundSize(input, size[:ns], ctx)
	}
	if err == nil && nr > 0 {
		layer.RepeatX, layer.RepeatY, err = parseBackgroundRepeat(input, repeat[:nr])
	}
	return color, hasColor, err
}
