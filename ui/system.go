package ui

import (
	"cmp"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/internal/smallsort"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/text/piecetree"
	"github.com/onix-engine/onix/ui/html"
)

type tabParentChild struct {
	parent ecs.Entity
	child  ecs.Entity
}

func compareTabParentChild(a, b tabParentChild) int {
	if byParent := cmp.Compare(a.parent, b.parent); byParent != 0 {
		return byParent
	}
	return cmp.Compare(a.child, b.child)
}

type tabChildRange struct {
	start int
	end   int
}

type tabHierarchyScratch struct{}
type tabHierarchy struct {
	ranges      map[ecs.Entity]tabChildRange
	children    []tabParentChild
	versions    [2]uint64
	initialized bool
}
type iconWidthsScratch struct{}
type menuWidthsScratch struct{}
type contextMenuWidthsScratch struct{}
type selectorItemLayout struct {
	size    scene.Size2D
	scrollY float32
	visible bool
	hasList bool
}
type selectorMetrics struct {
	itemMetrics
	layout selectorItemLayout
}
type itemMetricsControl interface{ Menu | ContextMenu | Selector }
type itemMetricsScratch[K itemMetricsControl] struct{}
type focusedInputReaderTag struct{}
type htmlFocusCandidatesScratch struct{}
type buttonGroupPositionsScratch struct{}
type buttonGroupPositionKey struct {
	group ecs.Entity
	index int
}

type htmlFocusCandidate struct {
	entity   ecs.Entity
	tabIndex int
	order    uint32
}

type itemMetrics struct {
	count int
	width float32
}

type syncMetrics struct {
	menus        map[ecs.Entity]itemMetrics
	contextMenus map[ecs.Entity]itemMetrics
	selectors    map[ecs.Entity]selectorMetrics
	labelWidths  map[ecs.Entity]float32
}

func FocusedInputSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "dispatch_focused_input"
	}
	return ecs.SystemConfig{Name: name, System: dispatchFocusedInput}
}

func dispatchFocusedInput(context *ecs.SystemContext) error {
	world := context.World
	if world == nil {
		return nil
	}
	state, ok := world.GetResource[*input.State]()
	if !ok || state == nil {
		return nil
	}
	focus, ok := world.GetResource[*scene.InputFocus]()
	if !ok || focus == nil || focus.Keyboard == 0 {
		return nil
	}
	if !world.IsAlive(focus.Keyboard) {
		focus.Keyboard = 0
		return nil
	}
	reader := context.Local[focusedInputReaderTag, ecs.MessageReader[input.Event]]()
	for event := range reader.All(world) {
		if !scene.IsInteractive(world, focus.Keyboard) || state.EventConsumed(event.Seq) || !focusedInputEventKind(event.Kind) {
			continue
		}
		dispatch := scene.FocusedInputContext{World: world, Entity: focus.Keyboard, Event: *event}
		if handler := world.GetRef[scene.FocusedInputHandler](focus.Keyboard); handler != nil && handler.Handle != nil {
			handler.Handle(&dispatch)
		}
		if world.Has[TextField](focus.Keyboard) {
			dispatch.Handled = true
		}
		if dispatch.Handled {
			state.ConsumeEvent(event.Seq)
		}
		world.WriteMessage(scene.FocusedInputEvent{Entity: focus.Keyboard, Event: *event, Handled: dispatch.Handled})
	}
	return nil
}

func focusedInputEventKind(kind input.EventKind) bool {
	switch kind {
	case input.EventKeyDown, input.EventKeyUp, input.EventTextInput, input.EventTextComposition, input.EventTextCommand, input.EventTextSelection:
		return true
	default:
		return false
	}
}

type widgetInputHandlers struct {
	reset   func(*ecs.World)
	press   func(*ecs.World, ecs.Entity)
	pointer func(*ecs.World, *uiEventState, *scene.InputEvent)
	wheel   func(*ecs.World, ecs.Entity, float32) bool
}

func update(context *ecs.SystemContext) error {
	return updateControlInput(context, &textEditingInput, &widgetInputHandlers{
		reset: resetWidgetFrameState, press: dismissContextMenus,
		pointer: updateWidgetPointer, wheel: updateFocusedNumberInputWheel,
	})
}

func updateForms(context *ecs.SystemContext) error {
	if htmlfeatures.TextEditing {
		return updateControlInput(context, &textEditingInput, nil)
	}
	return updateControlInput(context, nil, nil)
}

func dismissContextMenus(world *ecs.World, picked ecs.Entity) {
	if !isContextMenuPick(world, picked) {
		closeContextMenus(world)
	}
}

func updateWidgetPointer(world *ecs.World, state *uiEventState, event *scene.InputEvent) {
	updateVirtualJoystickInput(world, event)
	switch event.Kind {
	case scene.InputEventPress, scene.InputEventMove:
		if progress, ok := sliderProgressOwner(world, event.Entity); ok {
			updateSliderProgressValue(world, progress, event.X, event.Y)
		}
		if event.Kind == scene.InputEventPress && isSelectorPick(world, event.Entity) && !isHTMLActivationTarget(world, event.Entity) {
			activate(world, event.Entity)
			state.ActivatedOnPress = event.Entity
		}
	case scene.InputEventTap:
		if state.ActivatedOnPress == event.Entity {
			state.ActivatedOnPress = 0
		} else {
			activate(world, event.Entity)
		}
	case scene.InputEventCancel:
		state.ActivatedOnPress = 0
	}
}

type textEditingHandlers struct {
	press  func(*ecs.World, *uiEventState, *scene.InputEvent, *input.State)
	move   func(*ecs.World, *uiEventState, float32, float32)
	wheel  func(*ecs.World, ecs.Entity, float32, float32) bool
	finish func(*ecs.World, *uiEventState, *input.State, bool)
}

var textEditingInput = textEditingHandlers{
	press: pressTextField, move: moveTextSelection, wheel: updateTextareaWheel, finish: finishTextEditing,
}

func updateControlInput(context *ecs.SystemContext, editing *textEditingHandlers, widgets *widgetInputHandlers) error {
	world := context.World
	if world == nil {
		return nil
	}
	if editing != nil {
		ensureTextFieldCaches(world)
	}
	uiInputState, ok := world.GetResource[*input.State]()
	if !ok || uiInputState == nil {
		return nil
	}
	state, ok := world.GetResource[*uiEventState]()
	if !ok || state == nil {
		state = &uiEventState{}
		world.InsertResource(state)
	}
	pointer := uiInputState.Pointer()
	if state.Focused != 0 && !scene.IsInteractive(world, state.Focused) {
		focus(world, state, 0)
	}

	if editing != nil {
		resetTextFieldFrameState(world)
	}
	if widgets != nil {
		widgets.reset(world)
	}
	keyboardHandled := false
	if handler := world.GetRef[TextFieldKeyHandler](state.Focused); handler != nil && handler.Handle != nil {
		keyboardHandled = handler.Handle(uiInputState)
	}
	if !keyboardHandled {
		updateHTMLKeyboard(world, state.Focused, uiInputState)
	}
	pressDispatched := false
	for event := range state.InputEvents.All(world) {
		if event.Entity != 0 && !scene.IsInteractive(world, event.Entity) {
			continue
		}
		if event.Kind == scene.InputEventPress {
			pressDispatched = true
			if widgets != nil {
				widgets.press(world, event.Entity)
			}
			closeOtherSelectors(world, event.Entity)
		}
		if event.Handled {
			continue
		}
		uiTarget := world.Has[scene.UIGlobalTransform](event.Entity) || world.Has[Control](event.Entity)
		if widgets != nil {
			widgets.pointer(world, state, event)
		}
		switch event.Kind {
		case scene.InputEventWheel:
			handled := editing != nil && editing.wheel(world, event.Entity, event.WheelX, event.WheelY)
			if !handled && widgets != nil {
				handled = widgets.wheel(world, state.Focused, event.WheelY)
			}
			if handled {
				uiInputState.ConsumePointerWheel()
			}
		case scene.InputEventPress:
			if editing != nil {
				editing.press(world, state, event, uiInputState)
			} else {
				focus(world, state, focusTarget(world, event.Entity))
			}
		case scene.InputEventMove:
			if editing != nil {
				editing.move(world, state, event.X, event.Y)
			}
		case scene.InputEventRelease, scene.InputEventCancel:
			if editing != nil {
				setSelecting(world, state.Focused, false)
			}
		}
		if uiTarget && !((event.Kind == scene.InputEventTap || event.Kind == scene.InputEventPress && isSelectorPick(world, event.Entity)) && isHTMLActivationTarget(world, event.Entity)) {
			event.Handled = true
		}
	}
	if !keyboardHandled && uiInputState.KeyPressed(input.KeyTab) &&
		!uiInputState.KeyHeld(input.KeyLeftControl) && !uiInputState.KeyHeld(input.KeyRightControl) &&
		!uiInputState.KeyHeld(input.KeyLeftSuper) && !uiInputState.KeyHeld(input.KeyRightSuper) &&
		!uiInputState.KeyHeld(input.KeyLeftAlt) && !uiInputState.KeyHeld(input.KeyRightAlt) {
		textarea, ok := world.Get[Textarea](state.Focused)
		if !ok || !textarea.CaptureTab {
			focusNextHTMLElement(world, state, uiInputState.KeyHeld(input.KeyLeftShift) || uiInputState.KeyHeld(input.KeyRightShift))
		}
	}
	if pointer.Pressed && !pressDispatched {
		if widgets != nil {
			widgets.press(world, 0)
		}
		closeOtherSelectors(world, 0)
	}
	if editing != nil {
		editing.finish(world, state, uiInputState, keyboardHandled)
	} else if !keyboardHandled && state.Focused != 0 && scene.IsInteractive(world, state.Focused) {
		blurredByEscape(world, uiInputState)
	}
	return nil
}

func blurredByEscape(world *ecs.World, inputState *input.State) bool {
	if !inputState.KeyPressed(input.KeyEscape) || inputState.KeyPressedDuringComposition(input.KeyEscape) {
		return false
	}
	if state, ok := world.GetResource[*uiEventState](); ok && state != nil {
		focus(world, state, 0)
	}
	return true
}

func pressTextField(world *ecs.World, state *uiEventState, event *scene.InputEvent, uiInputState *input.State) {
	focused := focusTarget(world, event.Entity)
	selected := false
	scrolling := focused != 0 && world.Has[Textarea](focused) && beginTextareaScrollDrag(world, focused, event.X, event.Y)
	if !scrolling {
		focus(world, state, focused)
	}
	if scrolling {
		resetInputClick(state)
		setSelecting(world, focused, false)
	} else if uiInputState.Pointer().Device == input.PointerDeviceMouse && !world.Has[NumberInputStep](event.Entity) {
		selected = selectOnInputDoubleClick(world, state, focused, event.X, event.Y, time.Now())
	} else {
		resetInputClick(state)
	}
	if focused != 0 && !scrolling {
		if selected {
			field, _ := world.Get[TextField](focused)
			uiInputState.SetTextInputSelection(field.Anchor, field.Caret)
			setSelecting(world, focused, false)
		} else {
			setCaretFromInput(world, focused, event.X, event.Y, false)
			setSelecting(world, focused, true)
		}
	}
}

func moveTextSelection(world *ecs.World, state *uiEventState, x, y float32) {
	if state.Focused != 0 && textFieldSelecting(world, state.Focused) {
		setCaretFromInput(world, state.Focused, x, y, true)
	}
}

func finishTextEditing(world *ecs.World, state *uiEventState, uiInputState *input.State, keyboardHandled bool) {
	updateTextareaScrollDrags(world, uiInputState)
	if !keyboardHandled {
		editFocused(world, state.Focused, uiInputState)
	}
	pointer := uiInputState.Pointer()
	if pointer.Down && (pointer.DeltaX != 0 || pointer.DeltaY != 0) {
		moveTextSelection(world, state, pointer.X, pointer.Y)
	}
}

func updateTextareaWheel(world *ecs.World, entity ecs.Entity, wheelX, wheelY float32) bool {
	if wheelX == 0 && wheelY == 0 {
		return false
	}
	geometry, ok := textareaScrollGeometryFor(world, entity)
	if !ok {
		return false
	}
	textarea := world.GetMut[Textarea](entity)
	if textarea == nil {
		return false
	}
	// Chromium chains a wheel its target cannot absorb to the nearest scrollable
	// ancestor, so a direction already at its limit must stay unhandled.
	step := scrollWheelStep(textarea.WheelStep)
	nextX := min(max(textarea.ScrollX-wheelX*step, 0), max(geometry.contentWidth-geometry.viewportWidth, 0))
	if textarea.DisableHorizontalScroll {
		nextX = 0
	}
	nextY := min(max(textarea.ScrollY-wheelY*step, 0), max(geometry.contentHeight-geometry.viewportHeight, 0))
	if nextX == textarea.ScrollX && nextY == textarea.ScrollY {
		return false
	}
	textarea.ScrollX, textarea.ScrollY = nextX, nextY
	return true
}

func updateFocusedNumberInputWheel(world *ecs.World, entity ecs.Entity, wheelY float32) bool {
	if entity == 0 || wheelY == 0 {
		return false
	}
	config, ok := world.Get[NumberInput](entity)
	if !ok {
		return false
	}
	field := world.GetMut[TextField](entity)
	if field == nil {
		return false
	}
	direction := 1
	if wheelY < 0 {
		direction = -1
	}
	next, changed := stepNumberInputValue(field.Value, config, direction)
	if !changed {
		return false
	}
	field.Value = next
	field.Caret = runeCount(next)
	if input := world.GetMut[NumberInput](entity); input != nil {
		input.Changed = true
	}
	world.WriteMessage(ChangedEvent[string]{Entity: entity, Value: next})
	return true
}

func isSelectorPick(world *ecs.World, entity ecs.Entity) bool {
	if entity == 0 {
		return false
	}
	return world.Has[Selector](entity) || world.Has[SelectorItem](entity)
}

func controlTheme(world *ecs.World) Theme {
	theme, ok := world.GetResource[Theme]()
	if ok {
		theme = themeWithDefaults(theme)
	} else {
		theme = DefaultTheme()
	}
	return theme
}

func syncWidgets(context *ecs.SystemContext) error {
	world := context.World
	if world == nil {
		return nil
	}
	theme := controlTheme(world)
	skin := skinFor(world, theme)
	ensureTextFieldCaches(world)
	syncCaretBlink(world)
	syncButtonGroups(world, skin)
	prepareScrollAreas(world)
	syncNumberInputs(world)
	syncMenuIndicators(world, skin)
	ensureButtonIcons(world, theme)
	labelWidths := syncText(world, theme)
	metrics := collectSyncMetrics(world)
	metrics.labelWidths = labelWidths
	syncMenus(world, metrics)
	syncContextMenus(world, metrics)
	syncTabs(world, skin)
	syncSelectors(world, metrics.selectors, true)
	applyUISyncVisuals(world, skin, metrics)
	return nil
}

func syncAfterLayout(context *ecs.SystemContext) error {
	world := context.World
	if world == nil {
		return nil
	}
	theme := controlTheme(world)
	skin := skinFor(world, theme)
	finalizeScrollAreas(world)
	metrics := collectSyncMetrics(world)
	metrics.labelWidths = collectButtonLabelWidths(world)
	syncSelectors(world, metrics.selectors, false)
	applyUISyncVisuals(world, skin, metrics)
	return nil
}

func applyUISyncVisuals(world *ecs.World, skin *Skin, metrics syncMetrics) {
	syncPanels(world, skin)
	syncControls(world)
	syncVirtualJoysticks(world, skin)
	syncJoinedEdges(world, skin)
	syncProgress(world, skin)
	syncImageGridSurfaces(world, skin)
	syncAuthoredTextPositions(world)
	syncSurfaceElements(world, skin, metrics)
	syncTextVisibility(world)
	syncSurfaceElementVisibility(world)
	syncControlVariants(world)
	syncAuthoredControlParts(world)
	syncInputBlockers(world)
	syncCornerRadii(world)
}
func syncInputBlockers(world *ecs.World) {
	state := world.FrameValue[syncBlockerStateTag, componentSyncState]()
	var versions [4]uint64
	versions[0], _ = world.ComponentRevision[scene.InputBlocker2D]()
	versions[1], _ = world.ComponentRevision[scene.Size2D]()
	versions[2], _ = world.ComponentRevision[scene.Text2D]()
	versions[3], _ = world.ComponentRevision[ScrollArea]()
	if state.initialized && state.versions == versions {
		return
	}
	for entity, row := range world.Query[scene.InputBlocker2D]().All {
		access := row

		blocker := *access.Ref()
		if area := world.GetRef[ScrollArea](entity); area != nil {
			blocker.Width, blocker.Height = area.Width, area.Height
		} else if text := world.GetRef[scene.Text2D](entity); text != nil {
			blocker.Width, blocker.Height, _ = scene.MeasureText2D(text)
		} else if size := world.GetRef[scene.Size2D](entity); size != nil {
			blocker.Width, blocker.Height = size.Width, size.Height
		}
		ecs.CommitComponent(access, blocker)
	}
	versions[0], _ = world.ComponentRevision[scene.InputBlocker2D]()
	state.versions, state.initialized = versions, true
}

func resetTextFieldFrameState(world *ecs.World) {
	for _, row := range world.Query[TextField]().All {
		access := row

		if access.Ref().Submitted {
			access.Mut().Submitted = false
		}
	}
}

func resetWidgetFrameState(world *ecs.World) {
	for _, row := range world.Query[NumberInput]().All {
		access := row

		if access.Ref().Changed {
			access.Mut().Changed = false
		}
	}
	for _, row := range world.Query[Toggle[bool]]().All {
		access := row

		if access.Ref().Changed {
			access.Mut().Changed = false
		}
	}
	for _, row := range world.Query[Progress]().All {
		access := row

		if access.Ref().Changed {
			access.Mut().Changed = false
		}
	}
}

func sliderProgressOwner(world *ecs.World, entity ecs.Entity) (ecs.Entity, bool) {
	if progress := world.GetRef[Progress](entity); progress != nil {
		return entity, progress.Slider && !progress.Indeterminate
	}
	if thumb := world.GetRef[ProgressThumb](entity); thumb != nil {
		if progress := world.GetRef[Progress](thumb.Progress); progress != nil {
			return thumb.Progress, progress.Slider && !progress.Indeterminate
		}
	}
	return 0, false
}

func updateSliderProgressValue(world *ecs.World, entity ecs.Entity, screenX, screenY float32) {
	progress := world.GetMut[Progress](entity)
	if progress == nil || !progress.Slider || progress.Indeterminate {
		return
	}
	transform := world.GetRef[scene.UIGlobalTransform](entity)
	control, controlOK := controlViewFor(world, entity)
	if transform == nil || !controlOK || control.Width <= 0 {
		return
	}
	x, y := inputCoordsForUI(screenX, screenY)
	local := transform.Matrix.Inv().Mul4x1(mgl32.Vec4{x, y, 0, 1})
	if local.W() == 0 {
		return
	}
	ratio := min(max(local.X()/local.W()/control.Width, float32(0)), float32(1))
	value := progress.Min + (progress.Max-progress.Min)*ratio
	if progress.Value == value {
		return
	}
	progress.Value = value
	progress.Changed = true
	world.WriteMessage(ChangedEvent[float32]{Entity: entity, Value: value})
}

func focusTarget(world *ecs.World, entity ecs.Entity) ecs.Entity {
	if step := world.GetRef[NumberInputStep](entity); step != nil {
		return step.Input
	}
	if entity != 0 && world.Has[TextField](entity) {
		return entity
	}
	if entity != 0 {
		if target, ok := world.Get[html.Focusable](entity); ok && target.Pointer {
			return entity
		}
		if owner, ok := world.Get[html.FocusOwner](entity); ok {
			if target, exists := world.Get[html.Focusable](owner.Entity); exists && target.Pointer {
				return owner.Entity
			}
		}
	}
	return 0
}

func focus(world *ecs.World, state *uiEventState, entity ecs.Entity) {
	focusWithVisibility(world, state, entity, false)
}

func focusWithVisibility(world *ecs.World, state *uiEventState, entity ecs.Entity, focusVisible bool) {
	if target, ok := world.Get[html.Focusable](entity); ok {
		focusVisible = focusVisible || target.FocusVisible
	}
	if state.Focused == entity {
		state.FocusVisible = entity != 0 && focusVisible
		if entity != 0 {
			html.SetFocusableFocusVisible(world, entity, true, focusVisible)
		}
		return
	}
	if state.Focused != 0 {
		if control := world.GetMut[htmlControlState](state.Focused); control != nil {
			control.SpacePressed = false
		}
		notified := false
		if field := world.GetMut[TextField](state.Focused); field != nil {
			field.Focused = false
			field.Composition = ""
			world.WriteMessage(FocusChangedEvent{Entity: state.Focused, Focused: false})
			notified = true
		}
		if _, ok := world.Get[html.Focusable](state.Focused); ok && !notified {
			world.WriteMessage(FocusChangedEvent{Entity: state.Focused, Focused: false})
		}
	}
	state.Focused = entity
	state.FocusVisible = entity != 0 && focusVisible
	focusState, ok := world.GetResource[*scene.InputFocus]()
	if !ok || focusState == nil {
		focusState = &scene.InputFocus{}
		world.InsertResource(focusState)
	}
	focusState.Keyboard = entity
	if entity != 0 {
		notified := false
		if field := world.GetMut[TextField](entity); field != nil {
			field.Focused = true
			field.Caret = field.Text().Runes()
			field.Anchor = field.Caret
			world.WriteMessage(FocusChangedEvent{Entity: entity, Focused: true, FocusVisible: focusVisible})
			notified = true
		}
		if _, ok := world.Get[html.Focusable](entity); ok && !notified {
			world.WriteMessage(FocusChangedEvent{Entity: entity, Focused: true, FocusVisible: focusVisible})
		}
	}
	syncTextInputFocus(world, entity)
}

func focusNextHTMLElement(world *ecs.World, state *uiEventState, reverse bool) {
	if world == nil || state == nil {
		return
	}
	candidates := world.FrameScratch[htmlFocusCandidatesScratch, htmlFocusCandidate]()
	defer candidates.ReleaseUnused()
	for entity, access := range world.Query[html.Focusable]().All {
		target := access.Get()

		if !target.Sequential || !scene.IsInteractive(world, entity) {
			continue
		}
		candidates.Values = append(candidates.Values, htmlFocusCandidate{entity: entity, tabIndex: target.TabIndex, order: target.Order})
	}
	if len(candidates.Values) == 0 {
		focusWithVisibility(world, state, 0, true)
		return
	}
	smallsort.SortFunc(candidates.Values, func(left, right htmlFocusCandidate) int {
		leftPositive, rightPositive := left.tabIndex > 0, right.tabIndex > 0
		if leftPositive != rightPositive {
			if leftPositive {
				return -1
			}
			return 1
		}
		if leftPositive && left.tabIndex != right.tabIndex {
			return cmp.Compare(left.tabIndex, right.tabIndex)
		}
		if left.order != right.order {
			return cmp.Compare(left.order, right.order)
		}
		return cmp.Compare(left.entity, right.entity)
	})
	current := -1
	for index, candidate := range candidates.Values {
		if candidate.entity == state.Focused {
			current = index
			break
		}
	}
	next := current + 1
	if reverse {
		next = current - 1
		if current < 0 {
			next = len(candidates.Values) - 1
		}
	}
	if next < 0 {
		next = len(candidates.Values) - 1
	} else if next >= len(candidates.Values) {
		next = 0
	}
	focusWithVisibility(world, state, candidates.Values[next].entity, true)
}

func autofocusHTMLElement(world *ecs.World) {
	if world == nil {
		return
	}
	state, ok := world.GetResource[*uiEventState]()
	if !ok || state == nil {
		state = &uiEventState{}
		world.InsertResource(state)
	}
	if state.Focused != 0 {
		return
	}
	var target ecs.Entity
	for _, entity := range htmlFocusLookup(world).autofocus {
		focusable, _ := world.Get[html.Focusable](entity)
		if !focusable.AutoFocus || world.Has[htmlAutofocusApplied](focusable.Owner) || !scene.IsInteractive(world, entity) {
			continue
		}
		if target == 0 || entity < target {
			target = entity
		}
	}
	if target == 0 {
		return
	}
	if focusable, ok := world.Get[html.Focusable](target); ok {
		_ = world.Insert(focusable.Owner, htmlAutofocusApplied{})
	}
	if controlState := world.GetMut[htmlControlState](target); controlState != nil {
		controlState.FocusVisible = true
	}
	focusWithVisibility(world, state, target, true)
	html.SetFocusableFocusVisible(world, target, true, true)
}

func syncTextInputFocus(world *ecs.World, entity ecs.Entity) {
	uiInputState, ok := world.GetResource[*input.State]()
	if !ok || uiInputState == nil {
		return
	}
	if entity == 0 {
		uiInputState.BlurTextInput()
		return
	}
	field, ok := world.Get[TextField](entity)
	if !ok {
		uiInputState.BlurTextInput()
		return
	}
	if world.Has[html.Editable](entity) {
		uiInputState.FocusTextInput(input.TextInputText, true, field.Text().String())
		return
	}
	if world.Has[Textarea](entity) {
		uiInputState.FocusTextInput(input.TextInputText, true, field.Text().String())
		return
	}
	if number, ok := world.Get[NumberInput](entity); ok {
		kind := input.TextInputDecimal
		if number.Integer {
			kind = input.TextInputInteger
		}
		uiInputState.FocusTextInput(kind, false, field.Value)
		return
	}
	uiInputState.FocusTextInput(input.TextInputText, false, field.Value)
}

func activate(world *ecs.World, entity ecs.Entity) {
	if route, ok := world.Get[treeActivation](entity); ok {
		route.activate(world, entity)
		return
	}
	if button, ok := world.Get[WindowTitleBarButton](entity); ok {
		world.WriteMessage(WindowTitleBarEvent{Bar: button.Bar, Button: entity, Action: button.Action})
		return
	}
	if remove, ok := world.Get[imageGridRemove](entity); ok {
		world.WriteMessage(ImageGridEvent{Grid: remove.Grid, Index: remove.Index})
		return
	}
	if step := world.GetRef[NumberInputStep](entity); step != nil {
		if config, ok := world.Get[NumberInput](step.Input); ok {
			field := world.GetMut[TextField](step.Input)
			if field == nil {
				return
			}
			next, changed := stepNumberInputValue(field.Value, config, step.Direction)
			if changed {
				field.Value = next
				if input := world.GetMut[NumberInput](step.Input); input != nil {
					input.Changed = true
				}
				world.WriteMessage(ChangedEvent[string]{Entity: step.Input, Value: field.Value})
			}
		}
		return
	}
	if item, ok := world.Get[ContextMenuItem](entity); ok && !item.Disabled {
		if menu := world.GetMut[ContextMenu](item.Owner); menu != nil {
			menu.Open = false
			menu.Selected = item.Index
			world.WriteMessage(SelectedEvent[string]{Entity: item.Owner, Index: item.Index, Value: item.Label})
		}
		return
	}
	if item, ok := world.Get[MenuItem](entity); ok && !item.Disabled {
		if menu := world.GetMut[Menu](item.Owner); menu != nil {
			menu.Open = false
			menu.Selected = item.Index
			world.WriteMessage(SelectedEvent[string]{Entity: item.Owner, Index: item.Index, Value: item.Label})
		}
		return
	}
	if isHTMLActivationTarget(world, entity) {
		return
	}
	if item, ok := world.Get[SelectorItem](entity); ok && !item.Disabled {
		if selector := world.GetMut[Selector](item.Owner); selector != nil {
			selector.Open = false
			selector.Selected = item.Index
			world.WriteMessage(SelectedEvent[string]{Entity: item.Owner, Index: item.Index, Value: item.Label})
		}
		return
	}
	if item := world.GetRef[TabItem](entity); item != nil && !item.Disabled {
		if tabs := world.GetMut[Tab](item.Tabs); tabs != nil {
			tabs.Selected = item.Index
			world.WriteMessage(SelectedEvent[string]{Entity: item.Tabs, Index: item.Index, Value: item.Label})
		}
		return
	}
	if menu := world.GetMut[Menu](entity); menu != nil {
		menu.Open = !menu.Open
		return
	}
	if selector := world.GetMut[Selector](entity); selector != nil {
		if target := world.GetRef[scene.InputTarget2D](entity); target != nil && target.Disabled {
			return
		}
		selector.Open = !selector.Open
		return
	}
	if toggle := world.GetMut[Toggle[bool]](entity); toggle != nil {
		if target := world.GetRef[scene.InputTarget2D](entity); target != nil && target.Disabled {
			return
		}
		toggle.Value = !toggle.Value
		toggle.Changed = true
		world.WriteMessage(ChangedEvent[bool]{Entity: entity, Value: toggle.Value})
		return
	}
}

func syncPanels(world *ecs.World, skin *Skin) {
	for entity, access := range world.Query2[Panel, scene.Size2D]().All {
		size := access.B.Ref()

		style := styleFor(world, entity, &skin.Panel)
		applySurface(world, entity, size.Width, size.Height, style.Body)
	}
}

func syncControls(world *ecs.World) {
	state := world.FrameValue[syncControlStateTag, componentSyncState]()
	var versions [4]uint64
	versions[0], _ = world.ComponentRevision[Control]()
	versions[1], _ = world.ComponentRevision[scene.InputTarget2D]()
	versions[2], _ = world.ComponentRevision[scene.Size2D]()
	if state.initialized && state.versions == versions {
		return
	}
	for _, access := range world.Query3[Control, scene.InputTarget2D, scene.Size2D]().All {
		target := access.B
		size := access.C

		ecs.CommitComponent(size, scene.Size2D{Width: target.Ref().Width, Height: target.Ref().Height})
	}
	versions[2], _ = world.ComponentRevision[scene.Size2D]()
	state.versions, state.initialized = versions, true
}

func controlSurface(world *ecs.World, entity ecs.Entity, control *controlView, skin *Skin) SurfaceStyle {
	state := controlState(control, false)
	if remove, ok := world.Get[imageGridRemove](entity); ok {
		style := styleFor(world, remove.Grid, &skin.ImageGrid)
		return style.Remove.Resolve(state)
	}
	if step, ok := world.Get[NumberInputStep](entity); ok {
		style := styleFor(world, step.Input, &skin.NumberInput)
		return style.Step.Resolve(state)
	}
	if thumb, ok := world.Get[ProgressThumb](entity); ok {
		style := styleFor(world, thumb.Progress, &skin.Progress)
		return style.Thumb.Resolve(state)
	}
	if progress, ok := world.Get[Progress](entity); ok {
		style := styleFor(world, entity, &skin.Progress)
		if !progress.Slider || progress.Indeterminate {
			state.Hovered, state.Pressed = false, false
		}
		return style.Track.Resolve(state)
	}
	if item, ok := world.Get[TabItem](entity); ok {
		tabs, _ := world.Get[Tab](item.Tabs)
		style := styleFor(world, item.Tabs, &skin.Tab)
		state.Disabled = state.Disabled || item.Disabled
		surface := style.Item.Resolve(tabs.Selected == item.Index, state)
		if style == &skin.Tab && tabs.Selected == item.Index {
			surface.Background.Fill = tabs.Highlight
		}
		return surface
	}
	if item, ok := world.Get[SelectorItem](entity); ok {
		return selectorItemSurface(world, item.Owner, skin, state)
	}
	if item, ok := world.Get[MenuItem](entity); ok {
		style := styleFor(world, item.Owner, &skin.Menu)
		return style.Item.Resolve(state)
	}
	if item, ok := world.Get[ContextMenuItem](entity); ok {
		style := styleFor(world, item.Owner, &skin.ContextMenu)
		return style.Item.Resolve(state)
	}
	if item, ok := world.Get[buttonGroupItem](entity); ok {
		style := styleFor(world, item.Group, &skin.ButtonGroup)
		return style.Button.Body.Resolve(state)
	}
	if world.Has[NumberInput](entity) {
		field := world.GetRef[TextField](entity)
		state.Focused = field != nil && field.Focused
		style := styleFor(world, entity, &skin.NumberInput)
		return style.Field.Body.Resolve(state)
	}
	if world.Has[Input](entity) || world.Has[Textarea](entity) {
		field := world.GetRef[TextField](entity)
		state.Focused = field != nil && field.Focused
		if textarea := world.GetRef[Textarea](entity); textarea != nil && textarea.scrollDragging {
			state.Pressed = false
		}
		style := styleFor(world, entity, &skin.TextField)
		return style.Body.Resolve(state)
	}
	if world.Has[Selector](entity) {
		style := styleFor(world, entity, &skin.Selector)
		return style.Body.Resolve(state)
	}
	if world.Has[Menu](entity) {
		style := styleFor(world, entity, &skin.Menu)
		return style.Trigger.Body.Resolve(state)
	}
	if world.Has[Button](entity) {
		variant, _ := world.Get[ButtonVariant](entity)
		style := buttonStyleFor(skin, variant, world.Has[Danger](entity))
		style = styleFor(world, entity, style)
		return style.Body.Resolve(state)
	}
	return skin.TextField.Body.Resolve(state)
}

func selectorItemSurface(world *ecs.World, owner ecs.Entity, skin *Skin, state ControlState) SurfaceStyle {
	style := styleFor(world, owner, &skin.Selector)
	if authored := htmlSelectStyleFor(world, owner); authored != nil {
		return authored.Item.resolveOr(state, &style.Item.Normal)
	}
	return style.Item.Resolve(state)
}

func syncNumberInputs(world *ecs.World) {
	for entity, access := range world.Query[NumberInputStep]().All {
		step := access.Ref()

		input, ok := world.Get[NumberInput](step.Input)
		if !ok {
			continue
		}
		root, ok := controlViewFor(world, step.Input)
		if !ok {
			continue
		}
		buttonWidth := numberInputStepButtonWidth(input.StepButtonWidth)
		buttonHeight := root.Height * 0.5
		y := float32(0)
		if step.Direction < 0 {
			y = buttonHeight
		}
		setUIPosition(world, entity, root.Width-buttonWidth, y)
		SetControlBounds(world, entity, buttonWidth, buttonHeight)
		SetControlDisabled(world, entity, root.Disabled)
		world.SetIfChanged(entity, scene.Size2D{Width: buttonWidth, Height: buttonHeight})
		setUIStackIndex(world, entity, root.StackIndex+1)
	}
}

// The border is a separate high-stack layer so step buttons cannot cover it.
func syncNumberInputBorder(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, size *scene.Size2D, skin *Skin) {
	control, ok := controlViewFor(world, owner)
	if !ok {
		applySurface(world, entity, 0, 0, SurfaceStyle{})
		return
	}
	transform.Translation.X.Value = 0
	transform.Translation.Y.Value = 0
	setUIStackIndex(world, entity, control.StackIndex+4)
	surface := controlSurface(world, owner, &control, skin)
	surface.Background = scene.RoundedRectShape2D(graphics.ColorRGBA{}, 0)
	surface.Image = scene.UIImage2D{}
	applySurface(world, entity, control.Width, control.Height, surface)
}

func syncText(world *ecs.World, theme Theme) map[ecs.Entity]float32 {
	syncTextContent(world, theme)
	iconWidths, labelWidths := collectTextWidths(world, theme)
	layoutTextVisuals(world, iconWidths, labelWidths)
	return labelWidths
}

func syncTextContent(world *ecs.World, theme Theme) {
	selectorLabels := collectSelectorLabels(world)
	for entity, row := range world.Query2[Relation[scene.Text2D], scene.Text2D]().All {
		owner := row.A.Ref().Owner
		next := row.B.Get()
		authored := world.Has[Relation[Control]](entity)
		if !authored {
			next.Font = theme.Font
			next.DPI = theme.DPI
			next.FontSize = theme.FontSize
			next.Color = theme.Text
			if world.Has[Danger](owner) {
				next.Color = graphics.White
			}
		}
		switch {
		case world.Has[Part[TitlePart]](entity):
			if panel := world.GetRef[Panel](owner); panel != nil {
				next.Value = panel.Title
			}
		case authored:
			syncAuthoredTextContent(world, entity, owner, &next, selectorLabels)
		case world.Has[Part[IconPart]](entity):
			syncIconText(world, owner, &next, theme)
		case world.Has[Part[LabelPart]](entity):
			syncLabelText(world, owner, &next, theme, selectorLabels)
		case world.Has[Part[ValuePart]](entity):
			syncValueText(world, owner, &next, theme)
			syncTextareaTextLayout(world, entity, owner, &next)
		case world.Has[Part[ItemPart]](entity):
			syncItemText(world, entity, owner, &next, theme)
		}
		commitControlText(row.B, next)
	}
}

func commitControlText(access ecs.ComponentAccess[scene.Text2D], next scene.Text2D) {
	previous := access.Ref()
	if previous.Value != next.Value || previous.Font != next.Font || previous.FontSize != next.FontSize || previous.DPI != next.DPI || previous.Color != next.Color || previous.WrapMode != next.WrapMode || previous.WrapWidth != next.WrapWidth {
		*access.Mut() = next
	}
}

func syncAuthoredTextContent(world *ecs.World, entity, owner ecs.Entity, text *scene.Text2D, selectorLabels map[ecs.Entity]string) {
	switch {
	case world.Has[Part[LabelPart]](entity):
		if selector := world.GetRef[Selector](owner); selector != nil {
			text.Value = selectorCurrentLabel(world, selectorLabels, owner, selector)
		}
	case world.Has[Part[ValuePart]](entity):
		syncAuthoredValueText(world, owner, text)
		syncTextareaTextLayout(world, entity, owner, text)
	case world.Has[Part[ItemPart]](entity):
		if item := world.GetRef[SelectorItem](owner); item != nil {
			if color, ok := html.ControlTextColor(world, item.Owner); ok {
				text.Color = color
				if state, exists := controlViewFor(world, owner); exists {
					if authored := htmlSelectStyleFor(world, item.Owner); authored != nil {
						text.Color = authored.Text.resolveOr(controlState(&state, false), &color)
					} else if (state.Selected || state.Hovered || state.Pressed) && !state.Disabled {
						text.Color = graphics.White
					}
				}
			}
		}
	}
}

const (
	textareaTextPaddingX float32 = 12
	textareaTextPaddingY float32 = 10
)

func textareaContentPadding(textarea *Textarea) (float32, float32) {
	if textarea != nil && textarea.Padding > 0 {
		return textarea.Padding, textarea.Padding
	}
	return textareaTextPaddingX, textareaTextPaddingY
}

func textareaScrollBarSize(textarea *Textarea) float32 {
	if textarea != nil && textarea.BarSize != 0 {
		return max(textarea.BarSize, 0)
	}
	return scrollBarSize(0)
}

func syncTextareaTextLayout(world *ecs.World, entity, owner ecs.Entity, text *scene.Text2D) {
	textarea, ok := world.Get[Textarea](owner)
	if !ok || text == nil {
		return
	}
	if control, exists := world.Get[html.Control](owner); exists {
		textarea.Wrap = control.Wrap
	}
	text.WrapMode = scene.TextWrapNone
	text.WrapWidth = 0
	if !textarea.Wrap {
		return
	}
	control, ok := controlViewFor(world, owner)
	if !ok {
		return
	}
	text.WrapMode = scene.TextWrapCharacters
	if textarea.WrapTokens {
		text.WrapMode = scene.TextWrapTokens
	}
	_, _, text.WrapWidth, _ = textareaContentBox(world, entity, &textarea, control)
	if textarea.WrapWidthPercent > 0 {
		text.WrapWidth *= min(textarea.WrapWidthPercent, 100) / 100
	}
}

func collectTextWidths(world *ecs.World, theme Theme) (map[ecs.Entity]float32, map[ecs.Entity]float32) {
	icons := world.FrameScratchMap[iconWidthsScratch, ecs.Entity, float32]()
	labels := world.FrameScratchMap[buttonLabelWidthsScratch, ecs.Entity, float32]()
	for entity, access := range world.Query2[Relation[scene.Text2D], scene.Text2D]().All {
		relation := access.A.Ref()
		text := access.B.Ref()

		width, measured := float32(0), false
		measureText := func() float32 {
			if !measured {
				width, _, _ = scene.MeasureTextValue2D(text, text.Text())
				measured = true
			}
			return width
		}
		if world.Has[Part[LabelPart]](entity) {
			if _, exists := labels[relation.Owner]; !exists {
				labels[relation.Owner] = measureText()
			}
		}
		if !world.Has[Part[IconPart]](entity) {
			continue
		}
		icon := IconStyle{}
		if content := world.GetRef[IconContent](relation.Owner); content != nil {
			icon = content.Value
		} else if item := world.GetRef[TabItem](relation.Owner); item != nil {
			icon = item.Icon
		} else if selector := world.GetRef[Selector](relation.Owner); selector != nil {
			icon = selector.Icon
		} else if step := world.GetRef[NumberInputStep](relation.Owner); step != nil {
			icon = numberInputStepIcon(world, step)
		}
		if icon.Texture != nil || icon.Width > 0 {
			icons[relation.Owner] = measureIconWidth(theme, icon)
		} else {
			icons[relation.Owner] = measureText()
		}
	}
	return icons, labels
}

func layoutTextVisuals(world *ecs.World, iconWidths, labelWidths map[ecs.Entity]float32) {
	for entity, access := range world.Query2[Relation[scene.Text2D], scene.UITransform]().All {
		if !func(entity ecs.Entity, visualAccess ecs.ComponentAccess[Relation[scene.Text2D]], transformAccess ecs.ComponentAccess[scene.UITransform]) bool {
			visual := visualAccess.Ref()
			// HTML layout already assigns each label fragment its final local position.
			// Keep that geometry while allowing editable HTML fields to use the text
			// input synchronization below.
			if world.Has[html.ControlText](entity) && !world.Has[TextField](visual.Owner) {
				return true
			}
			if world.Has[Relation[Control]](entity) && !world.Has[html.ControlText](entity) {
				return true
			}
			if world.Has[html.Editable](visual.Owner) {
				return true
			}
			control, ok := controlViewFor(world, visual.Owner)
			if !ok {
				return true
			}
			nextTransform := *transformAccess.Ref()
			transform := &nextTransform
			defer func() { ecs.CommitComponent(transformAccess, nextTransform) }()
			if layoutFieldText(world, entity, visual.Owner, transform, control) {
				return true
			}
			if world.Has[Button](visual.Owner) {
				centerTextVisual(world, entity, transform, control.Height)
				alignment, _ := world.Get[ButtonContentAlignment](visual.Owner)
				switch {
				case world.Has[Part[IconPart]](entity):
					transform.Translation.X.Value = buttonContentX(control.Width, iconWidths[visual.Owner], labelWidths[visual.Owner], alignment)
					if content := world.GetRef[Content[string]](visual.Owner); content != nil && content.Value == "" {
						transform.Translation.X.Value = (control.Width - iconWidths[visual.Owner]) * 0.5
					}
				case world.Has[Part[LabelPart]](entity):
					transform.Translation.X.Value = 14
					if iconWidths[visual.Owner] > 0 {
						transform.Translation.X.Value = buttonLabelX(control.Width, iconWidths[visual.Owner], labelWidths[visual.Owner], alignment)
					} else {
						if width, exists := labelWidths[visual.Owner]; exists {
							transform.Translation.X.Value = (control.Width - width) * 0.5
						}
					}
				}
				return true
			}
			if item := world.GetRef[TabItem](visual.Owner); item != nil {
				height := control.Height
				if tabs := world.GetRef[Tab](item.Tabs); tabs != nil {
					height = max(tabs.HeaderHeight, float32(0))
				}
				centerTextVisual(world, entity, transform, height)
				transform.Translation.X.Value = textIconX
				if world.Has[Part[IconPart]](entity) && item.Label == "" {
					transform.Translation.X.Value = (control.Width - iconWidths[visual.Owner]) * 0.5
				} else if world.Has[Part[ItemPart]](entity) && iconWidths[visual.Owner] > 0 {
					transform.Translation.X.Value += iconWidths[visual.Owner] + textIconGap
				}
			}
			if selector := world.GetRef[Selector](visual.Owner); selector != nil && world.Has[Part[IconPart]](entity) {
				centerTextVisual(world, entity, transform, control.Height)
				transform.Translation.X.Value = control.Width - iconWidths[visual.Owner] - 12
			}
			if world.Has[NumberInputStep](visual.Owner) {
				setUIStackIndex(world, entity, control.StackIndex+2)
				if world.Has[Part[IconPart]](entity) {
					centerTextVisual(world, entity, transform, control.Height)
					transform.Translation.X.Value = (control.Width - iconWidths[visual.Owner]) * 0.5
				}
			}
			if item, ok := world.Get[MenuItem](visual.Owner); ok {
				height := control.Height
				if menu, ok := world.Get[Menu](item.Owner); ok {
					height = max(menu.ItemHeight, float32(0))
				}
				centerTextVisual(world, entity, transform, height)
			}
			if item, ok := world.Get[ContextMenuItem](visual.Owner); ok {
				height := control.Height
				if menu, ok := world.Get[ContextMenu](item.Owner); ok {
					height = max(menu.ItemHeight, float32(0))
				}
				centerTextVisual(world, entity, transform, height)
			}
			if item, ok := world.Get[SelectorItem](visual.Owner); ok {
				if selector, ok := world.Get[Selector](item.Owner); ok {
					centerTextVisual(world, entity, transform, selector.ItemHeight)
				}
			}
			return true
		}(entity, access.A, access.B) {
			break
		}
	}
}

func layoutFieldText(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, control controlView) bool {
	if world.Has[TextField](owner) && !world.Has[Textarea](owner) {
		if text := world.GetRef[scene.Text2D](entity); text != nil {
			syncSingleLineTextVisual(world, entity, owner, text, transform, control)
		} else {
			centerTextVisual(world, entity, transform, control.Height)
		}
		return true
	}
	if textarea, ok := world.Get[Textarea](owner); ok && world.Has[Part[ValuePart]](entity) {
		if text := world.GetRef[scene.Text2D](entity); text != nil {
			syncTextareaVisual(world, entity, owner, &textarea, text, transform, control)
			world.SetIfChanged(owner, textarea)
		}
		return true
	}
	return false
}

func syncSingleLineTextVisual(world *ecs.World, visualEntity, owner ecs.Entity, text *scene.Text2D, transform *scene.UITransform, control controlView) {
	if text == nil || transform == nil {
		return
	}
	htmlText, htmlLayout := world.Get[html.ControlText](visualEntity)
	baseX, baseY := transform.Translation.X.Value, transform.Translation.Y.Value
	if htmlLayout {
		// Use the retained CSS content origin: layout rebuilds reset the
		// transform, so it may no longer include the previous scroll offset.
		baseX, baseY = htmlText.Content.X, htmlText.Content.Y
	}
	if text.WrapMode != scene.TextWrapNone || text.WrapWidth != 0 {
		if updated := world.GetMut[scene.Text2D](visualEntity); updated != nil {
			text = updated
		}
		text.WrapMode, text.WrapWidth = scene.TextWrapNone, 0
	}
	viewportWidth := max(control.Width-textareaTextPaddingX*2, 0)
	if htmlLayout {
		if size, ok := world.Get[scene.Size2D](visualEntity); ok {
			viewportWidth = max(size.Width, 0)
		}
	}
	if number, ok := world.Get[NumberInput](owner); ok {
		viewportWidth = max(control.Width-number.StepButtonWidth-textareaTextPaddingX, 0)
	}
	world.SetIfChanged(owner, scene.ClipRect2D{Width: control.Width, Height: control.Height})
	fieldValue, fieldOK := world.Get[TextField](owner)
	field := &fieldValue
	text.Index = nil
	if field.Buffer != nil {
		text.Index = field.Buffer
	}
	defer func() {
		if fieldOK {
			world.SetIfChanged(owner, fieldValue)
		}
	}()
	keepInsertionOrigin := false
	if fieldOK && !field.Password && field.ScrollInitialized &&
		field.LastScrollValue != field.Text() && field.LastScrollComposition == "" && field.Composition == "" &&
		field.Caret > field.LastScrollCaret {
		oldCaretByte := field.LastScrollValue.ByteOffset(field.LastScrollCaret)
		previousPrefix := field.LastScrollValue.Slice(0, oldCaretByte)
		currentPrefix := field.Text().Slice(0, field.Text().ByteOffset(field.LastScrollCaret))
		previousSuffix := field.LastScrollValue.Slice(oldCaretByte, field.LastScrollValue.Len())
		currentSuffix := field.Text().Slice(field.Text().ByteOffset(field.Caret), field.Text().Len())
		keepInsertionOrigin = previousPrefix == currentPrefix && previousSuffix == currentSuffix
	}
	contentWidth, _, measured := scene.MeasureText2D(text)
	if !measured {
		if fieldOK {
			field.ScrollX = 0
			field.LastScrollValue = field.Text()
			field.LastScrollComposition = field.Composition
			field.LastScrollCaret = field.Caret
			field.LastScrollFocused = field.Focused
			field.LastScrollViewport = viewportWidth
			field.ScrollInitialized = true
		}
		if htmlLayout {
			transform.Translation.X.Value = baseX
			if fieldOK {
				transform.Translation.X.Value += field.ScrollX
			}
			transform.Translation.Y.Value = baseY
		} else {
			centerSingleLineTextVisual(text, transform, control.Height)
			transform.Translation.X.Value = textareaTextPaddingX
		}
		return
	}
	if fieldOK {
		minScrollX := -max(contentWidth-viewportWidth, 0)
		field.ScrollX = max(min(field.ScrollX, 0), minScrollX)
		autoScroll := !field.ScrollInitialized || field.LastScrollValue != field.Text() ||
			field.LastScrollComposition != field.Composition || field.LastScrollCaret != field.Caret ||
			field.LastScrollFocused != field.Focused || field.LastScrollViewport != viewportWidth
		if autoScroll && !keepInsertionOrigin {
			caretValue, caretIndex := field.Text(), field.Caret
			if field.Password {
				caretValue = piecetree.FromString(maskedTextFieldPrefix(world, owner, *field, field.Caret))
				caretIndex = caretValue.Runes()
			} else if field.Composition != "" {
				caretValue = textFieldVisualSnapshot(world, owner, *field)
				caretIndex = caretValue.Runes()
			}
			if caretX, _, _, _, caretOK := scene.TextCaretRect2D(text, caretValue, caretIndex); caretOK {
				if caretX+field.ScrollX < 0 {
					field.ScrollX = -caretX
				} else if caretX+1+field.ScrollX > viewportWidth {
					field.ScrollX = viewportWidth - caretX - 1
				}
			}
		}
		field.ScrollX = max(min(field.ScrollX, 0), minScrollX)
		field.LastScrollValue = field.Text()
		field.LastScrollComposition = field.Composition
		field.LastScrollCaret = field.Caret
		field.LastScrollFocused = field.Focused
		field.LastScrollViewport = viewportWidth
		field.ScrollInitialized = true
	}
	if htmlLayout {
		transform.Translation.X.Value = baseX
		if fieldOK {
			transform.Translation.X.Value += field.ScrollX
		}
		transform.Translation.Y.Value = baseY
	} else {
		centerSingleLineTextVisual(text, transform, control.Height)
		transform.Translation.X.Value = textareaTextPaddingX
		if fieldOK {
			transform.Translation.X.Value += field.ScrollX
		}
	}
}

func centerTextVisual(world *ecs.World, entity ecs.Entity, transform *scene.UITransform, height float32) {
	if text := world.GetRef[scene.Text2D](entity); text != nil {
		centerSingleLineTextVisual(text, transform, height)
	}
}

func centerSingleLineTextVisual(text *scene.Text2D, transform *scene.UITransform, height float32) {
	if text == nil || transform == nil {
		return
	}
	_, lineHeight, measured := scene.MeasureTextValue2D(text, text.Text())
	if measured {
		transform.Translation.Y.Value = (height - lineHeight) * 0.5
	}
}

func textareaContentBox(world *ecs.World, textEntity ecs.Entity, textarea *Textarea, control controlView) (x, y, width, height float32) {
	if link, ok := world.Get[html.ControlText](textEntity); ok {
		return link.Content.X, link.Content.Y, max(link.Content.Width, 0), max(link.Content.Height, 0)
	}
	x, y = textareaContentPadding(textarea)
	return x, y, max(control.Width-x*2, 0), max(control.Height-y*2, 0)
}

func syncTextareaVisual(world *ecs.World, entity, owner ecs.Entity, textarea *Textarea, text *scene.Text2D, transform *scene.UITransform, control controlView) {
	if textarea == nil || text == nil || transform == nil {
		return
	}
	// Layout can resize the content box after the text-content pass.
	syncTextareaTextLayout(world, entity, owner, text)
	paddingX, paddingY, viewportWidth, viewportHeight := textareaContentBox(world, entity, textarea, control)
	world.SetIfChanged(owner, scene.ClipRect2D{Width: control.Width, Height: control.Height})
	contentWidth, contentHeight, measured := scene.MeasureText2D(text)
	if !measured {
		textarea.ScrollX, textarea.ScrollY = 0, 0
		textarea.preserveScroll = false
		transform.Translation.X.Value = paddingX
		transform.Translation.Y.Value = paddingY
		if field, ok := world.Get[TextField](owner); ok {
			textarea.lastValue, textarea.lastCaret, textarea.lastFocused = field.Text(), field.Caret, field.Focused
		}
		textarea.lastViewportWidth, textarea.lastViewportHeight = viewportWidth, viewportHeight
		textarea.lastWrapWidthPercent, textarea.lastWrapTokens = textarea.WrapWidthPercent, textarea.WrapTokens
		textarea.lastWrap = textarea.Wrap
		textarea.lastFollowTail = false
		textarea.scrollInitialized = true
		return
	}
	maxScrollX := max(contentWidth-viewportWidth, 0)
	if textarea.DisableHorizontalScroll {
		maxScrollX = 0
	}
	maxScrollY := max(contentHeight-viewportHeight, 0)
	textarea.ScrollX = min(max(textarea.ScrollX, 0), maxScrollX)
	textarea.ScrollY = min(max(textarea.ScrollY, 0), maxScrollY)
	if field, ok := world.Get[TextField](owner); ok {
		text.Index = nil
		if field.Buffer != nil {
			text.Index = field.Buffer
		}
		contentChanged := !textarea.scrollInitialized || textarea.FollowTail && !textarea.lastFollowTail || textarea.lastValue != field.Text() ||
			textarea.lastViewportWidth != viewportWidth || textarea.lastViewportHeight != viewportHeight || textarea.lastWrap != textarea.Wrap ||
			textarea.lastWrapWidthPercent != textarea.WrapWidthPercent || textarea.lastWrapTokens != textarea.WrapTokens
		autoScroll := contentChanged || textarea.lastCaret != field.Caret || textarea.lastFocused != field.Focused
		if textarea.FollowTail && contentChanged {
			textarea.ScrollY = maxScrollY
		} else if autoScroll && field.Focused && !textarea.scrollDragging && !textarea.preserveScroll {
			caretX, caretY, _, caretHeight, caretOK := scene.TextCaretRect2D(text, textFieldVisualSnapshot(world, owner, field), field.Caret)
			if caretOK {
				if caretX < textarea.ScrollX {
					textarea.ScrollX = caretX
				} else if caretX+1 > textarea.ScrollX+viewportWidth {
					textarea.ScrollX = caretX + 1 - viewportWidth
				}
				if caretY < textarea.ScrollY {
					textarea.ScrollY = caretY
				} else if caretY+caretHeight > textarea.ScrollY+viewportHeight {
					textarea.ScrollY = caretY + caretHeight - viewportHeight
				}
			}
		}
		textarea.lastValue, textarea.lastCaret, textarea.lastFocused = field.Text(), field.Caret, field.Focused
	}
	textarea.preserveScroll = false
	textarea.ScrollX = min(max(textarea.ScrollX, 0), maxScrollX)
	textarea.ScrollY = min(max(textarea.ScrollY, 0), maxScrollY)
	textarea.lastViewportWidth, textarea.lastViewportHeight = viewportWidth, viewportHeight
	textarea.lastWrapWidthPercent, textarea.lastWrapTokens = textarea.WrapWidthPercent, textarea.WrapTokens
	textarea.lastWrap = textarea.Wrap
	textarea.lastFollowTail = textarea.FollowTail
	textarea.scrollInitialized = true
	transform.Translation.X.Value = paddingX - textarea.ScrollX
	transform.Translation.Y.Value = paddingY - textarea.ScrollY
}

func syncAuthoredValueText(world *ecs.World, owner ecs.Entity, text *scene.Text2D) {
	field, ok := world.Get[TextField](owner)
	if !ok {
		return
	}
	setTextFieldVisual(world, owner, field, text)
}

func syncIconText(world *ecs.World, owner ecs.Entity, text *scene.Text2D, theme Theme) {
	if icon := world.GetRef[IconContent](owner); icon != nil {
		text.Value = iconFallback(icon.Value)
		if typography := world.GetRef[Typography](owner); typography != nil {
			text.FontSize = sizeOr(typography.FontSize, theme.FontSize)
			text.DPI = sizeOr(typography.DPI, theme.DPI)
		}
		return
	}
	if item := world.GetRef[TabItem](owner); item != nil {
		text.Value = iconFallback(item.Icon)
		return
	}
	if selector := world.GetRef[Selector](owner); selector != nil {
		text.Value = iconFallback(selector.Icon)
		return
	}
	if step := world.GetRef[NumberInputStep](owner); step != nil {
		text.Value = iconFallback(numberInputStepIcon(world, step))
	}
}

func syncLabelText(world *ecs.World, owner ecs.Entity, text *scene.Text2D, theme Theme, selectorLabels map[ecs.Entity]string) {
	if label := world.GetRef[Label](owner); label != nil {
		text.Value = label.Value
		text.Color = colorOr(label.Color, theme.Text)
		text.FontSize = sizeOr(label.FontSize, theme.FontSize)
		text.DPI = sizeOr(label.DPI, theme.DPI)
		return
	}
	if content := world.GetRef[Content[string]](owner); content != nil {
		text.Value = content.Value
		if typography := world.GetRef[Typography](owner); typography != nil {
			text.FontSize = sizeOr(typography.FontSize, theme.FontSize)
			text.DPI = sizeOr(typography.DPI, theme.DPI)
			text.Color = colorOr(typography.Color, theme.Text)
		}
		return
	}
	if selector := world.GetRef[Selector](owner); selector != nil {
		text.Value = selectorCurrentLabel(world, selectorLabels, owner, selector)
	}
}

func syncValueText(world *ecs.World, owner ecs.Entity, text *scene.Text2D, theme Theme) {
	field, ok := world.Get[TextField](owner)
	if !ok {
		return
	}
	setTextFieldVisual(world, owner, field, text)
	text.FontSize = sizeOr(field.FontSize, theme.FontSize)
	text.DPI = sizeOr(field.DPI, theme.DPI)
	if field.Value == "" && field.Composition == "" && !field.Focused {
		text.Color = theme.Muted
	}
}

// CaretVisible reports the current phase used to paint focused text fields.
func CaretVisible(world *ecs.World) bool {
	clock, ok := world.GetResource[*scene.Time]()
	return !ok || clock == nil || clock.Elapsed/(500*time.Millisecond)%2 == 0
}

// CaretBlinkDelay is the next visual deadline for a focused text field. An
// on-demand host can sleep between phases instead of polling every frame.
func CaretBlinkDelay(world *ecs.World) (time.Duration, bool) {
	if !hasFocusedInput(world) {
		return 0, false
	}
	clock, ok := world.GetResource[*scene.Time]()
	if !ok || clock == nil {
		return 0, false
	}
	const interval = 500 * time.Millisecond
	return interval - clock.Elapsed%interval, true
}

func syncCaretBlink(world *ecs.World) {
	clock, ok := world.GetResource[*scene.Time]()
	if !ok || clock == nil {
		return
	}
	phase := uint64(clock.Elapsed / (500 * time.Millisecond))
	state, ok := world.GetResource[*caretBlinkState]()
	if !ok || state == nil {
		world.InsertResource(&caretBlinkState{phase: phase})
		return
	}
	if state.phase == phase {
		return
	}
	state.phase = phase
	if !hasFocusedInput(world) {
		return
	}
	if request, ok := world.GetResource[*scene.RenderRequest](); ok {
		request.Request()
	}
}

func hasFocusedInput(world *ecs.World) bool {
	focused := false
	for _, access := range world.Query[TextField]().All {
		field := access.Get()

		focused = field.Focused
		if !(!focused) {
			break
		}
	}
	return focused
}

func syncItemText(world *ecs.World, entity, owner ecs.Entity, text *scene.Text2D, theme Theme) {
	if item, ok := world.Get[MenuItem](owner); ok {
		text.Value = item.Label
		if menu, ok := world.Get[Menu](item.Owner); ok {
			setUIStackIndex(world, entity, menu.StackIndex+3)
		}
		return
	}
	if item, ok := world.Get[ContextMenuItem](owner); ok {
		text.Value = item.Label
		if menu, ok := world.Get[ContextMenu](item.Owner); ok {
			setUIStackIndex(world, entity, menu.StackIndex+3)
		}
		return
	}
	if item, ok := world.Get[SelectorItem](owner); ok {
		text.Value = item.Label
		if world.Has[Selector](item.Owner) {
			setUIStackIndex(world, entity, selectorPopupStackBase+3)
		}
		return
	}
	if item := world.GetRef[TabItem](owner); item != nil {
		text.Value = item.Label
		text.Color = theme.Muted
		if tabs := world.GetRef[Tab](item.Tabs); tabs != nil && tabs.Selected == item.Index {
			text.Color = theme.Text
		}
	}
}

func syncMenuIndicators(world *ecs.World, skin *Skin) {
	for entity := range world.QueryEntities(ecs.Type[Menu]()).All {
		if icon := world.GetRef[IconContent](entity); icon != nil {
			indicator := styleFor(world, entity, &skin.Menu).Indicator
			if icon.Value != indicator {
				mutable := world.GetMut[IconContent](entity)
				mutable.Value = indicator
			}
		}
	}
}

func ensureButtonIcons(world *ecs.World, theme Theme) {
	_, scope := world.QueryScopeKey()
	state := world.ScopeValue[pendingButtonIcon, [3]uint64]()
	iconVersion, _ := world.ComponentRevision[IconContent]()
	versions := [3]uint64{iconVersion, world.ComponentStructureVersion[pendingButtonIcon](), scope}
	if *state == versions {
		return
	}
	pending := world.FrameScratch[pendingButtonIcon, ecs.Entity]()
	for entity, row := range world.Query2[pendingButtonIcon, IconContent]().All {
		if !row.B.Ref().Value.Empty() {
			pending.Values = append(pending.Values, entity)
		}
	}
	for _, entity := range pending.Values {
		control, ok := controlViewFor(world, entity)
		if !ok {
			continue
		}
		iconTheme := theme
		iconTheme.StackIndex = control.StackIndex
		if font := world.GetRef[Typography](entity); font != nil {
			iconTheme.FontSize = sizeOr(font.FontSize, theme.FontSize)
			iconTheme.DPI = sizeOr(font.DPI, theme.DPI)
		}
		spawnButtonIcon(world, entity, world.GetRef[IconContent](entity).Value, control.Height, iconTheme)
		world.Discard(entity, ecs.Type[pendingButtonIcon]())
	}
	versions[1] = world.ComponentStructureVersion[pendingButtonIcon]()
	*state = versions
	if len(pending.Values) > 0 {
		refreshUIChildren(world)
	}
	pending.ReleaseUnused()
}

func syncMenus(world *ecs.World, metrics syncMetrics) {
	widths := world.FrameScratchMap[menuWidthsScratch, ecs.Entity, float32]()
	for entity, access := range world.Query[Menu]().All {
		menu := access.Ref()

		padding := menuPadding(menu.Padding)
		contentWidth := metrics.menus[entity].width
		width := menuPanelWidth(menu.Width, padding, contentWidth)
		widths[entity] = width
		if control, ok := controlViewFor(world, entity); ok {
			SetControlBounds(world, entity, width, control.Height)
		}
		if size, ok := world.Get[scene.Size2D](entity); ok {
			size.Width = width
			world.SetIfChanged(entity, size)
		}
		if target, ok := world.Get[scene.InputTarget2D](entity); ok {
			target.Width = width
			world.SetIfChanged(entity, target)
		}
	}
	for entity, access := range world.Query2[MenuItem, scene.Visibility]().All {
		itemAccess := access.A
		visibilityAccess := access.B

		item := itemAccess.Ref()
		menu := world.GetRef[Menu](item.Owner)
		if menu == nil {
			ecs.CommitComponent(visibilityAccess, scene.Visibility{})
			continue
		}
		padding := menuPadding(menu.Padding)
		width := widths[item.Owner]
		ecs.CommitComponent(visibilityAccess, scene.Visibility{Visible: menu.Open})
		setUIPosition(world, entity, padding, menu.ItemHeight+padding+menu.ItemHeight*float32(item.Index))
		SetControlBounds(world, entity, width-padding*2, menu.ItemHeight)
		world.SetIfChanged(entity, scene.Size2D{Width: width - padding*2, Height: menu.ItemHeight})
		setUIStackIndex(world, entity, menu.StackIndex+2)
	}
	for entity, access := range world.Query2[Relation[SurfaceStyle], scene.Visibility]().All {
		if !func(entity ecs.Entity, visualAccess ecs.ComponentAccess[Relation[SurfaceStyle]], visibilityAccess ecs.ComponentAccess[scene.Visibility]) bool {
			visual := visualAccess.Ref()
			nextVisibility := *visibilityAccess.Ref()
			visibility := &nextVisibility
			defer func() { ecs.CommitComponent(visibilityAccess, nextVisibility) }()
			if world.Has[Part[MenuPanelPart]](entity) {
				menu := world.GetRef[Menu](visual.Owner)
				visibility.Visible = menu != nil && menu.Open
			}
			return true
		}(entity, access.A, access.B) {
			break
		}
	}
}

func syncContextMenus(world *ecs.World, metrics syncMetrics) {
	widths := world.FrameScratchMap[contextMenuWidthsScratch, ecs.Entity, float32]()
	for entity, access := range world.Query[ContextMenu]().All {
		menu := access.Ref()

		setVisible(world, entity, menu.Open)
		padding := menuPadding(menu.Padding)
		contentWidth := metrics.contextMenus[entity].width
		widths[entity] = menuPanelWidth(menu.Width, padding, contentWidth)
	}
	for entity, access := range world.Query[ContextMenuItem]().All {
		item := access.Ref()

		menu := world.GetRef[ContextMenu](item.Owner)
		if menu == nil {
			continue
		}
		setVisible(world, entity, menu.Open)
		padding := menuPadding(menu.Padding)
		width := widths[item.Owner]
		setUIPosition(world, entity, padding, padding+menu.ItemHeight*float32(item.Index))
		SetControlBounds(world, entity, width-padding*2, menu.ItemHeight)
		world.SetIfChanged(entity, scene.Size2D{Width: width - padding*2, Height: menu.ItemHeight})
		setUIStackIndex(world, entity, menu.StackIndex+2)
	}
}

// Resolve each list once so all its options share the same viewport and scroll position.
func syncSelectors(world *ecs.World, metrics map[ecs.Entity]selectorMetrics, prepare bool) {
	for entity := range world.QueryEntities(ecs.Type[SelectorList]()).All {
		owner := world.GetRef[SelectorList](entity).Selector
		metric := metrics[owner]
		metric.layout = resolveSelectorList(world, entity, owner, metric.itemMetrics, prepare)
		metrics[owner] = metric
	}
	for entity, row := range world.Query[SelectorItem](ecs.With[scene.UITransform](), ecs.With[scene.Visibility]()).All {
		item := row.Ref()
		layout := metrics[item.Owner].layout
		setVisible(world, entity, layout.visible)
		if !layout.hasList {
			continue
		}
		setUIPosition(world, entity, 0, float32(item.Index)*layout.size.Height+layout.scrollY)
		SetControlBounds(world, entity, layout.size.Width, layout.size.Height)
		world.SetIfChanged(entity, layout.size)
		world.SetIfChanged(entity, scene.UIStackIndex(selectorPopupStackBase+2))
	}
}

func resolveSelectorList(world *ecs.World, entity, owner ecs.Entity, metric itemMetrics, prepare bool) selectorItemLayout {
	selector := world.GetRef[Selector](owner)
	control := world.GetRef[scene.InputTarget2D](owner)
	if selector == nil || control == nil || !world.Has[Control](owner) {
		if prepare {
			setVisible(world, entity, false)
		}
		return selectorItemLayout{}
	}
	itemHeight := selectorItemHeight(selector, control)
	if prepare && world.Has[scene.UITransform](entity) && world.Has[scene.Visibility](entity) {
		prepareSelectorList(world, entity, owner, selector, control, metric, itemHeight)
	}
	size := world.GetRef[scene.Size2D](entity)
	visibility := world.GetRef[scene.Visibility](entity)
	if size == nil || visibility == nil {
		return selectorItemLayout{}
	}
	layout := selectorItemLayout{size: scene.Size2D{Width: size.Width, Height: itemHeight}, visible: visibility.Visible, hasList: true}
	if itemHeight*float32(metric.count) > size.Height {
		layout.size.Width = max(size.Width-selectorScrollBarSize, 0)
	}
	if scroll := world.GetRef[scene.UIScroll](entity); scroll != nil {
		layout.scrollY = scroll.Position.Y()
	}
	return layout
}

func prepareSelectorList(world *ecs.World, entity, owner ecs.Entity, selector *Selector, control *scene.InputTarget2D, metric itemMetrics, itemHeight float32) {
	contentHeight := itemHeight * float32(metric.count)
	height := contentHeight
	if selector.ListHeight > 0 {
		height = min(height, selector.ListHeight)
	}
	viewport := world.GetResourceRef[scene.ViewportSize]()
	transform := world.GetRef[scene.UIGlobalTransform](owner)
	gap := selectorPopupGap(world, owner)
	height, upward := selectorListVerticalLayout(viewport, transform, control, height, gap, selector.Upward)
	width := metric.width + 24
	if contentHeight > height {
		width += selectorScrollBarSize
	}
	width, x := selectorListHorizontalLayout(viewport, transform, max(control.Width, width))
	world.SetIfChanged(entity, scene.Size2D{Width: width, Height: height})
	open := selectorIsOpen(world, owner, selector)
	if scroll, ok := world.Get[scene.UIScroll](entity); ok {
		scroll.ViewportSize = mgl32.Vec2{width, height}
		scroll.ContentSize = mgl32.Vec2{width, contentHeight}
		scroll.Position[1] = min(max(scroll.Position[1], -max(contentHeight-height, 0)), 0)
		scroll.WheelStep, scroll.DisableInput, scroll.Vertical = itemHeight, !open, true
		world.SetIfChanged(entity, scroll)
	}
	y := control.Height + gap
	if upward {
		y = -height - gap
	}
	setUIPosition(world, entity, x, y)
	setVisible(world, entity, open && hierarchyVisible(world, owner))
	world.SetIfChanged(entity, scene.UIStackIndex(selectorPopupStackBase))
	if clip, ok := world.Get[scene.ClipRect2D](entity); ok {
		clip.Width, clip.Height = width, height
		world.SetIfChanged(entity, clip)
	}
	if clip, ok := world.Get[scene.RoundedClip2D](entity); ok {
		clip.Width, clip.Height = width, height
		world.SetIfChanged(entity, clip)
	}
}

func syncTabs(world *ecs.World, skin *Skin) {
	hasTabs := false
	for range world.QueryEntities(ecs.Type[Tab](), ecs.With[scene.Size2D]()).All {
		hasTabs = true
		break
	}
	if !hasTabs {
		return
	}
	hierarchy := world.FrameValue[tabHierarchyScratch, tabHierarchy]()
	var versions [2]uint64
	versions[0], versions[1] = world.ComponentRevision[scene.Parent]()
	if !hierarchy.initialized || hierarchy.versions != versions {
		hierarchy.children = hierarchy.children[:0]
		if hierarchy.ranges == nil {
			hierarchy.ranges = make(map[ecs.Entity]tabChildRange)
		} else {
			clear(hierarchy.ranges)
		}
		for entity, access := range world.Query[scene.Parent]().All {
			parent := access.Get()

			hierarchy.children = append(hierarchy.children, tabParentChild{parent: parent.Entity, child: entity})
		}
		smallsort.SortFunc(hierarchy.children, compareTabParentChild)
		for start := 0; start < len(hierarchy.children); {
			end := start + 1
			for end < len(hierarchy.children) && hierarchy.children[end].parent == hierarchy.children[start].parent {
				end++
			}
			hierarchy.ranges[hierarchy.children[start].parent] = tabChildRange{start: start, end: end}
			start = end
		}
		hierarchy.versions, hierarchy.initialized = versions, true
	}
	parentChildren, childRanges := hierarchy.children, hierarchy.ranges
	for entity, access := range world.Query2[Tab, scene.Size2D]().All {
		tabAccess := access.A
		sizeAccess := access.B

		tab := tabAccess.Ref()
		ecs.CommitComponent(sizeAccess, scene.Size2D{Width: tab.Width, Height: tab.Height})
		style := styleFor(world, entity, &skin.Tab)
		frame := style.Frame
		frame.Border = scene.Shape2D{}
		applySurface(world, entity, tab.Width, tab.Height, frame)
		headerHeight := tab.HeaderHeight
		if headerHeight < 0 {
			headerHeight = 0
		}
		itemCount, customWidths := 0, true
		children := tabChildren(parentChildren, childRanges, entity)
		for _, relation := range children {
			if item := world.GetRef[TabItem](relation.child); item != nil {
				itemCount++
				customWidths = customWidths && item.Width > 0
			}
		}
		customWidths = customWidths && itemCount > 0
		itemWidth := tab.Width
		if itemCount > 0 && !customWidths {
			itemWidth = tab.Width / float32(itemCount)
		}
		x := float32(0)
		for _, relation := range children {
			child := relation.child
			if item := world.GetRef[TabItem](child); item != nil {
				width := itemWidth
				if customWidths {
					width = item.Width
				}
				if transform, ok := world.Get[scene.UITransform](child); ok {
					transform.Translation.X.Value, transform.Translation.Y.Value = x, 0
					world.SetIfChanged(child, transform)
				}
				SetControlBounds(world, child, width, headerHeight)
				SetControlDisabled(world, child, item.Disabled)
				world.SetIfChanged(child, scene.Size2D{Width: width, Height: headerHeight})
				x += width
			}
			if panel := world.GetRef[TabPanel](child); panel != nil {
				contentHeight := tab.Height - headerHeight
				if contentHeight < 0 {
					contentHeight = 0
				}
				if transform, ok := world.Get[scene.UITransform](child); ok {
					transform.Translation.X.Value, transform.Translation.Y.Value = 0, headerHeight
					world.SetIfChanged(child, transform)
				}
				panelStyle := styleFor(world, child, style)
				applySurface(world, child, tab.Width, contentHeight, panelStyle.Panel)
				setTabSubtreeVisible(world, parentChildren, childRanges, child, tab.Selected == panel.Index)
			}
		}
	}
}

func tabChildren(parentChildren []tabParentChild, childRanges map[ecs.Entity]tabChildRange, parent ecs.Entity) []tabParentChild {
	childRange, ok := childRanges[parent]
	if !ok {
		return nil
	}
	return parentChildren[childRange.start:childRange.end]
}

func syncButtonGroups(world *ecs.World, skin *Skin) {
	positions := world.FrameScratchMap[buttonGroupPositionsScratch, buttonGroupPositionKey, float32]()
	for groupEntity, access := range world.Query[ButtonGroup]().All {
		groupAccess := access

		group := groupAccess.Ref()
		x := float32(0)
		dividerX := float32(0)
		for index, button := range group.Buttons {
			control, hasControl := controlViewFor(world, button)
			if hasControl {
				dividerX += control.Width
				positions[buttonGroupPositionKey{groupEntity, index}] = dividerX
			}
			item, ok := world.Get[buttonGroupItem](button)
			if !ok || item.Group != groupEntity {
				continue
			}
			setUIPosition(world, button, x, 0)
			if hasControl {
				SetControlBounds(world, button, control.Width, group.Height)
				setUIStackIndex(world, button, group.StackIndex)
				x += control.Width
			}
		}
		// Missing controls have no boundary; retain the group's terminal position.
		positions[buttonGroupPositionKey{groupEntity, -1}] = dividerX
		if group.Width != x {
			groupAccess.Mut().Width = x
		}
		frame := styleFor(world, groupEntity, &skin.ButtonGroup).Frame
		frame.Border = scene.Shape2D{}
		applySurface(world, groupEntity, group.Width, group.Height, frame)
	}
	for entity, access := range world.Query3[buttonGroupDivider, scene.UITransform, scene.Size2D]().All {
		if !func(entity ecs.Entity, dividerAccess ecs.ComponentAccess[buttonGroupDivider], transformAccess ecs.ComponentAccess[scene.UITransform], sizeAccess ecs.ComponentAccess[scene.Size2D]) bool {
			divider := dividerAccess.Ref()
			nextTransform, nextSize := transformAccess.Get(), sizeAccess.Get()
			transform, size := &nextTransform, &nextSize
			defer func() {
				ecs.CommitComponent(transformAccess, nextTransform)
				ecs.CommitComponent(sizeAccess, nextSize)
			}()
			group, ok := world.Get[ButtonGroup](divider.Group)
			if !ok || divider.Index < 0 || divider.Index >= len(group.Buttons) {
				size.Width = 0
				size.Height = 0
				return true
			}
			x, found := positions[buttonGroupPositionKey{divider.Group, divider.Index}]
			if !found {
				x = positions[buttonGroupPositionKey{divider.Group, -1}]
			}
			inset := min(max(divider.Inset, 0), group.Height*0.5)
			transform.Translation.X.Value = x - divider.Width*0.5
			transform.Translation.Y.Value = inset
			size.Width = divider.Width
			size.Height = group.Height - inset*2
			setUIStackIndex(world, entity, group.StackIndex+2)
			surface := styleFor(world, divider.Group, &skin.ButtonGroup).Divider
			if divider.CustomColor {
				surface = ColorSurface(divider.Color)
			}
			applySurface(world, entity, size.Width, size.Height, surface)
			return true
		}(entity, access.A, access.B, access.C) {
			break
		}
	}
}

func syncJoinedEdges(world *ecs.World, skin *Skin) {
	for entity, access := range world.Query4[joinedEdge, scene.UITransform, scene.Size2D, scene.Visibility]().All {
		if !func(entity ecs.Entity, edgeAccess ecs.ComponentAccess[joinedEdge], transformAccess ecs.ComponentAccess[scene.UITransform], sizeAccess ecs.ComponentAccess[scene.Size2D], visibilityAccess ecs.ComponentAccess[scene.Visibility]) bool {
			edge := edgeAccess.Ref()
			nextTransform, nextSize := transformAccess.Get(), sizeAccess.Get()
			transform, size := &nextTransform, &nextSize
			defer func() {
				ecs.CommitComponent(transformAccess, nextTransform)
				ecs.CommitComponent(sizeAccess, nextSize)
			}()
			nextVisibility := visibilityAccess.Get()
			nextVisibility.Visible = hierarchyVisible(world, edge.Owner)
			ecs.CommitComponent(visibilityAccess, nextVisibility)
			control, ok := controlViewFor(world, edge.Owner)
			if !ok {
				size.Width = 0
				size.Height = 0
				return true
			}
			radius := cornerRadiusPixels(world, edge.Owner, control.Width, control.Height)
			transform.Translation.X.Value = 0
			transform.Translation.Y.Value = 0
			switch edge.Side {
			case joinedEdgeRight:
				transform.Translation.X.Value = control.Width - radius
			case joinedEdgeBottom:
				transform.Translation.Y.Value = control.Height - radius
			}
			if edge.Side == joinedEdgeTop || edge.Side == joinedEdgeBottom {
				size.Width = control.Width
				size.Height = radius
			} else {
				size.Width = radius
				size.Height = control.Height
			}
			setUIStackIndex(world, entity, control.StackIndex+1)
			surface := controlSurface(world, edge.Owner, &control, skin)
			if item := world.GetRef[TabItem](edge.Owner); item != nil {
				if tabs := world.GetRef[Tab](item.Tabs); tabs != nil && tabs.ItemBorders {
					surface.Border = scene.Shape2D{}
				}
			}
			if _, ok := world.Get[Button](edge.Owner); ok {
				var style *ButtonStyle
				if item, grouped := world.Get[buttonGroupItem](edge.Owner); grouped {
					style = &styleFor(world, item.Group, &skin.ButtonGroup).Button
				} else if world.Has[Menu](edge.Owner) {
					style = &styleFor(world, edge.Owner, &skin.Menu).Trigger
				} else {
					variant, _ := world.Get[ButtonVariant](edge.Owner)
					style = buttonStyleFor(skin, variant, world.Has[Danger](edge.Owner))
					style = styleFor(world, edge.Owner, style)
				}
				surface = style.JoinedEdge.Resolve(controlState(&control, false))
			}
			applySurface(world, entity, size.Width, size.Height, surface)
			return true
		}(entity, access.A, access.B, access.C, access.D) {
			break
		}
	}
}

func syncProgress(world *ecs.World, skin *Skin) {
	for entity, access := range world.Query[Progress]().All {
		progress := access.Get()

		widgetWidth := float32(0)
		widgetHeight := float32(0)
		if size := world.GetRef[scene.Size2D](entity); size != nil {
			widgetWidth = size.Width
			widgetHeight = size.Height
		}
		fillWidth := widgetWidth * progressRatio(progress)
		if progress.Indeterminate {
			fillWidth = widgetWidth * 0.35
		}
		style := styleFor(world, entity, &skin.Progress)
		applySurface(world, progress.Fill, fillWidth, widgetHeight, style.Fill)
		if progress.Thumb != 0 {
			setVisible(world, progress.Thumb, progress.Slider && !progress.Indeterminate)
			thumbSize := float32(0)
			if control, exists := controlViewFor(world, progress.Thumb); exists {
				thumbSize = control.Width
			}
			setUIPosition(world, progress.Thumb, fillWidth-thumbSize*.5, (widgetHeight-thumbSize)*.5)
		}
	}
}

func syncImageGridSurfaces(world *ecs.World, skin *Skin) {
	for entity, access := range world.Query2[imageGridCell, scene.Size2D]().All {
		cell := access.A.Ref()
		size := access.B.Ref()

		style := styleFor(world, cell.Grid, &skin.ImageGrid)
		applySurface(world, entity, size.Width, size.Height, style.Cell)
	}
}

func syncTextVisibility(world *ecs.World) {
	for entity, row := range world.Query2[Relation[scene.Text2D], scene.Visibility]().All {
		owner := row.A.Ref().Owner
		// Authored text has its own visibility. The popup label uses the
		// authored font but follows its option's visibility.
		if world.Has[Relation[Control]](entity) && !(world.Has[Part[ItemPart]](entity) && isHTMLSelectorItem(world, owner)) {
			continue
		}
		visibility := world.GetRef[scene.Visibility](owner)
		ecs.CommitComponent(row.B, scene.Visibility{Visible: visibility == nil || visibility.Visible})
	}
}

func syncSurfaceElementVisibility(world *ecs.World) {
	for entity, access := range world.Query2[Relation[SurfaceStyle], scene.Visibility]().All {
		if !func(entity ecs.Entity, visualAccess ecs.ComponentAccess[Relation[SurfaceStyle]], visibilityAccess ecs.ComponentAccess[scene.Visibility]) bool {
			if world.Has[Relation[Control]](entity) {
				return true
			}
			visual := visualAccess.Ref()
			nextVisibility := *visibilityAccess.Ref()
			visibility := &nextVisibility
			defer func() { ecs.CommitComponent(visibilityAccess, nextVisibility) }()
			ownerVisibility := world.GetRef[scene.Visibility](visual.Owner)
			visibility.Visible = ownerVisibility == nil || ownerVisibility.Visible
			switch {
			case world.Has[Part[MenuPanelPart]](entity):
				menu := world.GetRef[Menu](visual.Owner)
				visibility.Visible = menu != nil && menu.Open
			case world.Has[Part[TabItemBorderPart]](entity):
				item := world.GetRef[TabItem](visual.Owner)
				side := world.GetRef[TabItemBorder](entity)
				if item != nil {
					tabs := world.GetRef[Tab](item.Tabs)
					visibility.Visible = (visibility.Visible) && (side != nil) && (tabs != nil) && (tabs.ItemBorders) && (tabs.Selected != item.Index || side.Side != TabItemBorderBottom)
				} else {
					visibility.Visible = false
				}
			case world.Has[Part[CaretPart]](entity):
				_, _, _, focused := textFieldState(world, visual.Owner)
				visibility.Visible = visibility.Visible && focused && CaretVisible(world)
			case world.Has[Part[SelectionPart]](entity):
				start, end, focused := textFieldSelection(world, visual.Owner)
				visibility.Visible = visibility.Visible && focused && start != end
			}
			return true
		}(entity, access.A, access.B) {
			break
		}
	}
}

type controlPartSync func(*ecs.World, ecs.Entity, ecs.Entity, scene.UITransform, scene.Size2D, *Skin, syncMetrics) (scene.UITransform, bool)

func syncSelectorPopupPart(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, size *scene.Size2D, skin *Skin, metrics syncMetrics) bool {
	switch {
	case world.Has[Part[SelectorPanelPart]](entity):
		syncSelectorPanel(world, entity, owner, false, transform, skin)
	case world.Has[Part[SelectorPanelBorderPart]](entity):
		syncSelectorPanel(world, entity, owner, true, transform, skin)
	case world.Has[Part[SelectorScrollTrackPart]](entity):
		syncSelectorScrollElement(world, entity, owner, false, transform, size, skin, metrics.selectors)
	case world.Has[Part[SelectorScrollThumbPart]](entity):
		syncSelectorScrollElement(world, entity, owner, true, transform, size, skin, metrics.selectors)
	default:
		return false
	}
	return true
}

func syncWidgetPart(world *ecs.World, entity, owner ecs.Entity, transform scene.UITransform, size scene.Size2D, skin *Skin, metrics syncMetrics) (scene.UITransform, bool) {
	switch {
	case world.Has[Part[BodyPart]](entity):
		control, ok := controlViewFor(world, owner)
		if ok {
			transform.Translation.X.Value, transform.Translation.Y.Value = 0, 0
			setUIStackIndex(world, entity, control.StackIndex)
			surface := controlSurface(world, owner, &control, skin)
			if item := world.GetRef[TabItem](owner); item != nil {
				if tabs := world.GetRef[Tab](item.Tabs); tabs != nil && tabs.ItemBorders {
					surface.Border = scene.Shape2D{}
				}
			}
			applySurface(world, entity, control.Width, control.Height, surface)
		}
	case world.Has[Part[IconPart]](entity):
		syncIconElement(world, entity, owner, &transform, &size, metrics.labelWidths[owner])
	case world.Has[Part[TrackPart]](entity):
		syncCheckboxElement(world, entity, owner, false, &transform, &size, skin)
	case world.Has[Part[KnobPart]](entity):
		syncCheckboxElement(world, entity, owner, true, &transform, &size, skin)
	case world.Has[Part[FrameBorderPart]](entity):
		syncFrameBorder(world, entity, owner, &transform, &size, skin)
	case world.Has[Part[TabItemBorderPart]](entity):
		syncTabItemBorder(world, entity, owner, &transform, &size, skin)
	case world.Has[Part[NumberInputBorderPart]](entity):
		syncNumberInputBorder(world, entity, owner, &transform, &size, skin)
	case world.Has[Part[NumberStepIconPart]](entity):
		syncNumberInputStepIcon(world, entity, owner, &transform, &size)
	case world.Has[Part[SelectorIconPart]](entity):
		syncSelectorIcon(world, entity, owner, &transform, &size)
	case world.Has[Part[MenuPanelPart]](entity):
		syncMenuPanelElement(world, entity, owner, &transform, &size, skin, metrics.menus)
	case world.Has[Part[ContextMenuPanelPart]](entity):
		syncContextMenuPanelElement(world, entity, owner, &transform, &size, skin, metrics.contextMenus)
	default:
		handled := syncSelectorPopupPart(world, entity, owner, &transform, &size, skin, metrics)
		return transform, handled
	}
	return transform, true
}

func syncSurfaceElements(world *ecs.World, skin *Skin, metrics syncMetrics) {
	syncControlSurfaces(world, skin, metrics, syncWidgetPart)
}

func syncControlSurfaces(world *ecs.World, skin *Skin, metrics syncMetrics, syncPart controlPartSync) {
	var valueTexts map[ecs.Entity]ecs.Entity
	var selections *textSelectionScratch
	var scrollTexts map[ecs.Entity]textareaScrollMetrics
	for entity, access := range world.Query3[Relation[SurfaceStyle], scene.UITransform, scene.Size2D]().All {
		if !func(entity ecs.Entity, visualAccess ecs.ComponentAccess[Relation[SurfaceStyle]], transformAccess ecs.ComponentAccess[scene.UITransform], sizeAccess ecs.ComponentAccess[scene.Size2D]) bool {
			visual := visualAccess.Ref()
			nextTransform, nextSize := *transformAccess.Ref(), *sizeAccess.Ref()
			transform, size := &nextTransform, &nextSize
			defer func() { ecs.CommitComponent(transformAccess, nextTransform) }()
			if updated, handled := syncPart(world, entity, visual.Owner, nextTransform, nextSize, skin, metrics); handled {
				nextTransform = updated
				return true
			}
			switch {
			case isScrollPart(world, entity):
				if scrollTexts == nil {
					scrollTexts = world.FrameScratchMap[textareaScrollMetrics, ecs.Entity, textareaScrollMetrics]()
				}
				syncScrollAreaElement(world, entity, visual.Owner, transform, size, skin, scrollTexts)
			case world.Has[Part[CaretPart]](entity):
				if valueTexts == nil {
					valueTexts = partEntities[ValuePart, scene.Text2D](world)
				}
				syncCaretElement(world, entity, visual.Owner, valueTexts[visual.Owner], transform, size, skin)
			case world.Has[Part[SelectionPart]](entity):
				if valueTexts == nil {
					valueTexts = partEntities[ValuePart, scene.Text2D](world)
				}
				if world.Has[scene.UIVisualRects2D](entity) {
					syncNativeSelection(world, entity, visual.Owner, valueTexts[visual.Owner], skin)
					return true
				}
				if selections == nil {
					selections = world.FrameValue[textSelectionScratch, textSelectionScratch]()
					selections.rows = selections.rows[:0]
					clear(selections.owners)
					if selections.owners == nil {
						selections.owners = make(map[ecs.Entity]textSelectionSpan)
					}
				}
				indexed, _ := world.Get[Indexed[SelectionPart]](entity)
				syncSelectionElement(world, entity, visual.Owner, valueTexts[visual.Owner], indexed.Value, transform, size, skin, selections)
			}
			return true
		}(entity, access.A, access.B, access.C) {
			break
		}
	}
}

func prepareScrollAreas(world *ecs.World) {
	for entity, access := range world.Query2[ScrollArea, scene.ClipRect2D]().All {
		area := access.A.Ref()
		clip := access.B.Ref()

		nextClip := *clip
		prepareScrollArea(world, entity, area, &nextClip)
		world.SetIfChanged(entity, nextClip)
	}
}

func prepareScrollArea(world *ecs.World, entity ecs.Entity, area *ScrollArea, clip *scene.ClipRect2D) {
	metrics := area.Measure()
	if clip != nil {
		clip.X, clip.Y = 0, 0
		clip.Width, clip.Height = metrics.ViewportWidth, metrics.ViewportHeight
	}
	scrollValue, scrollOK := world.Get[scene.UIScroll](entity)
	if !scrollOK {
		return
	}
	scroll := &scrollValue
	world.SetIfChanged(entity, scene.Size2D{Width: area.Width, Height: area.Height})
	scroll.ViewportSize = mgl32.Vec2{metrics.ViewportWidth, metrics.ViewportHeight}
	scroll.ContentSize = mgl32.Vec2{area.ContentWidth, area.ContentHeight}
	scroll.WheelStep = scrollWheelStep(area.WheelStep)
	scroll.DisableInput = area.Controlled || !hierarchyVisible(world, entity)
	scroll.ScrollbarSize = scrollBarSize(area.BarSize)
	scroll.ScrollbarMinThumbSize = scrollMinThumbSize(area.MinThumbSize)
	scroll.DisableDrag = area.DisableDrag
	scroll.Horizontal = metrics.HorizontalVisible
	scroll.Vertical = metrics.VerticalVisible
	world.SetIfChanged(entity, scrollValue)
}

func finalizeScrollAreas(world *ecs.World) {
	for entity, access := range world.Query2[ScrollContent, scene.UITransform]().All {
		if !func(_ ecs.Entity, contentAccess ecs.ComponentAccess[ScrollContent], transformAccess ecs.ComponentAccess[scene.UITransform]) bool {
			content := contentAccess.Ref()
			nextTransform := *transformAccess.Ref()
			transform := &nextTransform
			defer func() { ecs.CommitComponent(transformAccess, nextTransform) }()
			offset, ok := GetScrollAreaOffset(world, content.Area)
			if !ok {
				return true
			}
			transform.Translation.X.Value = content.X - offset.X()
			transform.Translation.Y.Value = content.Y - offset.Y()
			return true
		}(entity, access.A, access.B) {
			break
		}
	}
	html.SyncScrollContent(world)
	html.SyncScrollbars(world)
}

func progressRatio(progress Progress) float32 {
	minValue := progress.Min
	maxValue := progress.Max
	if maxValue == minValue {
		maxValue = minValue + 1
	}
	ratio := (progress.Value - minValue) / (maxValue - minValue)
	if ratio < 0 {
		return 0
	}
	if ratio > 1 {
		return 1
	}
	return ratio
}

func syncCheckboxElement(world *ecs.World, entity, owner ecs.Entity, knob bool, transform *scene.UITransform, size *scene.Size2D, skin *Skin) {
	control, ok := controlViewFor(world, owner)
	if !ok {
		return
	}
	toggle := world.GetRef[Toggle[bool]](owner)
	if toggle == nil {
		return
	}
	boxSize := checkboxBoxSize(control.Height)
	boxY := (control.Height - boxSize) * 0.5
	style := styleFor(world, owner, &skin.Checkbox)
	state := controlState(&control, false)
	if !knob {
		transform.Translation.X.Value = 0
		transform.Translation.Y.Value = boxY
		size.Width = boxSize
		size.Height = boxSize
		surface := style.Track.Resolve(toggle.Value, state)
		setUIStackIndex(world, entity, control.StackIndex)
		applySurface(world, entity, boxSize, boxSize, surface)
	} else {
		if !toggle.Value {
			size.Width = 0
			size.Height = 0
			applySurface(world, entity, 0, 0, SurfaceStyle{})
			return
		}
		markSize := boxSize - 6
		if markSize < 10 {
			markSize = 10
		}
		transform.Translation.X.Value = 3
		transform.Translation.Y.Value = boxY + (boxSize-markSize)*0.5
		size.Width = markSize
		size.Height = markSize
		surface := style.Mark.Resolve(state)
		setUIStackIndex(world, entity, control.StackIndex+1)
		applySurface(world, entity, markSize, markSize, surface)
	}
}

func syncContextMenuPanelElement(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, size *scene.Size2D, skin *Skin, metrics map[ecs.Entity]itemMetrics) {
	menu := world.GetRef[ContextMenu](owner)
	if menu == nil {
		return
	}
	transform.Translation.X.Value = 0
	transform.Translation.Y.Value = 0
	padding := menuPadding(menu.Padding)
	metric := metrics[owner]
	contentWidth := metric.width
	height := itemPanelHeight(metric.count, menu.ItemHeight, padding)
	size.Width = menuPanelWidth(menu.Width, padding, contentWidth)
	size.Height = height
	setUIStackIndex(world, entity, menu.StackIndex+1)
	style := styleFor(world, owner, &skin.ContextMenu)
	applySurface(world, entity, size.Width, size.Height, style.Popup)
}

func syncMenuPanelElement(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, size *scene.Size2D, skin *Skin, metrics map[ecs.Entity]itemMetrics) {
	menu := world.GetRef[Menu](owner)
	if menu == nil {
		return
	}
	padding := menuPadding(menu.Padding)
	metric := metrics[owner]
	contentWidth := metric.width
	transform.Translation.X.Value = 0
	transform.Translation.Y.Value = menu.ItemHeight
	size.Width = menuPanelWidth(menu.Width, padding, contentWidth)
	size.Height = itemPanelHeight(metric.count, menu.ItemHeight, padding)
	setUIStackIndex(world, entity, menu.StackIndex+1)
	style := styleFor(world, owner, &skin.Menu)
	applySurface(world, entity, size.Width, size.Height, style.Popup)
}

func syncScrollAreaElement(world *ecs.World, entity, owner ecs.Entity, transform *scene.UITransform, size *scene.Size2D, skin *Skin, scrollTexts map[ecs.Entity]textareaScrollMetrics) {
	if textarea := world.GetRef[Textarea](owner); textarea != nil {
		syncTextareaScrollElement(world, entity, owner, textarea, transform, size, skin, scrollTexts)
		return
	}
	area := world.GetRef[ScrollArea](owner)
	if area == nil {
		return
	}
	metrics := area.Measure()
	offset, _ := GetScrollAreaOffset(world, owner)
	barSize := scrollBarSize(area.BarSize)
	thumbBarSize := scrollThumbBarSize(area.ThumbBarSize, area.BarSize)
	hoverBarSize := scrollHoverBarSize(area.HoverBarSize, area.ThumbBarSize, area.BarSize)
	barStackIndex := area.StackIndex
	if area.ScrollBarStackIndex != 0 {
		barStackIndex = area.ScrollBarStackIndex
	}
	style := styleFor(world, owner, &skin.Scroll)
	var surface SurfaceStyle
	switch {
	case world.Has[Part[ScrollTrackHorizontalPart]](entity):
		transform.Translation.X.Value = 0
		transform.Translation.Y.Value = max(area.Height-barSize, 0)
		size.Width = visibleLength(metrics.HorizontalVisible, metrics.ViewportWidth)
		size.Height = visibleLength(metrics.HorizontalVisible, barSize)
		surface = style.Track
	case world.Has[Part[ScrollTrackVerticalPart]](entity):
		transform.Translation.X.Value = max(area.Width-barSize, 0)
		transform.Translation.Y.Value = 0
		size.Width = visibleLength(metrics.VerticalVisible, barSize)
		size.Height = visibleLength(metrics.VerticalVisible, metrics.ViewportHeight)
		surface = style.Track
	case world.Has[Part[ScrollThumbHorizontalPart]](entity):
		thumbHeight := thumbBarSize
		if area.HoverHorizontal || area.DraggingHorizontal {
			thumbHeight = hoverBarSize
		}
		thumbWidth := scrollThumbSize(metrics.ViewportWidth, metrics.ViewportWidth, area.ContentWidth, area.MinThumbSize)
		transform.Translation.X.Value = scrollThumbOffset(metrics.ViewportWidth, thumbWidth, offset.X(), metrics.MaxScrollX)
		transform.Translation.Y.Value = max(area.Height-barSize, 0) + (barSize-thumbHeight)*0.5
		size.Width = visibleLength(metrics.HorizontalVisible, thumbWidth)
		size.Height = visibleLength(metrics.HorizontalVisible, thumbHeight)
		barStackIndex++
		state := ControlState{Hovered: area.HoverHorizontal || area.DraggingHorizontal, Pressed: area.DraggingHorizontal}
		surface = style.Thumb.Resolve(state)
	case world.Has[Part[ScrollThumbVerticalPart]](entity):
		thumbWidth := thumbBarSize
		if area.HoverVertical || area.DraggingVertical {
			thumbWidth = hoverBarSize
		}
		thumbHeight := scrollThumbSize(metrics.ViewportHeight, metrics.ViewportHeight, area.ContentHeight, area.MinThumbSize)
		transform.Translation.X.Value = max(area.Width-barSize, 0) + (barSize-thumbWidth)*0.5
		transform.Translation.Y.Value = scrollThumbOffset(metrics.ViewportHeight, thumbHeight, offset.Y(), metrics.MaxScrollY)
		size.Width = visibleLength(metrics.VerticalVisible, thumbWidth)
		size.Height = visibleLength(metrics.VerticalVisible, thumbHeight)
		barStackIndex++
		state := ControlState{Hovered: area.HoverVertical || area.DraggingVertical, Pressed: area.DraggingVertical}
		surface = style.Thumb.Resolve(state)
	default:
		return
	}
	width, height := size.Width, size.Height
	setUIStackIndex(world, entity, barStackIndex)
	applySurface(world, entity, width, height, surface)
}

type textareaScrollMetrics struct {
	textareaScrollGeometry
	control   controlView
	hoverAxis uint8
	valid     bool
}

func measureTextareaScroll(world *ecs.World, owner ecs.Entity) textareaScrollMetrics {
	control, ok := controlViewFor(world, owner)
	geometry, measured := textareaScrollGeometryFor(world, owner)
	if !ok || !measured {
		return textareaScrollMetrics{}
	}
	metrics := textareaScrollMetrics{textareaScrollGeometry: geometry, control: control, valid: true}
	if state, ok := world.GetResource[*input.State](); ok && state != nil {
		pointer := state.Pointer()
		if x, y, ok := textareaLocalPoint(world, owner, pointer.X, pointer.Y); ok {
			metrics.hoverAxis = textareaScrollAxisAt(geometry, x, y)
		}
	}
	return metrics
}

func syncTextareaScrollElement(world *ecs.World, entity, owner ecs.Entity, textarea *Textarea, transform *scene.UITransform, size *scene.Size2D, skin *Skin, scrollTexts map[ecs.Entity]textareaScrollMetrics) {
	metrics, exists := scrollTexts[owner]
	if !exists {
		metrics = measureTextareaScroll(world, owner)
		scrollTexts[owner] = metrics
	}
	if !metrics.valid {
		applySurface(world, entity, 0, 0, SurfaceStyle{})
		return
	}
	control := metrics.control
	contentWidth, contentHeight := metrics.contentWidth, metrics.contentHeight
	trackX, trackY := metrics.trackX, metrics.trackY
	viewportWidth, viewportHeight := metrics.viewportWidth, metrics.viewportHeight
	horizontal, vertical := metrics.horizontal, metrics.vertical
	barSize := metrics.barSize
	trackWidth, trackHeight := metrics.trackWidth, metrics.trackHeight
	barStackIndex := control.StackIndex + 3
	if world.Has[Part[ScrollThumbHorizontalPart]](entity) || world.Has[Part[ScrollThumbVerticalPart]](entity) {
		barStackIndex++
	}
	setUIStackIndex(world, entity, barStackIndex)
	style := styleFor(world, owner, &skin.Scroll)
	switch {
	case world.Has[Part[ScrollTrackHorizontalPart]](entity):
		transform.Translation.X.Value = trackX
		transform.Translation.Y.Value = metrics.horizontalY
		size.Width = visibleLength(horizontal, trackWidth)
		size.Height = visibleLength(horizontal, barSize)
		applySurface(world, entity, size.Width, size.Height, style.Track)
	case world.Has[Part[ScrollTrackVerticalPart]](entity):
		transform.Translation.X.Value = metrics.verticalX
		transform.Translation.Y.Value = trackY
		size.Width = visibleLength(vertical, barSize)
		size.Height = visibleLength(vertical, trackHeight)
		applySurface(world, entity, size.Width, size.Height, style.Track)
	case world.Has[Part[ScrollThumbHorizontalPart]](entity):
		state := ControlState{Hovered: metrics.hoverAxis == textareaScrollAxisHorizontal, Pressed: textarea.scrollDragging && textarea.scrollDragAxis == textareaScrollAxisHorizontal}
		inset := min(max(barSize*.2, 1), 3)
		if state.Hovered || state.Pressed {
			inset = 0
		}
		thumbWidth := scrollThumbSize(trackWidth, viewportWidth, contentWidth, 20)
		transform.Translation.X.Value = trackX + scrollThumbOffset(trackWidth, thumbWidth, textarea.ScrollX, max(contentWidth-viewportWidth, 0))
		transform.Translation.Y.Value = metrics.horizontalY + inset
		size.Width = visibleLength(horizontal, thumbWidth)
		size.Height = visibleLength(horizontal, max(barSize-inset*2, 0))
		applySurface(world, entity, size.Width, size.Height, style.Thumb.Resolve(state))
	case world.Has[Part[ScrollThumbVerticalPart]](entity):
		state := ControlState{Hovered: metrics.hoverAxis == textareaScrollAxisVertical, Pressed: textarea.scrollDragging && textarea.scrollDragAxis == textareaScrollAxisVertical}
		inset := min(max(barSize*.2, 1), 3)
		if state.Hovered || state.Pressed {
			inset = 0
		}
		thumbHeight := scrollThumbSize(trackHeight, viewportHeight, contentHeight, 20)
		transform.Translation.X.Value = metrics.verticalX + inset
		transform.Translation.Y.Value = trackY + scrollThumbOffset(trackHeight, thumbHeight, textarea.ScrollY, max(contentHeight-viewportHeight, 0))
		size.Width = visibleLength(vertical, max(barSize-inset*2, 0))
		size.Height = visibleLength(vertical, thumbHeight)
		applySurface(world, entity, size.Width, size.Height, style.Thumb.Resolve(state))
	}
}

func syncCornerRadii(world *ecs.World) {
	for entity, access := range world.Query2[CornerRadius, scene.Size2D]().All {
		radiusAccess := access.A
		sizeAccess := access.B

		radius, size := radiusAccess.Ref(), sizeAccess.Ref()
		pixels := radius.pixels(size.Width, size.Height)
		if background, ok := world.Get[scene.UIBackground2D](entity); ok && background.Shape.Kind != 0 {
			background.Shape.Radius = pixels
			world.SetIfChanged(entity, background)
		}
		if border, ok := world.Get[scene.UIBorder2D](entity); ok && border.Shape.Kind != 0 {
			border.Shape.Radius = pixels
			world.SetIfChanged(entity, border)
		}
	}
}

func cornerRadiusPixels(world *ecs.World, entity ecs.Entity, width, height float32) float32 {
	radius, ok := world.Get[CornerRadius](entity)
	if !ok {
		return 0
	}
	return radius.pixels(width, height)
}

func visibleLength(visible bool, size float32) float32 {
	if !visible {
		return 0
	}
	return size
}

func itemPanelHeight(count int, itemHeight, padding float32) float32 {
	return itemHeight*float32(count) + padding*2
}

func collectSyncMetrics(world *ecs.World) syncMetrics {
	metrics := syncMetrics{
		menus:        collectItemMetricCounts[Menu](world),
		contextMenus: collectItemMetricCounts[ContextMenu](world),
		selectors:    collectSelectorCounts(world),
	}
	for entity, access := range world.Query2[Relation[scene.Text2D], scene.Text2D]().All {
		visual := access.A.Ref()
		text := access.B.Ref()

		var menuOwner, contextOwner, selectorOwner ecs.Entity
		if world.Has[Part[ItemPart]](entity) {
			menuOwner = itemMetricOwner[Menu](world, visual.Owner)
			contextOwner = itemMetricOwner[ContextMenu](world, visual.Owner)
			selectorOwner = itemMetricOwner[Selector](world, visual.Owner)
		} else if world.Has[Part[LabelPart]](entity) {
			if _, ok := metrics.menus[visual.Owner]; ok {
				menuOwner = visual.Owner
			}
		}
		if menuOwner != 0 || contextOwner != 0 || selectorOwner != 0 {
			// Measurement may refresh Text2D's internal cache; it is not a semantic edit.
			if width, _, ok := scene.MeasureTextValue2D(text, text.Text()); ok {
				updateItemMetricWidth(metrics.menus, menuOwner, width)
				updateItemMetricWidth(metrics.contextMenus, contextOwner, width)
				updateSelectorWidth(metrics.selectors, selectorOwner, width)
			}
		}
	}
	return metrics
}

func collectSelectorCounts(world *ecs.World) map[ecs.Entity]selectorMetrics {
	metrics := world.FrameScratchMap[Selector, ecs.Entity, selectorMetrics]()
	for _, row := range world.Query[SelectorItem]().All {
		owner := row.Ref().Owner
		metric := metrics[owner]
		metric.count++
		metrics[owner] = metric
	}
	return metrics
}

func updateSelectorWidth(metrics map[ecs.Entity]selectorMetrics, owner ecs.Entity, width float32) {
	if owner != 0 {
		metric := metrics[owner]
		metric.width = max(metric.width, width)
		metrics[owner] = metric
	}
}

func collectItemMetricCounts[K interface{ Menu | ContextMenu }](world *ecs.World) map[ecs.Entity]itemMetrics {
	metrics := world.FrameScratchMap[itemMetricsScratch[K], ecs.Entity, itemMetrics]()
	for entity := range world.QueryEntities(ecs.Type[K]()).All {
		metrics[entity] = itemMetrics{}
	}
	for _, access := range world.Query[Item[K]]().All {
		item := access.Ref()

		metric := metrics[item.Owner]
		metric.count++
		metrics[item.Owner] = metric
	}
	return metrics
}

func itemMetricOwner[K itemMetricsControl](world *ecs.World, entity ecs.Entity) ecs.Entity {
	if item := world.GetRef[Item[K]](entity); item != nil {
		return item.Owner
	}
	return 0
}

func updateItemMetricWidth(metrics map[ecs.Entity]itemMetrics, owner ecs.Entity, width float32) {
	if owner != 0 {
		metric := metrics[owner]
		metric.width = max(metric.width, width)
		metrics[owner] = metric
	}
}

func menuPanelWidth(minWidth, padding, contentWidth float32) float32 {
	return max(minWidth, contentWidth+menuTextPaddingX*2+padding*2)
}
