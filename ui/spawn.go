package ui

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/render"
	"github.com/onix-engine/onix/scene"
)

const (
	textIconX              float32 = 12
	textIconGap            float32 = 8
	defaultMenuPad         float32 = 6
	menuTextPaddingX       float32 = 12
	selectorPopupStackBase         = math.MaxInt - 5
)

type PanelOptions struct {
	Style         *PanelStyle
	Title         string
	Theme         Theme
	Border        graphics.ColorRGBA
	X, Y          float32
	Width, Height float32
	Radius        CornerRadius
	BorderWidth   float32
	PassThrough   bool
}

const WindowTitleBarButtonWidth float32 = 46

// WindowTitleBarItem configures one standard title-bar control.
type WindowTitleBarItem struct {
	Style  *ButtonStyle
	Icon   IconStyle
	Width  float32
	Action WindowTitleBarAction
}

type WindowTitleBarOptions struct {
	Items       []WindowTitleBarItem
	Theme       Theme
	StackIndex  int
	X, Y        float32
	Width       float32
	Height      float32
	Radius      CornerRadius
	PassThrough bool
}

type LabelOptions struct {
	Value       string
	Theme       Theme
	FontSize    float64
	DPI         float64
	Color       graphics.ColorRGBA
	X, Y        float32
	PassThrough bool
}

type ButtonOptions struct {
	Style        *ButtonStyle
	Label        string
	Icon         IconStyle
	Theme        Theme
	FontSize     float64
	DPI          float64
	Radius       CornerRadius
	X            float32
	Height       float32
	Width        float32
	Y            float32
	Variant      ButtonVariant
	JoinLeft     bool
	JoinRight    bool
	Disabled     bool
	PassThrough  bool
	ContentAlign ButtonContentAlignment
}

type ButtonGroupItem[T any] struct {
	Value    T
	Label    string
	Icon     IconStyle
	Width    float32
	Disabled bool
}

type ButtonGroupDividerOptions struct {
	Width float32
	Inset float32
	Color graphics.ColorRGBA
}

type ButtonGroupOptions[T any] struct {
	Divider     *ButtonGroupDividerOptions
	Style       *ButtonGroupStyle
	Items       []ButtonGroupItem[T]
	Theme       Theme
	FontSize    float64
	DPI         float64
	X, Y        float32
	Height      float32
	Radius      CornerRadius
	PassThrough bool
}

type TextOptions struct {
	Style       *TextFieldStyle
	Value       string
	Placeholder string
	Theme       Theme
	MaxRunes    int
	FontSize    float64
	DPI         float64
	X           float32
	Height      float32
	Radius      CornerRadius
	Width       float32
	Y           float32
	JoinLeft    bool
	JoinRight   bool
	Disabled    bool
	PassThrough bool
	Wrap        bool
	Password    bool
}

type NumberInputOptions struct {
	Style           *NumberInputStyle
	Value           string
	Placeholder     string
	UpIcon          IconStyle
	DownIcon        IconStyle
	Theme           Theme
	DPI             float64
	MaxRunes        int
	Step            float64
	FontSize        float64
	Width, Height   float32
	Y               float32
	StepButtonWidth float32
	X               float32
	Radius          CornerRadius
	Disabled        bool
	Integer         bool
	PassThrough     bool
}

type MenuOptions struct {
	Style         *MenuStyle
	Label         string
	Items         []string
	Theme         Theme
	X, Y          float32
	Width, Height float32
	Padding       float32
	Radius        CornerRadius
	PassThrough   bool
}

type ContextMenuOptions struct {
	Style       *MenuStyle
	Items       []string
	Theme       Theme
	X, Y        float32
	Width       float32
	ItemHeight  float32
	Padding     float32
	Radius      CornerRadius
	Open        bool
	PassThrough bool
}

type CheckboxOptions struct {
	Style       *CheckboxStyle
	Label       string
	Theme       Theme
	FontSize    float64
	DPI         float64
	Height      float32
	Radius      CornerRadius
	X           float32
	Width       float32
	Y           float32
	Disabled    bool
	PassThrough bool
	Checked     bool
}

type SelectorOptions struct {
	Style       *SelectorStyle
	Label       string
	Icon        IconStyle
	Options     []string
	Theme       Theme
	Selected    int
	ScrollY     float32
	Height      float32
	ItemHeight  float32
	ListHeight  float32
	X           float32
	Radius      CornerRadius
	Width       float32
	Y           float32
	Disabled    bool
	PassThrough bool
	Upward      bool
	JoinLeft    bool
	JoinRight   bool
}

type TabItemSpec struct {
	Label    string
	Icon     IconStyle
	Disabled bool
}

type TabOptions struct {
	Style        *TabStyle
	Items        []TabItemSpec
	Theme        Theme
	Selected     int
	Highlight    graphics.ColorRGBA
	Height       float32
	HeaderHeight float32
	X            float32
	Radius       CornerRadius
	Width        float32
	Y            float32
	PassThrough  bool
	ItemBorders  bool
}

type TabPanelOptions struct {
	Style       *TabStyle
	Theme       Theme
	Index       int
	Radius      CornerRadius
	PassThrough bool
}

type ProgressOptions struct {
	Style         *ProgressStyle
	Theme         Theme
	Value         float32
	Height        float32
	Min           float32
	Max           float32
	X             float32
	ThumbSize     float32
	Radius        CornerRadius
	Width         float32
	Y             float32
	Indeterminate bool
	Slider        bool
	PassThrough   bool
}

type ScrollAreaOptions struct {
	Style                 *ScrollStyle
	Theme                 Theme
	ScrollBarStackIndex   int
	ScrollX               float32
	Width                 float32
	ContentWidth          float32
	ContentHeight         float32
	X, Y                  float32
	WheelStep             float32
	Radius                CornerRadius
	ScrollY               float32
	BarSize               float32
	MinThumbSize          float32
	ThumbBarSize          float32
	HoverBarSize          float32
	Height                float32
	ReserveScrollbarSpace bool
	PassThrough           bool
	DisableDrag           bool
	Controlled            bool
}

func SpawnPanel(world *ecs.World, opts PanelOptions) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	bundle := newSurfaceBundle(scene.UITransformFromXY(opts.X, opts.Y), opts.Width, opts.Height, scene.RoundedRectShape2D(theme.Background, 0), theme.StackIndex, 4)
	bundle.Put(opts.Radius)
	bundle.Put(Panel{Title: opts.Title})
	bundle.Put(scene.InputBlocker2D{Width: opts.Width, Height: opts.Height, PassThrough: opts.PassThrough})
	style := skinFor(world, theme).Panel
	if opts.Style != nil {
		style = *opts.Style
	}
	if opts.BorderWidth > 0 {
		style.Body.Border = scene.OutlinedRoundedRectShape2D(graphics.ColorRGBA{}, opts.Border, 0, opts.BorderWidth)
	}
	if opts.Style != nil || opts.BorderWidth > 0 {
		bundle.Put(StyleOverride[PanelStyle]{Value: style})
	}
	entity := world.Spawn(bundle)
	applySurface(world, entity, opts.Width, opts.Height, style.Body)
	if opts.Title != "" {
		spawnText[TitlePart](world, entity, 12, 10, opts.Title, theme)
	}
	return entity
}

// SpawnWindowTitleBar creates a reusable custom-window title-bar control group.
// The returned entity is an invisible layout root; its children are the
// interactive buttons and carry WindowTitleBarButton actions.
func SpawnWindowTitleBar(world *ecs.World, opts WindowTitleBarOptions) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	root := spawnAnchor(world, opts.X, opts.Y)
	setUIStackIndex(world, root, opts.StackIndex)
	_ = world.Insert(root, scene.Size2D{Width: opts.Width, Height: opts.Height})
	_ = world.Insert(root, WindowTitleBar{Width: opts.Width, Height: opts.Height, StackIndex: opts.StackIndex})
	buttons := make([]ecs.Entity, 0, len(opts.Items))
	width := float32(0)
	for _, item := range opts.Items {
		buttonWidth := item.Width
		if buttonWidth <= 0 {
			buttonWidth = WindowTitleBarButtonWidth
		}
		button := SpawnButton(world, ButtonOptions{
			X: width, Y: 0, Width: buttonWidth, Height: opts.Height,
			Icon: item.Icon, Radius: opts.Radius, PassThrough: opts.PassThrough,
			Theme: theme, Style: item.Style,
		})
		_ = world.Insert(button, scene.Parent{Entity: root})
		_ = world.Insert(button, WindowTitleBarButton{Bar: root, Action: item.Action})
		buttons = append(buttons, button)
		width += buttonWidth
	}
	if titleBar := world.GetMut[WindowTitleBar](root); titleBar != nil {
		titleBar.Buttons = buttons
		titleBar.Width = opts.Width
		titleBar.Height = opts.Height
	}
	return root
}

// UpdateWindowTitleBar changes the root bounds and keeps its controls aligned
// to the right edge of the title bar.
func UpdateWindowTitleBar(world *ecs.World, entity ecs.Entity, opts WindowTitleBarOptions) bool {
	titleBar := world.GetMut[WindowTitleBar](entity)
	if titleBar == nil {
		return false
	}
	titleBar.Width, titleBar.Height, titleBar.StackIndex = opts.Width, opts.Height, opts.StackIndex
	if size := world.GetMut[scene.Size2D](entity); size != nil {
		size.Width, size.Height = opts.Width, opts.Height
	}
	setUIStackIndex(world, entity, opts.StackIndex)
	width := float32(0)
	for _, item := range opts.Items {
		if item.Width > 0 {
			width += item.Width
		} else {
			width += WindowTitleBarButtonWidth
		}
	}
	x := max(opts.Width-width, 0)
	for index, button := range titleBar.Buttons {
		if index >= len(opts.Items) {
			setVisible(world, button, false)
			continue
		}
		item := opts.Items[index]
		buttonWidth := item.Width
		if buttonWidth <= 0 {
			buttonWidth = WindowTitleBarButtonWidth
		}
		if transform := world.GetMut[scene.UITransform](button); transform != nil {
			transform.Translation.X.Value = x
			transform.Translation.Y.Value = 0
		}
		if target := world.GetMut[scene.InputTarget2D](button); target != nil {
			target.Width, target.Height = buttonWidth, opts.Height
		}
		if size := world.GetMut[scene.Size2D](button); size != nil {
			size.Width, size.Height = buttonWidth, opts.Height
		}
		setUIStackIndex(world, button, opts.StackIndex)
		setVisible(world, button, true)
		x += buttonWidth
	}
	return true
}

func SpawnDialog(world *ecs.World, opts PanelOptions) ecs.Entity {
	entity := SpawnPanel(world, opts)
	_ = world.Insert(entity, Dialog{})
	return entity
}

func SpawnLabel(world *ecs.World, opts LabelOptions) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	text := scene.NewText2D(opts.Value)
	text.Font = theme.Font
	text.FontSize = sizeOr(opts.FontSize, theme.FontSize)
	text.DPI = sizeOr(opts.DPI, theme.DPI)
	text.Color = colorOr(opts.Color, theme.Text)
	width, height, _ := scene.MeasureTextValue2D(&text, text.Value)
	bundle := newUIBundle(scene.UITransformFromXY(opts.X, opts.Y), theme.StackIndex+2, 10)
	bundle.Put(text)
	bundle.Put(Label{Value: opts.Value, Color: opts.Color, FontSize: opts.FontSize, DPI: opts.DPI})
	bundle.Put(scene.InputBlocker2D{Width: width, Height: height, PassThrough: opts.PassThrough})
	bundle.PutEntity(func(entity ecs.Entity) Relation[scene.Text2D] {
		return Relation[scene.Text2D]{Owner: entity}
	})
	bundle.Put(Part[LabelPart]{})
	entity := world.Spawn(bundle)
	return entity
}

func SpawnButton(world *ecs.World, opts ButtonOptions) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	style := opts.Style
	if style == nil {
		style = buttonStyleFor(skinFor(world, theme), opts.Variant, false)
	}
	return spawnButton(world, &opts, theme, style)
}

// A group or menu supplies the initial style but keeps ownership of later
// updates. Only a standalone button's explicit override belongs on the root.
func spawnButton(world *ecs.World, opts *ButtonOptions, theme Theme, style *ButtonStyle) ecs.Entity {
	textTheme := theme
	textTheme.FontSize = sizeOr(opts.FontSize, theme.FontSize)
	textTheme.DPI = sizeOr(opts.DPI, theme.DPI)
	width := opts.Width
	hasIcon := !opts.Icon.Empty()
	var labelWidth, lineHeight, iconWidth float32
	if opts.Label != "" {
		labelWidth, lineHeight = measureLabel(textTheme, opts.Label)
	}
	if hasIcon && (width <= 0 || opts.Label != "") {
		iconWidth = measureIconWidth(textTheme, opts.Icon)
	}
	if width <= 0 {
		switch {
		case !hasIcon:
			width = labelWidth + 28
		case opts.Label == "":
			width = textIconX + iconWidth + 12
		default:
			width = textIconX + iconWidth + textIconGap + labelWidth + 14
		}
	}
	root := ControlOptions{X: opts.X, Y: opts.Y, Width: width, Height: opts.Height, StackIndex: theme.StackIndex, Disabled: opts.Disabled, PassThrough: opts.PassThrough}
	surface := style.Body.resolveOr(ControlState{Disabled: opts.Disabled}, &style.Body.Normal)
	bundle := newControlBodyBundle(root, opts.Radius, &surface, 8)
	bundle.Put(Button{})
	bundle.Put(Content[string]{Value: opts.Label})
	bundle.Put(IconContent{Value: opts.Icon})
	bundle.Put(opts.ContentAlign)
	bundle.Put(Typography{FontSize: opts.FontSize, DPI: opts.DPI})
	bundle.Put(opts.Variant)
	if opts.Style != nil {
		bundle.Put(StyleOverride[ButtonStyle]{Value: *opts.Style})
	}
	if !hasIcon {
		bundle.Put(pendingButtonIcon{})
	}
	entity := world.Spawn(bundle)
	spawnJoinedEdges(world, entity, opts.JoinLeft, opts.JoinRight, theme)
	if hasIcon {
		spawnButtonIcon(world, entity, opts.Icon, opts.Height, textTheme)
	}
	if opts.Label != "" {
		x := buttonLabelX(width, iconWidth, labelWidth, opts.ContentAlign)
		y := float32(0)
		if textTheme.Font != nil {
			y = (opts.Height - lineHeight) * .5
		}
		label := spawnText[LabelPart](world, entity, x, y, opts.Label, textTheme)
		if textTheme.FontSize < 0 || textTheme.DPI < 0 {
			// Let Text2D normalize invalid font settings before centering.
			centerTextVertically(world, label, opts.Height)
		}
	}
	return entity
}

type pendingButtonIcon struct{}

func spawnButtonIcon(world *ecs.World, entity ecs.Entity, icon IconStyle, height float32, theme Theme) {
	iconEntity := spawnIcon(world, entity, textIconX, 0, icon, theme)
	centerTextVertically(world, iconEntity, height)
}

// A texture and its text fallback share the same transform and visual slot.
func spawnIcon(world *ecs.World, owner ecs.Entity, x, y float32, icon IconStyle, theme Theme) ecs.Entity {
	bundle := iconBundle(owner, x, y, icon, theme)
	bundle.Put(Part[IconPart]{})
	bundle.Put(Relation[SurfaceStyle]{Owner: owner})
	return world.Spawn(bundle)
}

func iconBundle(owner ecs.Entity, x, y float32, icon IconStyle, theme Theme) ecs.Bundle {
	bundle := textPartBundle(owner, x, y, iconFallback(icon), theme, 4)
	bundle.Put(scene.Size2D{})
	bundle.Put(scene.NewUIImage2D(nil))
	return bundle
}

// MeasureString rounds its height to whole pixels. Use the face's 26.6
// metrics so the initial baseline agrees with scene.MeasureTextValue2D.
func measureLabel(theme Theme, label string) (width, lineHeight float32) {
	if theme.Font == nil {
		return float32(float64(utf8.RuneCountInString(label)) * theme.FontSize * 0.58), 0
	}
	face := theme.Font.FontFace(theme.FontSize, theme.DPI)
	advance, _, _ := theme.Font.MeasureString(face, label)
	return float32(advance), float32(face.Metrics().Height) / 64
}

func buttonContentX(width, iconWidth, labelWidth float32, alignment ButtonContentAlignment) float32 {
	if alignment != ButtonContentCenter || iconWidth <= 0 {
		return textIconX
	}
	contentWidth := iconWidth
	if labelWidth > 0 {
		contentWidth += textIconGap + labelWidth
	}
	return (width - contentWidth) * 0.5
}

func buttonLabelX(width, iconWidth, labelWidth float32, alignment ButtonContentAlignment) float32 {
	if iconWidth <= 0 {
		return (width - labelWidth) * 0.5
	}
	return buttonContentX(width, iconWidth, labelWidth, alignment) + iconWidth + textIconGap
}

func SpawnButtonGroup[T any](world *ecs.World, opts ButtonGroupOptions[T]) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	style := opts.Style
	if style == nil {
		style = &skinFor(world, theme).ButtonGroup
	}
	transform := scene.NewUITransform()
	transform.Translation.X.Value = opts.X
	transform.Translation.Y.Value = opts.Y
	group := world.Spawn(newSurfaceBundle(transform, 0, opts.Height, scene.RoundedRectShape2D(graphics.ColorRGBA{}, 0), theme.StackIndex, 0))
	setCornerRadius(world, group, opts.Radius)
	buttons := make([]ecs.Entity, 0, len(opts.Items))
	x := float32(0)
	var dividers buttonGroupDividers
	var rects scene.UIVisualRects2D
	if opts.Divider != nil && len(opts.Items) > 1 {
		dividers.count = len(opts.Items) - 1
		dividers.style = *opts.Divider
		if dividers.style.Width <= 0 {
			dividers.style.Width = 1
		}
		dividers.style.Inset = min(max(dividers.style.Inset, 0), opts.Height*.5)
		rects = make(scene.UIVisualRects2D, dividers.count)
	}
	for index, item := range opts.Items {
		button := spawnButton(world, &ButtonOptions{
			X: x, Width: item.Width, Height: opts.Height,
			Label: item.Label, Icon: item.Icon,
			Radius: opts.Radius, Disabled: item.Disabled, PassThrough: opts.PassThrough,
			FontSize: opts.FontSize, DPI: opts.DPI,
		}, theme, &style.Button)
		_ = world.Insert(button, scene.Parent{Entity: group})
		_ = world.Insert(button, buttonGroupItem{Group: group, Index: index})
		_ = world.Insert(button, ButtonGroupValue[T]{Group: group, Index: index, Value: item.Value})
		width, _, _ := ControlBounds(world, button)
		x += width
		buttons = append(buttons, button)
		if opts.Radius > 0 || opts.Radius == Circle {
			spawnJoinedEdges(world, button, index > 0, index+1 < len(opts.Items), theme)
		}
		if index < len(rects) {
			rects[index] = dividers.rect(x, opts.Height)
		}
	}
	enableWidget[ButtonGroup](world)
	_ = world.Insert(group, ButtonGroup{Buttons: buttons, Width: x, Height: opts.Height, StackIndex: theme.StackIndex})
	if len(rects) != 0 {
		color := colorOr(dividers.style.Color, alphaColor(theme.Muted, .48))
		bundle := newSurfacePartBundle[buttonGroupDividers](group, 0, 0, x, opts.Height, scene.RoundedRectShape2D(color, 0), theme.StackIndex+2, 1)
		bundle.Put(rects)
		dividers.visual = world.Spawn(bundle)
		_ = world.Insert(group, dividers)
	}
	putStyleOverride(world, group, opts.Style)
	frame := style.Frame
	frame.Border = scene.Shape2D{}
	applySurface(world, group, x, opts.Height, frame)
	border := spawnSurfacePart[FrameBorderPart](world, group, 0, 0, x, opts.Height, graphics.ColorRGBA{}, theme.StackIndex+3)
	setCornerRadius(world, border, opts.Radius)
	applySurface(world, border, x, opts.Height, SurfaceStyle{
		Background: scene.RoundedRectShape2D(graphics.ColorRGBA{}, 0),
		Border:     style.Frame.Border,
	})
	return group
}

func (dividers *buttonGroupDividers) rect(x, height float32) scene.TextRangeRect2D {
	width := dividers.style.Width
	inset := min(max(dividers.style.Inset, 0), height*.5)
	return scene.TextRangeRect2D{X: x - width*.5, Y: inset, Width: width, Height: height - inset*2}
}

func spawnTextControl[T TextControlMode](world *ecs.World, opts TextOptions) (ecs.Entity, Theme) {
	theme := ThemeForWorld(world, opts.Theme)
	root := ControlOptions{X: opts.X, Y: opts.Y, Width: opts.Width, Height: opts.Height, StackIndex: theme.StackIndex, Disabled: opts.Disabled, PassThrough: opts.PassThrough}
	field, clip := root.textField(opts.Value, opts.Placeholder, opts.Password, opts.MaxRunes, opts.FontSize, opts.DPI)
	mode := newTextMode[T](&field, opts.Wrap, 0)
	additional := 5
	if opts.Style != nil {
		additional++
	}
	if field.Password {
		additional++
	}
	bundle := newInteractiveBundle(root, additional)
	bundle.Put(opts.Radius)
	bundle.Put(mode)
	if opts.Style != nil {
		bundle.Put(StyleOverride[TextFieldStyle]{Value: *opts.Style})
	}
	entity := spawnNativeField(world, bundle, field, clip)
	spawnControlBody(world, entity, opts.Width, opts.Height, theme.Surface, theme.StackIndex, opts.Radius)
	spawnJoinedEdges(world, entity, opts.JoinLeft, opts.JoinRight, theme)
	return entity, theme
}

func SpawnInput(world *ecs.World, opts TextOptions) ecs.Entity {
	entity, theme := spawnTextControl[Input](world, opts)
	spawnInputValue(world, entity, opts.Height, opts.Value, opts.Placeholder, opts.Password, theme)
	return entity
}

func spawnInputValue(world *ecs.World, owner ecs.Entity, height float32, value, placeholder string, password bool, theme Theme) {
	label := inputDisplay(value, placeholder, password, false, "", 0)
	text := spawnText[ValuePart](world, owner, textIconX, textBaseline(height), label, theme)
	centerTextVertically(world, text, height)
}

func SpawnNumberInput(world *ecs.World, opts NumberInputOptions) ecs.Entity {
	enableWidget[NumberInput](world)
	theme := ThemeForWorld(world, opts.Theme)
	stepButtonWidth := numberInputStepButtonWidth(opts.StepButtonWidth)
	upIcon := iconWithFallback(opts.UpIcon, "^")
	downIcon := iconWithFallback(opts.DownIcon, "v")
	root := ControlOptions{X: opts.X, Y: opts.Y, Width: opts.Width, Height: opts.Height, StackIndex: theme.StackIndex, Disabled: opts.Disabled, PassThrough: opts.PassThrough}
	step := opts.Step
	if step == 0 {
		step = 1
	}
	bundle := newColorControlBundle(root, opts.Radius, theme.Surface, 3)
	field, clip := root.textField(opts.Value, opts.Placeholder, false, opts.MaxRunes, opts.FontSize, opts.DPI)
	entity := spawnNativeField(world, bundle, field, clip)
	_ = world.Insert(entity, NumberInput{Step: step, Integer: opts.Integer, StepButtonWidth: stepButtonWidth, UpIcon: upIcon, DownIcon: downIcon})
	putStyleOverride(world, entity, opts.Style)
	spawnInputValue(world, entity, opts.Height, opts.Value, opts.Placeholder, false, theme)
	button := root
	button.X, button.Y = opts.Width-stepButtonWidth, 0
	button.Width, button.Height = stepButtonWidth, opts.Height*0.5
	button.StackIndex++
	spawnNumberStep(world, entity, button, opts.Radius, theme, upIcon, 1, joinedEdgeBottom)
	button.Y = button.Height
	spawnNumberStep(world, entity, button, opts.Radius, theme, downIcon, -1, joinedEdgeTop)
	scene.SetUIShapeFragments2D(world, entity, []scene.UIShapeFragment2D{{}})
	return entity
}

func spawnNumberStep(world *ecs.World, owner ecs.Entity, opts ControlOptions, radius CornerRadius, theme Theme, icon IconStyle, direction int, edge joinedEdgeSide) {
	button := spawnControlChild(world, owner, opts, radius, theme.Surface)
	_ = world.Insert(button, NumberInputStep{Input: owner, Direction: direction})
	spawnJoinedEdge(world, button, edge, theme)
	spawnIcon(world, button, stepButtonTextX(opts.Width), stepButtonTextY(opts.Height), icon, theme)
}

func SpawnTextarea(world *ecs.World, opts TextOptions) ecs.Entity {
	entity, theme := spawnTextControl[Textarea](world, opts)
	spawnText[ValuePart](world, entity, textareaTextPaddingX, textareaTextPaddingY, inputDisplay(opts.Value, opts.Placeholder, false, false, "", 0), theme)

	spawnScrollParts(world, entity, theme.StackIndex, scene.ClipExempt2D{}, nil)
	return entity
}

func spawnNativeField(world *ecs.World, bundle ecs.Bundle, field TextField, clip scene.ClipRect2D) ecs.Entity {
	enableWidget[TextField](world)
	bundle.Put(field)
	bundle.Put(clip)
	bundle.Put(nativeFieldVisuals{})
	if field.Password {
		bundle.Put(textFieldMaskCache{})
	}
	entity := world.Spawn(bundle)
	world.GetMut[scene.InputTarget2D](entity).Cursor = input.CursorText
	return entity
}

func SpawnMenu(world *ecs.World, opts MenuOptions) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	style := opts.Style
	if style == nil {
		style = &skinFor(world, theme).Menu
	}
	padding := menuPadding(opts.Padding)
	height := opts.Height
	if height <= 0 {
		height = 32
	}
	width := measuredMenuWidth(theme, opts.Width, padding, opts.Label, opts.Items)
	entity := spawnButton(world, &ButtonOptions{
		X: opts.X, Y: opts.Y, Width: width, Height: height,
		Label: opts.Label, Icon: style.Indicator, Radius: opts.Radius, PassThrough: opts.PassThrough,
	}, theme, &style.Trigger)
	putStyleOverride(world, entity, opts.Style)
	enableWidget[Menu](world)
	_ = world.Insert(entity, Menu{Label: opts.Label, Selected: -1, Width: opts.Width, ItemHeight: height, Padding: padding, StackIndex: theme.StackIndex})
	panelHeight := itemPanelHeight(len(opts.Items), height, padding)
	panel := spawnSurfacePart[MenuPanelPart](world, entity, 0, height, width, panelHeight, theme.Surface, theme.StackIndex+1)
	setCornerRadius(world, panel, opts.Radius)
	_ = world.Insert(panel, scene.InputBlocker2D{Width: width, Height: panelHeight, Receiver: entity, PassThrough: opts.PassThrough})
	setVisible(world, panel, false)
	row := ControlOptions{X: padding, Y: height + padding, Width: width - 2*padding, Height: height, StackIndex: theme.StackIndex + 2, PassThrough: opts.PassThrough}
	spawnMenuItems[Menu](world, entity, row, opts.Items, opts.Radius, theme, false)
	return entity
}

func SpawnContextMenu(world *ecs.World, opts ContextMenuOptions) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	itemHeight := opts.ItemHeight
	if itemHeight == 0 {
		itemHeight = 32
	}
	padding := menuPadding(opts.Padding)
	width := measuredMenuWidth(theme, opts.Width, padding, "", opts.Items)
	entity := spawnAnchor(world, opts.X, opts.Y)
	panelHeight := itemPanelHeight(len(opts.Items), itemHeight, padding)
	_ = world.Insert(entity, scene.InputBlocker2D{Width: width, Height: panelHeight, PassThrough: opts.PassThrough})
	setUIStackIndex(world, entity, theme.StackIndex+1)
	enableWidget[ContextMenu](world)
	_ = world.Insert(entity, ContextMenu{
		Open:       opts.Open,
		Selected:   -1,
		Width:      opts.Width,
		ItemHeight: itemHeight,
		Padding:    padding,
		StackIndex: theme.StackIndex,
	})
	putStyleOverride(world, entity, opts.Style)
	panel := spawnSurfacePart[ContextMenuPanelPart](world, entity, 0, 0, width, panelHeight, theme.Surface, theme.StackIndex+1)
	setCornerRadius(world, panel, opts.Radius)
	row := ControlOptions{X: padding, Y: padding, Width: width - 2*padding, Height: itemHeight, StackIndex: theme.StackIndex + 2, PassThrough: opts.PassThrough}
	spawnMenuItems[ContextMenu](world, entity, row, opts.Items, opts.Radius, theme, opts.Open)
	setVisible(world, entity, opts.Open)
	return entity
}

func spawnMenuItems[T interface{ Menu | ContextMenu }](world *ecs.World, owner ecs.Entity, row ControlOptions, labels []string, radius CornerRadius, theme Theme, open bool) {
	top := row.Y
	for i, label := range labels {
		row.Y = top + row.Height*float32(i)
		item := spawnControlChild(world, owner, row, radius, theme.Surface)
		_ = world.Insert(item, Item[T]{Owner: owner, Index: i, Label: label})
		text := spawnText[ItemPart](world, item, menuTextPaddingX, 0, label, theme)
		centerTextVertically(world, text, row.Height)
		setVisible(world, item, open)
	}
}

func SpawnCheckbox(world *ecs.World, opts CheckboxOptions) ecs.Entity {
	enableWidget[Toggle[bool]](world)
	theme := ThemeForWorld(world, opts.Theme)
	root := ControlOptions{X: opts.X, Y: opts.Y, Width: opts.Width, Height: opts.Height, StackIndex: theme.StackIndex, Disabled: opts.Disabled, PassThrough: opts.PassThrough}
	bundle := newInteractiveBundle(root, 2)
	bundle.Put(Content[string]{Value: opts.Label})
	bundle.Put(Typography{FontSize: opts.FontSize, DPI: opts.DPI})
	entity := world.Spawn(bundle)
	_ = world.Insert(entity, Toggle[bool]{Value: opts.Checked, On: true})
	putStyleOverride(world, entity, opts.Style)
	boxSize := checkboxBoxSize(opts.Height)
	boxY := (opts.Height - boxSize) * 0.5
	track := spawnSurfacePart[TrackPart](world, entity, 0, boxY, boxSize, boxSize, theme.Surface, theme.StackIndex)
	setCornerRadius(world, track, opts.Radius)
	spawnSurfacePart[KnobPart](world, entity, 0, boxY, boxSize, boxSize, theme.Primary, theme.StackIndex+1)
	spawnText[LabelPart](world, entity, boxSize+12, textBaseline(opts.Height), opts.Label, theme)
	return entity
}

func SpawnSelector(world *ecs.World, opts SelectorOptions) ecs.Entity {
	entity := spawnAnchor(world, opts.X, opts.Y)
	_ = BindSelector(world, entity, opts)
	return entity
}

// BindSelector builds a data-driven selector on an existing UI entity.
// Its list and option entities are runtime-owned and hidden until opened.
func BindSelector(world *ecs.World, entity ecs.Entity, opts SelectorOptions) error {
	if world == nil || entity == 0 {
		return errors.New("UI selector target is invalid")
	}
	if world.Has[Selector](entity) {
		return errors.New("UI selector target " + strconv.FormatUint(uint64(entity), 10) + " is already bound")
	}
	theme := ThemeForWorld(world, opts.Theme)
	icon := iconWithFallback(opts.Icon, "v")
	itemHeight := opts.ItemHeight
	if itemHeight <= 0 {
		itemHeight = opts.Height
	}
	selected := opts.Selected
	if selected < 0 || selected >= len(opts.Options) {
		selected = -1
	}
	if err := BindControl(world, entity, ControlOptions{
		Width: opts.Width, Height: opts.Height, StackIndex: theme.StackIndex,
		Disabled: opts.Disabled, PassThrough: opts.PassThrough,
	}, Selector{
		Label: opts.Label, Selected: selected, Icon: icon, ItemHeight: itemHeight,
		ListHeight: opts.ListHeight, Upward: opts.Upward, StackIndex: theme.StackIndex,
	}); err != nil {
		return err
	}
	var children []ecs.Entity
	for child, row := range world.Query[Relation[SurfaceStyle]](ecs.With[Part[BodyPart]]()).All {
		if child != entity && row.Ref().Owner == entity {
			children = append(children, child)
		}
	}
	for _, child := range children {
		_ = world.Insert(child, opts.Radius)
	}
	spawnControlBody(world, entity, opts.Width, opts.Height, theme.Surface, theme.StackIndex, opts.Radius)
	setCornerRadius(world, entity, opts.Radius)
	spawnJoinedEdges(world, entity, opts.JoinLeft, opts.JoinRight, theme)
	putStyleOverride(world, entity, opts.Style)
	spawnText[LabelPart](world, entity, 12, textBaseline(opts.Height), selectorLabel(opts.Label, opts.Options, selected), theme)
	spawnIcon(world, entity, opts.Width-26, textBaseline(opts.Height), icon, theme)
	list := spawnAnchor(world, 0, opts.Height)
	_ = world.Insert(list, scene.Parent{Entity: entity})
	setUIStackIndex(world, list, selectorPopupStackBase)
	_ = world.Insert(list, SelectorList{Selector: entity})
	_ = world.Insert(list, scene.ClipRect2D{Width: opts.Width, Height: opts.ListHeight})
	_ = world.Insert(list, scene.Size2D{Width: opts.Width, Height: opts.ListHeight})
	_ = world.Insert(list, scene.UIScroll{Position: mgl32.Vec2{0, -opts.ScrollY}, WheelStep: itemHeight, ConsumeWheel: true, Vertical: true})
	popup := &selectorPopup{list: list, theme: theme, labels: slices.Clone(opts.Options), radius: opts.Radius, passThrough: opts.PassThrough}
	popup.parts = spawnSelectorSurfaces(world, list, opts.Width, opts.ListHeight, theme.Surface, opts.Radius)
	height := float32(popup.count()) * itemHeight
	if opts.ListHeight > 0 {
		height = min(height, opts.ListHeight)
	}
	popup.bind(world, entity, opts.Width, itemHeight, height)
	setVisible(world, list, false)
	return nil
}

func spawnSelectorSurfaces(world *ecs.World, list ecs.Entity, width, height float32, fill graphics.ColorRGBA, radius CornerRadius) [3]ecs.Entity {
	panel := spawnSelectorSurface[SelectorPanelPart](world, list, width, height, fill, radius, selectorPopupStackBase+1)
	scene.SetUIShapeFragments2D(world, panel, []scene.UIShapeFragment2D{{StackOffset: 3}})
	return [3]ecs.Entity{
		panel,
		spawnSelectorSurface[SelectorScrollTrackPart](world, list, 0, 0, graphics.ColorRGBA{}, radius, selectorPopupStackBase+3),
		spawnSelectorSurface[SelectorScrollThumbPart](world, list, 0, 0, graphics.ColorRGBA{}, radius, selectorPopupStackBase+4),
	}
}

func spawnSelectorSurface[P interface {
	SelectorPanelPart | SelectorScrollTrackPart | SelectorScrollThumbPart
}](world *ecs.World, list ecs.Entity, width, height float32, fill graphics.ColorRGBA, radius CornerRadius, stack int) ecs.Entity {
	shape := scene.RoundedRectShape2D(fill, radius.pixels(width, height))
	bundle := newSurfacePartBundle[P](list, 0, 0, width, height, shape, stack, 1)
	bundle.Put(radius)
	return world.Spawn(bundle)
}

func SpawnTab(world *ecs.World, opts TabOptions) ecs.Entity {
	theme := ThemeForWorld(world, opts.Theme)
	headerHeight := opts.HeaderHeight
	if headerHeight == 0 {
		headerHeight = 36
	}
	selected := opts.Selected
	if len(opts.Items) == 0 {
		selected = -1
	} else if selected < 0 || selected >= len(opts.Items) {
		selected = 0
	}
	entity := spawnBox(world, opts.X, opts.Y, opts.Width, opts.Height, theme.StackIndex, theme.Background)
	setCornerRadius(world, entity, opts.Radius)
	_ = world.Insert(entity, scene.InputBlocker2D{Width: opts.Width, Height: opts.Height, PassThrough: opts.PassThrough})
	enableWidget[Tab](world)
	_ = world.Insert(entity, Tab{
		Selected:     selected,
		Width:        opts.Width,
		Height:       opts.Height,
		HeaderHeight: headerHeight,
		Highlight:    colorOr(opts.Highlight, theme.Accent),
		ItemBorders:  opts.ItemBorders,
	})
	putStyleOverride(world, entity, opts.Style)
	border := spawnSurfacePart[FrameBorderPart](world, entity, 0, 0, opts.Width, headerHeight, graphics.ColorRGBA{}, theme.StackIndex+3)
	setCornerRadius(world, border, opts.Radius)
	if len(opts.Items) == 0 {
		return entity
	}
	itemWidth := opts.Width / float32(len(opts.Items))
	for i, spec := range opts.Items {
		row := ControlOptions{X: float32(i) * itemWidth, Width: itemWidth, Height: headerHeight, StackIndex: theme.StackIndex + 1, Disabled: spec.Disabled, PassThrough: opts.PassThrough}
		item := spawnControlChild(world, entity, row, opts.Radius, theme.Surface)
		_ = world.Insert(item, TabItem{Tabs: entity, Index: i, Label: spec.Label, Icon: spec.Icon, Disabled: spec.Disabled})
		_ = world.Insert(item, scene.UIPaint2D{})
		if opts.Radius > 0 || opts.Radius == Circle {
			spawnJoinedEdges(world, item, i > 0, i+1 < len(opts.Items), theme)
		}
		labelX := textIconX
		iconText := spawnIcon(world, item, textIconX, 0, spec.Icon, theme)
		centerTextVertically(world, iconText, headerHeight)
		if iconWidth := measureIconWidth(theme, spec.Icon); iconWidth > 0 {
			labelX += iconWidth + textIconGap
		}
		labelText := spawnText[ItemPart](world, item, labelX, 0, spec.Label, theme)
		centerTextVertically(world, labelText, headerHeight)
	}
	return entity
}

func spawnJoinedEdge(world *ecs.World, owner ecs.Entity, side joinedEdgeSide, theme Theme) {
	bundle := newSurfaceBundle(scene.NewUITransform(), 0, 0, scene.RoundedRectShape2D(theme.Surface, 0), theme.StackIndex+1, 3)
	bundle.Put(scene.Parent{Entity: owner})
	bundle.Put(joinedEdge{Owner: owner, Side: side})
	if side == joinedEdgeLeftRight {
		bundle.Put(make(scene.UIVisualRects2D, 0, 2))
	}
	world.Spawn(bundle)
}

func spawnJoinedEdges(world *ecs.World, owner ecs.Entity, left, right bool, theme Theme) {
	switch {
	case left && right:
		spawnJoinedEdge(world, owner, joinedEdgeLeftRight, theme)
	case left:
		spawnJoinedEdge(world, owner, joinedEdgeLeft, theme)
	case right:
		spawnJoinedEdge(world, owner, joinedEdgeRight, theme)
	}
}

func SpawnTabPanel(world *ecs.World, tabs ecs.Entity, opts TabPanelOptions) ecs.Entity {
	tab := world.GetRef[Tab](tabs)
	if tab == nil {
		return 0
	}
	theme := ThemeForWorld(world, opts.Theme)
	height := tab.Height - tab.HeaderHeight
	if height < 0 {
		height = 0
	}
	entity := spawnBox(world, 0, tab.HeaderHeight, tab.Width, height, theme.StackIndex, alphaColor(theme.Surface, 0.32))
	setCornerRadius(world, entity, opts.Radius)
	_ = world.Insert(entity, scene.InputBlocker2D{Width: tab.Width, Height: height, PassThrough: opts.PassThrough})
	_ = world.Insert(entity, scene.Parent{Entity: tabs})
	_ = world.Insert(entity, TabPanel{Tabs: tabs, Index: opts.Index})
	putStyleOverride(world, entity, opts.Style)
	setVisible(world, entity, tab.Selected == opts.Index)
	return entity
}

func SpawnProgress(world *ecs.World, opts ProgressOptions) ecs.Entity {
	enableWidget[Progress](world)
	theme := ThemeForWorld(world, opts.Theme)
	root := ControlOptions{X: opts.X, Y: opts.Y, Width: opts.Width, Height: opts.Height, StackIndex: theme.StackIndex, PassThrough: opts.PassThrough}
	entity := world.Spawn(newColorControlBundle(root, opts.Radius, theme.Surface, 0))
	fill := spawnBox(world, 0, 0, 0, opts.Height, theme.StackIndex+1, theme.Accent)
	setCornerRadius(world, fill, opts.Radius)
	_ = world.Insert(fill, scene.Parent{Entity: entity})
	_ = world.Insert(fill, Relation[Progress]{Owner: entity})
	_ = world.Insert(fill, Part[FillPart]{})
	thumbSize := opts.ThumbSize
	if thumbSize <= 0 {
		thumbSize = max(opts.Height+6, 14)
	}
	handle := ControlOptions{X: -thumbSize * .5, Y: (opts.Height - thumbSize) * .5, Width: thumbSize, Height: thumbSize, StackIndex: theme.StackIndex + 2, PassThrough: opts.PassThrough}
	thumb := spawnControlChild(world, entity, handle, Circle, theme.Text)
	_ = world.Insert(thumb, ProgressThumb{Progress: entity})
	setVisible(world, thumb, opts.Slider && !opts.Indeterminate)
	_ = world.Insert(entity, Progress{
		Min: opts.Min, Max: opts.Max, Value: opts.Value, Indeterminate: opts.Indeterminate,
		Slider: opts.Slider, Fill: fill, Thumb: thumb,
	})
	putStyleOverride(world, entity, opts.Style)
	return entity
}

func SpawnScrollArea(world *ecs.World, opts ScrollAreaOptions) ecs.Entity {
	stackIndex := opts.Theme.StackIndex
	root := ControlOptions{X: opts.X, Y: opts.Y, Width: opts.Width, Height: opts.Height, StackIndex: stackIndex, PassThrough: opts.PassThrough}
	entity := world.Spawn(newInteractiveBundle(root, 0))
	area := ScrollArea{
		ReserveScrollbarSpace: opts.ReserveScrollbarSpace,
		ContentWidth:          opts.ContentWidth,
		ContentHeight:         opts.ContentHeight,
		Controlled:            opts.Controlled,
		DisableDrag:           opts.DisableDrag,
		WheelStep:             opts.WheelStep,
		BarSize:               opts.BarSize,
		MinThumbSize:          opts.MinThumbSize,
		ThumbBarSize:          opts.ThumbBarSize,
		HoverBarSize:          opts.HoverBarSize,
		ScrollBarStackIndex:   opts.ScrollBarStackIndex,
	}
	_ = area.bindControl(world, entity, root)
	SetScrollAreaOffset(world, entity, mgl32.Vec2{opts.ScrollX, opts.ScrollY})
	putStyleOverride(world, entity, opts.Style)
	spawnScrollParts(world, entity, stackIndex, scene.ClipExempt2D{ParentOnly: true}, &opts.Radius)
	return entity
}

func spawnScrollParts(world *ecs.World, owner ecs.Entity, stack int, clip scene.ClipExempt2D, radius *CornerRadius) {
	spawnScrollPart[ScrollTrackHorizontalPart](world, owner, stack, clip, radius)
	spawnScrollPart[ScrollTrackVerticalPart](world, owner, stack, clip, radius)
	spawnScrollPart[ScrollThumbHorizontalPart](world, owner, stack+1, clip, radius)
	spawnScrollPart[ScrollThumbVerticalPart](world, owner, stack+1, clip, radius)
}

func spawnScrollPart[P interface {
	ScrollTrackHorizontalPart | ScrollTrackVerticalPart | ScrollThumbHorizontalPart | ScrollThumbVerticalPart
}](world *ecs.World, owner ecs.Entity, stack int, clip scene.ClipExempt2D, radius *CornerRadius) {
	bundle := newSurfacePartBundle[P](owner, 0, 0, 0, 0, scene.RoundedRectShape2D(graphics.ColorRGBA{}, 0), stack, 2)
	if radius != nil {
		bundle.Put(*radius)
	}
	bundle.Put(clip)
	world.Spawn(bundle)
}

func SpawnScrollContent(world *ecs.World, area ecs.Entity, x, y float32) ecs.Entity {
	entity := spawnAnchor(world, x, y)
	_ = world.Insert(entity, scene.Parent{Entity: area})
	enableWidget[ScrollContent](world)
	_ = world.Insert(entity, ScrollContent{Area: area, X: x, Y: y})
	return entity
}

// Extend copies only entries. Spawn copies each component value into the
// entity's own column, so transforms and visibility stay independent.
var (
	uiDefaults     ecs.Bundle
	uiDefaultsOnce sync.Once
)

func initUIDefaults() {
	uiDefaults = ecs.NewBundle(3)
	uiDefaults.Put(scene.UIGlobalTransform{})
	uiDefaults.Put(scene.Visibility{Visible: true})
	uiDefaults.Put(scene.AnchorTopLeft)
}

func newUIBundle(transform scene.UITransform, stackIndex, capacity int) ecs.Bundle {
	bundle := ecs.NewBundle(capacity)
	bundle.Put(transform)
	uiDefaultsOnce.Do(initUIDefaults)
	bundle.Extend(uiDefaults)
	bundle.Put(scene.UIStackIndex(stackIndex))
	return bundle
}

func newInteractiveBundle(opts ControlOptions, additional int) ecs.Bundle {
	bundle := newUIBundle(scene.UITransformFromXY(opts.X, opts.Y), opts.StackIndex, 9+additional)
	size, target := opts.components()
	bundle.Put(size)
	bundle.Put(Control{})
	bundle.Put(target)
	bundle.Put(scene.InputState2D{})
	return bundle
}

func interactiveSurfaceBundle(opts ControlOptions, color graphics.ColorRGBA) ecs.Bundle {
	bundle := newInteractiveBundle(opts, 7)
	putPlainSurface(&bundle, scene.RoundedRectShape2D(color, 0))
	return bundle
}

func newControlBodyBundle(opts ControlOptions, radius CornerRadius, surface *SurfaceStyle, additional int) ecs.Bundle {
	bundle := newInteractiveBundle(opts, 6+additional)
	pixels := radius.pixels(opts.Width, opts.Height)
	putSurface(&bundle, withSurfaceRadius(surface.Background, pixels), surface.Image, withSurfaceRadius(surface.Border, pixels))
	bundle.Put(radius)
	bundle.Put(Part[BodyPart]{})
	bundle.PutEntity(func(entity ecs.Entity) Relation[SurfaceStyle] { return Relation[SurfaceStyle]{Owner: entity} })
	return bundle
}

func newColorControlBundle(opts ControlOptions, radius CornerRadius, color graphics.ColorRGBA, additional int) ecs.Bundle {
	surface := ColorSurface(color)
	surface.Image = scene.NewUIImage2D(nil)
	return newControlBodyBundle(opts, radius, &surface, additional)
}

func spawnControlChild(world *ecs.World, owner ecs.Entity, opts ControlOptions, radius CornerRadius, color graphics.ColorRGBA) ecs.Entity {
	bundle := newColorControlBundle(opts, radius, color, 1)
	bundle.Put(scene.Parent{Entity: owner})
	return world.Spawn(bundle)
}

func spawnAnchor(world *ecs.World, x, y float32) ecs.Entity {
	transform := scene.NewUITransform()
	transform.Translation.X.Value = x
	transform.Translation.Y.Value = y
	spawner := world.NewSpawner4[scene.UITransform, scene.UIGlobalTransform, scene.Visibility, scene.Anchor]()
	return spawner.Spawn(transform, scene.UIGlobalTransform{}, scene.Visibility{Visible: true}, scene.AnchorTopLeft)
}

func spawnBox(world *ecs.World, x, y, width, height float32, stackIndex int, color graphics.ColorRGBA) ecs.Entity {
	return world.Spawn(newSurfaceBundle(scene.UITransformFromXY(x, y), width, height, scene.RoundedRectShape2D(color, 0), stackIndex, 0))
}

func newSurfaceBundle(transform scene.UITransform, width, height float32, shape scene.Shape2D, stackIndex, additional int) ecs.Bundle {
	bundle := newUIBundle(transform, stackIndex, 9+additional)
	bundle.Put(scene.Size2D{Width: width, Height: height})
	putPlainSurface(&bundle, shape)
	return bundle
}

func putPlainSurface(bundle *ecs.Bundle, shape scene.Shape2D) {
	putSurface(bundle, shape, scene.NewUIImage2D(nil), scene.Shape2D{})
}

func putSurface(bundle *ecs.Bundle, background scene.Shape2D, image scene.UIImage2D, border scene.Shape2D) {
	bundle.Put(scene.NewUIShape2D[scene.UIBackground](background))
	bundle.Put(image)
	bundle.Put(scene.NewUIShape2D[scene.UIBorder](border))
}

func setCornerRadius(world *ecs.World, entity ecs.Entity, radius CornerRadius) {
	_ = world.Insert(entity, radius)
	size, _ := world.Get[scene.Size2D](entity)
	pixels := radius.pixels(size.Width, size.Height)
	if background := world.GetMut[scene.UIShape2D[scene.UIBackground]](entity); background != nil && background.Shape.Kind == render.ShapeRoundedRect {
		background.Shape.Radius = pixels
	}
	if border := world.GetMut[scene.UIShape2D[scene.UIBorder]](entity); border != nil && border.Shape.Kind == render.ShapeRoundedRect {
		border.Shape.Radius = pixels
	}
}

func newSurfacePartBundle[P any](parent ecs.Entity, x, y, width, height float32, shape scene.Shape2D, stackIndex, additional int) ecs.Bundle {
	bundle := newSurfaceBundle(scene.UITransformFromXY(x, y), width, height, shape, stackIndex, 3+additional)
	bundle.Put(scene.Parent{Entity: parent})
	bundle.Put(Relation[SurfaceStyle]{Owner: parent})
	bundle.Put(Part[P]{})
	return bundle
}

func spawnSurfacePart[P any](world *ecs.World, parent ecs.Entity, x, y, width, height float32, color graphics.ColorRGBA, stackIndex int) ecs.Entity {
	return world.Spawn(newSurfacePartBundle[P](parent, x, y, width, height, scene.RoundedRectShape2D(color, 0), stackIndex, 0))
}

func spawnControlBody(world *ecs.World, owner ecs.Entity, width, height float32, color graphics.ColorRGBA, stackIndex int, radius CornerRadius) ecs.Entity {
	bundle := newSurfacePartBundle[BodyPart](owner, 0, 0, width, height, scene.RoundedRectShape2D(color, radius.pixels(width, height)), stackIndex, 1)
	bundle.Put(radius)
	return world.Spawn(bundle)
}

type nativeFieldVisuals struct {
	caret, selection ecs.Entity
}

func spawnText[P any](world *ecs.World, parent ecs.Entity, x, y float32, value string, theme Theme) ecs.Entity {
	bundle := textPartBundle(parent, x, y, value, theme, 1)
	bundle.Put(Part[P]{})
	return world.Spawn(bundle)
}

func textPartBundle(parent ecs.Entity, x, y float32, value string, theme Theme, additional int) ecs.Bundle {
	text := scene.NewText2D(value)
	text.Font = theme.Font
	text.FontSize = theme.FontSize
	text.DPI = theme.DPI
	text.Color = theme.Text
	bundle := newUIBundle(scene.UITransformFromXY(x, y), theme.StackIndex+2, 8+additional)
	bundle.Put(scene.Parent{Entity: parent})
	bundle.Put(text)
	bundle.Put(Relation[scene.Text2D]{Owner: parent})
	return bundle
}

func setUIStackIndex(world *ecs.World, entity ecs.Entity, stackIndex int) {
	if world.Has[scene.UIStackIndex](entity) {
		world.SetIfChanged(entity, scene.UIStackIndex(stackIndex))
		return
	}
	_ = world.Insert(entity, scene.UIStackIndex(stackIndex))
}

func setVisible(world *ecs.World, entity ecs.Entity, visible bool) {
	world.SetIfChanged(entity, scene.Visibility{Visible: visible})
}

func centerTextVertically(world *ecs.World, entity ecs.Entity, height float32) {
	text := world.GetRef[scene.Text2D](entity)
	transform := world.GetRef[scene.UITransform](entity)
	if (text == nil) || (transform == nil) {
		return
	}
	_, lineHeight, ok := scene.MeasureTextValue2D(text, text.Value)
	if ok {
		next := *transform
		next.Translation.Y.Value = (height - lineHeight) * 0.5
		world.SetIfChanged(entity, next)
	}
}

func menuPadding(value float32) float32 {
	if value <= 0 {
		return defaultMenuPad
	}
	return value
}

func measuredMenuWidth(theme Theme, minWidth, padding float32, trigger string, labels []string) float32 {
	var width float32
	if trigger != "" {
		width, _ = measureLabel(theme, trigger)
	}
	for _, label := range labels {
		itemWidth, _ := measureLabel(theme, label)
		width = max(width, itemWidth)
	}
	return max(minWidth, width+menuTextPaddingX*2+padding*2)
}

func textBaseline(height float32) float32 {
	if height <= 24 {
		return 4
	}
	return (height - 20) * 0.5
}

func inputDisplay(value, placeholder string, password, focused bool, composition string, caret int) string {
	display := value
	if composition != "" {
		byteIndex := runeByteIndex(value, max(caret, 0))
		display = value[:byteIndex] + composition + value[byteIndex:]
	}
	if display == "" && !focused {
		return placeholder
	}
	if password {
		return strings.Repeat("*", utf8.RuneCountInString(display))
	}
	return display
}

func numberInputStepButtonWidth(value float32) float32 {
	if value <= 0 {
		return 18
	}
	return value
}

func stepButtonTextX(width float32) float32 {
	if width <= 12 {
		return 3
	}
	return width*0.5 - 4
}

func stepButtonTextY(height float32) float32 {
	if height <= 18 {
		return 0
	}
	return (height - 16) * 0.5
}

func checkboxBoxSize(height float32) float32 {
	if height <= 0 {
		return 20
	}
	boxSize := height * 0.56
	if boxSize < 18 {
		return 18
	}
	if boxSize > 22 {
		return 22
	}
	return boxSize
}

func selectorLabel(label string, options []string, selected int) string {
	if selected >= 0 && selected < len(options) {
		return options[selected]
	}
	return label
}

func sizeOr(value, fallback float64) float64 {
	if value == 0 {
		return fallback
	}
	return value
}
