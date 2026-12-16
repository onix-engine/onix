package style

import (
	"slices"
	"strings"

	"github.com/onix-engine/onix/internal/htmlfeatures"
	uinode "github.com/onix-engine/onix/scene/node"
)

// Classify CSS-wide keywords once when a declaration is prepared.
type wideKeyword uint8

const (
	wideNone wideKeyword = iota
	wideInherit
	wideInitial
	wideUnset
	wideRevert
	wideRevertLayer
)

var cssWideKeywords = [...]string{
	wideInherit - 1:     "inherit",
	wideInitial - 1:     "initial",
	wideUnset - 1:       "unset",
	wideRevert - 1:      "revert",
	wideRevertLayer - 1: "revert-layer",
}

func classifyWideKeyword(value string) wideKeyword {
	value = strings.TrimSpace(value)
	for i, keyword := range cssWideKeywords {
		if strings.EqualFold(value, keyword) {
			return wideKeyword(i + 1)
		}
	}
	return wideNone
}

func (k wideKeyword) inherits() bool {
	return k == wideInherit || k == wideUnset
}

func isInheritedProperty(property propertyID) bool {
	return inheritedProperties[property]
}

// applyCSSWideKeyword resolves one winning CSS-wide declaration. Inherit is
// valid for every property, not only inherited properties; unset inherits only
// where the property is inherited and resets all other properties.
func applyCSSWideKeyword(style, parent *ComputedStyle, node *uinode.Node, property propertyID, keyword wideKeyword) {
	inherits := keyword == wideInherit || isInheritedProperty(property) && (keyword == wideUnset || keyword == wideRevert || keyword == wideRevertLayer)
	if inherits && parent != nil {
		copyCSSProperty(style, parent, property)
		return
	}
	resetCSSProperty(style, node, property)
}

func resetCSSProperty(style *ComputedStyle, node *uinode.Node, property propertyID) {
	if style == nil {
		return
	}
	defaults := defaultStyle(node)
	copyCSSProperty(style, &defaults, property)
}

// copyCSSProperty copies the computed value represented by one declaration.
// Keeping this as a switch avoids reflection in the cascade hot path and also
// makes shorthand behavior explicit.
func copyCSSProperty(style, parent *ComputedStyle, property propertyID) {
	if style == nil || parent == nil {
		return
	}
	if field := compiledValueField(style, property); field != nil {
		*field = *compiledValueField(parent, property)
		return
	}
	if htmlfeatures.Motion && (property.isTransition() || property.isAnimation()) {
		inputs := &motionInputs{}
		if parent.motion != nil {
			inputs = &parent.motion.motionInputs
		}
		applyPreparedMotion(style, property, inputs)
		return
	}
	switch property {
	case propertyFont:
		style.FontSize, style.FontFamily, style.FontWeight = parent.FontSize, parent.FontFamily, parent.FontWeight
		style.FontStyle = parent.FontStyle
		style.LineHeight, style.LineHeightNormal = parent.LineHeight, parent.LineHeightNormal
	case propertyBorderSpacing:
		style.BorderSpacingX, style.BorderSpacingY = parent.BorderSpacingX, parent.BorderSpacingY
	case propertyGridTemplateColumns:
		style.GridTemplateColumns = parent.GridTemplateColumns
	case propertyGridTemplateRows:
		style.GridTemplateRows = parent.GridTemplateRows
	case propertyGridColumn:
		style.GridColumnStart, style.GridColumnEnd = parent.GridColumnStart, parent.GridColumnEnd
	case propertyGridRow:
		style.GridRowStart, style.GridRowEnd = parent.GridRowStart, parent.GridRowEnd
	case propertyGridColumnStart, propertyGridColumnEnd, propertyGridRowStart, propertyGridRowEnd:
		*style.gridLine(property) = *parent.gridLine(property)
	case propertyCursor:
		style.Cursor = parent.Cursor
	case propertyFlex:
		style.FlexGrow, style.FlexShrink, style.FlexBasis = parent.FlexGrow, parent.FlexShrink, parent.FlexBasis
	case propertyFlexFlow:
		style.FlexDirection, style.FlexWrap = parent.FlexDirection, parent.FlexWrap
	case propertyGap:
		style.RowGap, style.ColumnGap = parent.RowGap, parent.ColumnGap
	case propertyContainer:
		style.ContainerName, style.ContainerType = parent.ContainerName, parent.ContainerType
	case propertyContainerName:
		style.ContainerName = parent.ContainerName
	case propertyInset:
		style.Top, style.Right, style.Bottom, style.Left = parent.Top, parent.Right, parent.Bottom, parent.Left
	case propertyTransform:
		style.TransformRotation = parent.TransformRotation
		style.TransformTranslateX = parent.TransformTranslateX
		style.TransformTranslateY = parent.TransformTranslateY
		style.TransformScaleX, style.TransformScaleY = parent.TransformScaleX, parent.TransformScaleY
		style.TransformSkewX = parent.TransformSkewX
		style.TransformTranslateCrossX, style.TransformTranslateCrossY = parent.TransformTranslateCrossX, parent.TransformTranslateCrossY
	case propertyTransformOrigin:
		style.TransformOriginX, style.TransformOriginY = parent.TransformOriginX, parent.TransformOriginY
	case propertyOverflow:
		style.OverflowX, style.OverflowY = parent.OverflowX, parent.OverflowY
	case propertyScrollbarColor:
		style.ScrollbarTrackColor, style.ScrollbarThumbColor = parent.ScrollbarTrackColor, parent.ScrollbarThumbColor
	case propertyScrollbarTrackColor, propertyScrollbarThumbColor, propertyScrollbarThumbHoverColor:
		*style.scrollbarColor(property) = *parent.scrollbarColor(property)
	case propertyMargin:
		style.Margin = parent.Margin
	case propertyPadding:
		style.Padding = parent.Padding
	case propertyBorder:
		style.BorderWidth, style.BorderStyle, style.BorderColor = parent.BorderWidth, parent.BorderStyle, parent.BorderColor
	case propertyBorderTop, propertyBorderRight, propertyBorderBottom, propertyBorderLeft:
		dw, ds, dc := style.borderSide(property)
		sw, ss, sc := parent.borderSide(property)
		*dw, *ds, *dc = *sw, *ss, *sc
	case propertyBorderWidth:
		style.BorderWidth = parent.BorderWidth
	case propertyBorderStyle:
		style.BorderStyle = parent.BorderStyle
	case propertyBorderColor:
		style.BorderColor = parent.BorderColor
	case propertyBorderRadius:
		style.BorderRadius = parent.BorderRadius
	case propertyBorderTopLeftRadius, propertyBorderTopRightRadius, propertyBorderBottomRightRadius, propertyBorderBottomLeftRadius:
		*style.cornerRadius(property) = *parent.cornerRadius(property)
	case propertyBoxShadow:
		style.BoxShadow = slices.Clone(parent.BoxShadow)
	case propertyFilter:
		style.Filters = slices.Clone(parent.Filters)
	case propertyBackground:
		copyBackground(style, parent)
	case propertyBackgroundImage:
		copyBackgroundImages(style, parent)
	case propertyBackgroundPosition, propertyBackgroundRepeat, propertyBackgroundSize, propertyBackgroundOrigin, propertyBackgroundClip, propertyBackgroundAttachment:
		copyBackgroundLayerField(style, parent, property)
	case propertyLineHeight:
		style.LineHeight, style.LineHeightNormal = parent.LineHeight, parent.LineHeightNormal
	case propertyFontStyle:
		style.FontStyle = parent.FontStyle
	case propertyObjectPosition:
		style.ObjectPosX, style.ObjectPosY = parent.ObjectPosX, parent.ObjectPosY
		style.ObjectPosXOrigin, style.ObjectPosYOrigin = parent.ObjectPosXOrigin, parent.ObjectPosYOrigin
	}
}

func copyBackground(style, parent *ComputedStyle) {
	style.Background = parent.Background
	style.ExtraBackgroundLayers = slices.Clone(parent.ExtraBackgroundLayers)
	style.BackgroundColor = parent.BackgroundColor
}

func copyBackgroundImages(style, parent *ComputedStyle) {
	style.Background.Image = parent.Background.Image
	if len(parent.ExtraBackgroundLayers) == 0 {
		style.ExtraBackgroundLayers = nil
		return
	}
	ensureBackgroundLayerCount(style, parent.BackgroundLayerCount())
	style.ExtraBackgroundLayers = style.ExtraBackgroundLayers[:len(parent.ExtraBackgroundLayers)]
	for index := range style.ExtraBackgroundLayers {
		style.ExtraBackgroundLayers[index].Image = parent.ExtraBackgroundLayers[index].Image
	}
}

func copyBackgroundLayerField(style, parent *ComputedStyle, property propertyID) {
	ensureBackgroundLayerCount(style, parent.BackgroundLayerCount())
	for index := range style.BackgroundLayerCount() {
		source := parent.BackgroundLayer(min(index, parent.BackgroundLayerCount()-1))
		target := style.BackgroundLayer(index)
		switch property {
		case propertyBackgroundPosition:
			target.PosX, target.PosY = source.PosX, source.PosY
			target.PosXOrigin, target.PosYOrigin = source.PosXOrigin, source.PosYOrigin
		case propertyBackgroundRepeat:
			target.RepeatX, target.RepeatY = source.RepeatX, source.RepeatY
		case propertyBackgroundSize:
			target.SizeX, target.SizeY = source.SizeX, source.SizeY
		case propertyBackgroundOrigin:
			target.Origin = source.Origin
		case propertyBackgroundClip:
			target.Clip = source.Clip
		case propertyBackgroundAttachment:
			target.Attachment = source.Attachment
		}
	}
}
