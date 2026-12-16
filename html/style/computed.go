package style

import uinode "github.com/onix-engine/onix/scene/node"

type ValueKind uint8

const (
	ValueKeyword ValueKind = iota
	ValueLengthPx
	ValueLengthPercent
	ValueColor
	ValueNumber
	ValueAuto
	ValueLengthCalc
)

type Color struct {
	R uint8
	G uint8
	B uint8
	A uint8
}

type Value struct {
	Keyword  string
	LengthPx float64
	Percent  float64
	Number   float64
	Color    Color
	Kind     ValueKind
}

type Viewport struct {
	Width  float64
	Height float64
}

type Edges struct {
	Top    Value
	Right  Value
	Bottom Value
	Left   Value
}

type Radius struct {
	Horizontal Value
	Vertical   Value
}

type Corners struct {
	TopLeft     Radius
	TopRight    Radius
	BottomRight Radius
	BottomLeft  Radius
}

type Shadow struct {
	OffsetX      Value
	OffsetY      Value
	BlurRadius   Value
	SpreadRadius Value
	Color        Color
	Inset        bool
}

type FilterKind int

const (
	FilterBlur FilterKind = iota
	FilterBrightness
	FilterOpacity
	FilterContrast
	FilterGrayscale
	FilterSaturate
	FilterSepia
	FilterInvert
	FilterHueRotate
	FilterColorMatrix
	FilterDropShadow
)

type Filter struct {
	Shadow Shadow
	Matrix [20]float64
	Kind   FilterKind
	Amount float64
}

type TransformEasing uint8

const (
	TransformEase TransformEasing = iota
	TransformLinear
	TransformEaseIn
	TransformEaseOut
	TransformEaseInOut
)

type TransformTransition struct {
	Timing   TimingFunction
	Duration float64
	Delay    float64
	Enabled  bool
}

type BackgroundLayer struct {
	Image      string
	PosXOrigin string
	PosYOrigin string
	Origin     string
	Clip       string
	Attachment string
	SizeX      Value
	SizeY      Value
	PosX       Value
	PosY       Value
	RepeatX    Value
	RepeatY    Value
}

// styleCore holds the comparable part of a resolved style so instances
// can be interned by value; slice-valued properties live outside it.
type styleCore struct {
	Background               BackgroundLayer
	ObjectPosYOrigin         string
	ObjectPosXOrigin         string
	ContainerName            string
	GridTemplateRows         string
	GridTemplateColumns      string
	BorderRadius             Corners
	BorderWidth              Edges
	Padding                  Edges
	Margin                   Edges
	BorderColor              Edges
	BorderStyle              Edges
	TextOverflow             Value
	JustifyItems             Value
	MaxHeight                Value
	MaxWidth                 Value
	MinHeight                Value
	MinWidth                 Value
	Height                   Value
	Width                    Value
	BoxSizing                Value
	Appearance               Value
	PointerEvents            Value
	BackgroundColor          Value
	Color                    Value
	PlaceholderColor         Value
	TextAlign                Value
	TextBoxTrim              Value
	TextBoxEdge              Value
	TextDecorationLine       Value
	TextIndent               Value
	LetterSpacing            Value
	TabSize                  Value
	FontSize                 Value
	LineHeight               Value
	Display                  Value
	TableLayout              Value
	ObjectPosY               Value
	FontFamily               Value
	FontWeight               Value
	ListStyleType            Value
	WhiteSpace               Value
	WordBreak                Value
	OverflowWrap             Value
	Visibility               Value
	FlexDirection            Value
	FlexWrap                 Value
	VerticalAlign            Value
	JustifyContent           Value
	JustifySelf              Value
	AlignItems               Value
	AlignSelf                Value
	AlignContent             Value
	FlexGrow                 Value
	FlexShrink               Value
	FlexBasis                Value
	Order                    Value
	RowGap                   Value
	ColumnGap                Value
	ContainerType            Value
	Position                 Value
	Float                    Value
	Clear                    Value
	ZIndex                   Value
	Opacity                  Value
	ObjectPosX               Value
	TransformTranslateX      Value
	TransformTranslateY      Value
	ObjectFit                Value
	Left                     Value
	Bottom                   Value
	Right                    Value
	Top                      Value
	TransformOriginX         Value
	TransformOriginY         Value
	ScrollbarThumbHoverColor Value
	ScrollbarThumbColor      Value
	ScrollbarTrackColor      Value
	ScrollbarWidth           Value
	OverflowX                Value
	OverflowY                Value
	// Grid line zero denotes auto. Border spacing resolves to absolute pixels.
	GridColumnStart          int64
	GridColumnEnd            int64
	GridRowStart             int64
	GridRowEnd               int64
	BorderSpacingX           float64
	BorderSpacingY           float64
	TransformRotation        float64
	TransformTranslateCrossY float64
	TransformTranslateCrossX float64
	TransformSkewX           float64
	TransformScaleY          float64
	TransformScaleX          float64
	AnimatedPaint            AnimatedProperties
	AnimatedOpacity          bool
	AnimationImportant       AnimatedProperties
	ColorInherited           bool
	LineHeightNormal         bool
	TextInOpacityGroup       bool
	FontStyle                FontStyle
	// Derived paint context, propagated during the existing cascade traversal.
	TextOpaqueBackdrop bool
	Cursor             Cursor
}

type ComputedStyle struct {
	motion *motionStyle
	// ExtraBackgroundLayers follows the primary inline Background layer.
	ExtraBackgroundLayers []BackgroundLayer
	BoxShadow             []Shadow
	Filters               []Filter
	styleCore
}

// Map stores one computed style per node. ComputedStyle is a large (~5KB)
// struct, so it is shared by pointer: layout boxes and paint fragments
// reference the same instance instead of copying it per node. The cascade
// interns equal instances, so many nodes point at one allocation.
type Map map[*uinode.Node]*ComputedStyle

type ChangeImpact uint8

const (
	ChangeNone ChangeImpact = iota
	ChangePaint
	// ChangeVisual changes generated paint primitives without changing geometry.
	ChangeVisual
	ChangeRebuild
)

func (m Map) Get(node *uinode.Node) (*ComputedStyle, bool) {
	style, ok := m[node]
	return style, ok
}

// Exclusive detaches a node from its interned style so a caller can change it
// without reaching the sibling nodes which share the same instance.
func (m Map) Exclusive(node *uinode.Node) *ComputedStyle {
	computed := *m[node]
	m[node] = &computed
	return &computed
}

func Keyword(value string) Value {
	return Value{Kind: ValueKeyword, Keyword: value}
}

func LengthPx(value float64) Value {
	return Value{Kind: ValueLengthPx, LengthPx: value}
}

func LengthPercent(value float64) Value {
	return Value{Kind: ValueLengthPercent, Percent: value}
}

func LengthCalc(pixels, percent float64) Value {
	return Value{Kind: ValueLengthCalc, LengthPx: pixels, Percent: percent}
}

func ColorValue(value Color) Value {
	return Value{Kind: ValueColor, Color: value}
}

func Number(value float64) Value {
	return Value{Kind: ValueNumber, Number: value}
}

func Auto() Value {
	return Value{Kind: ValueAuto}
}

func uniformEdges(value Value) Edges {
	return Edges{Top: value, Right: value, Bottom: value, Left: value}
}

func uniformRadius(value Value) Radius {
	return Radius{Horizontal: value, Vertical: value}
}

func uniformCorners(value Value) Corners {
	radius := uniformRadius(value)
	return Corners{TopLeft: radius, TopRight: radius, BottomRight: radius, BottomLeft: radius}
}

func (s *ComputedStyle) borderSide(property propertyID) (width, line, color *Value) {
	switch property {
	case propertyBorderTop:
		return &s.BorderWidth.Top, &s.BorderStyle.Top, &s.BorderColor.Top
	case propertyBorderRight:
		return &s.BorderWidth.Right, &s.BorderStyle.Right, &s.BorderColor.Right
	case propertyBorderBottom:
		return &s.BorderWidth.Bottom, &s.BorderStyle.Bottom, &s.BorderColor.Bottom
	default:
		return &s.BorderWidth.Left, &s.BorderStyle.Left, &s.BorderColor.Left
	}
}

// Keep the multi-field writes shared across cascade and form defaults.
// Inlining these large assignments duplicates their write barriers.
//
//go:noinline
func (edges *Edges) setUniform(v Value) {
	*edges = uniformEdges(v)
}

//go:noinline
func (corners *Corners) setUniform(v Value) {
	*corners = uniformCorners(v)
}

func (s *ComputedStyle) gridLine(property propertyID) *int64 {
	switch property {
	case propertyGridColumnStart:
		return &s.GridColumnStart
	case propertyGridColumnEnd:
		return &s.GridColumnEnd
	case propertyGridRowStart:
		return &s.GridRowStart
	default:
		return &s.GridRowEnd
	}
}

func (s *ComputedStyle) scrollbarColor(property propertyID) *Value {
	switch property {
	case propertyScrollbarTrackColor:
		return &s.ScrollbarTrackColor
	case propertyScrollbarThumbColor:
		return &s.ScrollbarThumbColor
	default:
		return &s.ScrollbarThumbHoverColor
	}
}

func (s *ComputedStyle) cornerRadius(property propertyID) *Radius {
	switch property {
	case propertyBorderTopLeftRadius:
		return &s.BorderRadius.TopLeft
	case propertyBorderTopRightRadius:
		return &s.BorderRadius.TopRight
	case propertyBorderBottomRightRadius:
		return &s.BorderRadius.BottomRight
	default:
		return &s.BorderRadius.BottomLeft
	}
}
