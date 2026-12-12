package style

import "github.com/onix-engine/onix/internal/xxh64"

func (color Color) word() uint64 {
	return uint64(color.R) | uint64(color.G)<<8 | uint64(color.B)<<16 | uint64(color.A)<<24
}

func (v *Value) hash() uint64 {
	word := v.Color.word() | uint64(v.Kind)<<32
	if v.Keyword != "" {
		word = xxh64.Words(word, xxh64.Sum(v.Keyword))
	}
	// Colors, keywords and zero lengths fit in the enclosing style's word.
	if v.LengthPx == 0 && v.Percent == 0 && v.Number == 0 {
		return word
	}
	return xxh64.Words(word, xxh64.Float64(v.LengthPx), xxh64.Float64(v.Percent), xxh64.Float64(v.Number))
}

func (e *Edges) hash() uint64 {
	return xxh64.Words(e.Top.hash(), e.Right.hash(), e.Bottom.hash(), e.Left.hash())
}

func (c *Corners) hash() uint64 {
	return xxh64.Words(c.TopLeft.Horizontal.hash(), c.TopLeft.Vertical.hash(),
		c.TopRight.Horizontal.hash(), c.TopRight.Vertical.hash(), c.BottomRight.Horizontal.hash(),
		c.BottomRight.Vertical.hash(), c.BottomLeft.Horizontal.hash(), c.BottomLeft.Vertical.hash())
}

func (layer *BackgroundLayer) hash() uint64 {
	return xxh64.Words(xxh64.Sum(layer.Image), xxh64.Sum(layer.PosXOrigin), xxh64.Sum(layer.PosYOrigin),
		xxh64.Sum(layer.Origin), xxh64.Sum(layer.Clip), xxh64.Sum(layer.Attachment),
		layer.SizeX.hash(), layer.SizeY.hash(), layer.PosX.hash(), layer.PosY.hash(), layer.RepeatX.hash(), layer.RepeatY.hash())
}

func (shadow *Shadow) hash() uint64 {
	return xxh64.Words(shadow.OffsetX.hash(), shadow.OffsetY.hash(), shadow.BlurRadius.hash(),
		shadow.SpreadRadius.hash(), shadow.Color.word(), xxh64.Bool(shadow.Inset))
}

func (filter *Filter) hash() uint64 {
	var matrix [len(filter.Matrix)]uint64
	for i, v := range filter.Matrix {
		matrix[i] = xxh64.Float64(v)
	}
	return xxh64.Words(uint64(filter.Kind), xxh64.Float64(filter.Amount), filter.Shadow.hash(), xxh64.Words(matrix[:]...))
}

func (inputs *motionInputs) hash() uint64 {
	var words [len(inputs.transition) + len(inputs.animation)]uint64
	for i, s := range inputs.transition {
		words[i] = xxh64.Sum(s)
	}
	for i, s := range inputs.animation {
		words[len(inputs.transition)+i] = xxh64.Sum(s)
	}
	return xxh64.Words(words[:]...)
}

// Include each layer, shadow and filter in order, including the nil/empty
// distinction preserved by styleEqual.
func styleHash(s *ComputedStyle) uint64 {
	hash := xxh64.Words(s.styleCore.hash(), styleSliceCode(s.ExtraBackgroundLayers), styleSliceCode(s.BoxShadow), styleSliceCode(s.Filters))
	for i := range s.ExtraBackgroundLayers {
		hash = xxh64.Words(hash, s.ExtraBackgroundLayers[i].hash())
	}
	for i := range s.BoxShadow {
		hash = xxh64.Words(hash, s.BoxShadow[i].hash())
	}
	for i := range s.Filters {
		hash = xxh64.Words(hash, s.Filters[i].hash())
	}
	if s.motion != nil {
		hash = xxh64.Words(hash, s.motion.motionInputs.hash())
	}
	return hash
}

func (s *styleCore) hash() uint64 {
	return xxh64.Words(
		s.Background.hash(), xxh64.Sum(s.ObjectPosYOrigin), xxh64.Sum(s.ObjectPosXOrigin),
		xxh64.Sum(s.ContainerName), xxh64.Sum(s.GridTemplateRows), xxh64.Sum(s.GridTemplateColumns),
		s.BorderRadius.hash(), s.BorderWidth.hash(), s.Padding.hash(), s.Margin.hash(),
		s.BorderColor.hash(), s.BorderStyle.hash(), s.TextOverflow.hash(), s.JustifyItems.hash(),
		s.MaxHeight.hash(), s.MaxWidth.hash(), s.MinHeight.hash(), s.MinWidth.hash(), s.Height.hash(),
		s.Width.hash(), s.BoxSizing.hash(), s.Appearance.hash(), s.PointerEvents.hash(),
		s.BackgroundColor.hash(), s.Color.hash(), s.PlaceholderColor.hash(), s.TextAlign.hash(),
		s.TextBoxTrim.hash(), s.TextBoxEdge.hash(), s.TextDecorationLine.hash(), s.TextIndent.hash(),
		s.LetterSpacing.hash(), s.TabSize.hash(), s.FontSize.hash(), s.LineHeight.hash(), s.Display.hash(),
		s.TableLayout.hash(), s.ObjectPosY.hash(), s.FontFamily.hash(), s.FontWeight.hash(),
		s.ListStyleType.hash(), s.WhiteSpace.hash(), s.WordBreak.hash(), s.OverflowWrap.hash(),
		s.Visibility.hash(), s.FlexDirection.hash(), s.FlexWrap.hash(), s.VerticalAlign.hash(),
		xxh64.Float64(s.BorderSpacingY), uint64(s.GridColumnStart), uint64(s.GridColumnEnd), uint64(s.GridRowStart),
		uint64(s.GridRowEnd), s.JustifyContent.hash(), s.JustifySelf.hash(), s.AlignItems.hash(),
		s.AlignSelf.hash(), s.AlignContent.hash(), s.FlexGrow.hash(), s.FlexShrink.hash(),
		s.FlexBasis.hash(), s.Order.hash(), s.RowGap.hash(), s.ColumnGap.hash(), s.ContainerType.hash(),
		xxh64.Float64(s.BorderSpacingX), s.Position.hash(), s.Float.hash(), s.Clear.hash(), s.ZIndex.hash(),
		s.Opacity.hash(), s.ObjectPosX.hash(), s.TransformTranslateX.hash(), s.TransformTranslateY.hash(),
		s.ObjectFit.hash(), s.Left.hash(), s.Bottom.hash(), s.Right.hash(), s.Top.hash(),
		s.TransformOriginX.hash(), s.TransformOriginY.hash(), s.ScrollbarThumbHoverColor.hash(),
		s.ScrollbarThumbColor.hash(), s.ScrollbarTrackColor.hash(), s.ScrollbarWidth.hash(),
		s.OverflowX.hash(), s.OverflowY.hash(), xxh64.Float64(s.TransformRotation),
		xxh64.Float64(s.TransformTranslateCrossY), xxh64.Float64(s.TransformTranslateCrossX),
		xxh64.Float64(s.TransformSkewX), xxh64.Float64(s.TransformScaleY), xxh64.Float64(s.TransformScaleX),
		uint64(s.AnimatedPaint), xxh64.Bool(s.AnimatedOpacity), uint64(s.AnimationImportant),
		xxh64.Bool(s.ColorInherited), xxh64.Bool(s.LineHeightNormal), xxh64.Bool(s.TextInOpacityGroup),
		uint64(s.FontStyle), xxh64.Bool(s.TextOpaqueBackdrop), uint64(s.Cursor),
	)
}
