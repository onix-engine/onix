package ui

import (
	"slices"
	"strings"

	"github.com/onix-engine/onix/ecs"
	"github.com/onix-engine/onix/graphics"
	"github.com/onix-engine/onix/html/element"
	"github.com/onix-engine/onix/input"
	"github.com/onix-engine/onix/internal/htmlfeatures"
	"github.com/onix-engine/onix/internal/uifeatures"
	"github.com/onix-engine/onix/mgl32"
	"github.com/onix-engine/onix/scene"
	"github.com/onix-engine/onix/text/piecetree"
	htmlui "github.com/onix-engine/onix/ui/html"
)

type htmlControlState struct {
	RenderRevision uint64
	SpacePressed   bool
	FocusVisible   bool
}

type htmlEventReaders struct {
	Events          ecs.MessageReader[scene.InputEvent]
	Focus           ecs.MessageReader[FocusChangedEvent]
	PressedSelector ecs.Entity
}

type htmlEventReadersTag struct{}
type htmlControlsScratch struct{}
type htmlFocusRebuildState struct {
	Field        TextField
	Focusable    htmlui.Focusable
	Textarea     Textarea
	ControlState htmlControlState
	Entity       ecs.Entity
	Ordinal      int
	HasField     bool
	HasTextarea  bool
	HasState     bool
	FocusVisible bool
}
type htmlSelectorRetirements struct {
	entities []ecs.Entity
	bound    bool
}
type htmlAutofocusApplied struct{}

// Shared controls only need document operations when HTML is installed.
// Bind them once per world so native widgets don't link the DOM and CSS state.
type htmlControlHandlers struct {
	keyboard    func(*ecs.World, ecs.Entity, *input.State)
	focus       func(*ecs.World, ecs.Entity, bool, bool) bool
	scroll      func(*ecs.World)
	optionColor func(*ecs.World, ecs.Entity) (graphics.ColorRGBA, bool)
}

type htmlEditHandlers struct {
	beforeInput func(*ecs.World, ecs.Entity, string, string) bool
	input       func(*ecs.World, ecs.Entity, string, string)
	submit      func(*ecs.World, ecs.Entity)
}

var htmlEditing = htmlEditHandlers{
	beforeInput: dispatchHTMLEditableBeforeInput,
	input:       publishHTMLTextInput,
	submit:      submitHTMLControl,
}

var htmlControls = htmlControlHandlers{
	keyboard:    updateHTMLKeyboard,
	focus:       htmlui.SetFocusableFocusVisible,
	scroll:      syncHTMLScroll,
	optionColor: htmlOptionColor,
}

func (systems *runtimeSystems) bindHTMLControls() {
	systems.html = &htmlControls
	if htmlfeatures.Select {
		systems.widgets.selectors = &nativeSelectors
	}
	if htmlfeatures.TextEditing {
		systems.htmlEditing = &htmlEditing
		systems.widgets.fields = &nativeFields
	}
}

func htmlHandlersFor(world *ecs.World) *htmlControlHandlers {
	systems, _ := world.GetResource[*runtimeSystems]()
	if systems == nil {
		return nil
	}
	return systems.html
}

func SetHTMLControlChecked(world *ecs.World, control ecs.Entity, checked bool) bool {
	if !htmlui.SetControlChecked(world, control, checked) {
		return false
	}
	if current, ok := world.Get[htmlui.Control](control); ok {
		refreshHTMLControlText(world, control, current)
	}
	return true
}

func SetHTMLControlSelected(world *ecs.World, control ecs.Entity, selected int) bool {
	if !htmlui.SetControlSelected(world, control, selected) {
		return false
	}
	syncHTMLSelectorState(world, control)
	return true
}

func SetHTMLControlOptionSelected(world *ecs.World, control ecs.Entity, option int, selected bool) bool {
	if !htmlui.SetControlOptionSelected(world, control, option, selected) {
		return false
	}
	syncHTMLSelectorState(world, control)
	return true
}

func SetHTMLControlSelectionRange(world *ecs.World, control ecs.Entity, anchor, focus int) bool {
	if !htmlui.SetControlSelectionRange(world, control, anchor, focus) {
		return false
	}
	syncHTMLSelectorState(world, control)
	return true
}

func ResetHTMLForm(world *ecs.World, owner ecs.Entity, formID string) bool {
	if !htmlui.HasForm(world, owner, formID) {
		return false
	}
	event := htmlui.PublishEvent(world, htmlui.Event{Entity: owner, ID: formID, FormID: formID, Kind: htmlui.EventReset, Bubbles: true, Cancelable: true})
	if event.DefaultPrevented || !htmlui.ResetForm(world, owner, formID) {
		return false
	}
	syncHTMLControlsAfterReset(world, owner)
	return true
}

func SyncHTMLSystem(name string) ecs.SystemConfig {
	if name == "" {
		name = "sync_html"
	}
	return ecs.SystemConfig{Name: name, System: func(context *ecs.SystemContext) error {
		// Explicit sync can also supply HTML controls to a widget-only world.
		if context != nil && context.World != nil && htmlHandlersFor(context.World) == nil {
			runtimeSystemsFor(context.World).bindHTMLControls()
		}
		return syncHTMLRuntime(context)
	}}
}

func SyncHTML(world *ecs.World) error {
	return SyncHTMLSystem("").Run(world)
}

func syncHTMLScroll(world *ecs.World) {
	if uifeatures.Scroll {
		htmlui.SyncScrollContent(world)
		htmlui.SyncScrollbars(world)
	}
}

// RefreshHTMLScope includes newly created UI children in the current scene query scope.
type RefreshHTMLScope func()

func refreshUIChildren(world *ecs.World) {
	if refresh, ok := world.GetResource[RefreshHTMLScope](); ok {
		refresh()
	}
}

func syncHTMLRuntime(context *ecs.SystemContext) error {
	if context == nil || context.World == nil {
		return nil
	}
	request, _ := context.World.GetResource[*scene.RenderRequest]()
	needsFrame := request != nil && htmlui.NeedsFrame(context.World)
	state, preserve := captureHTMLFocusRebuildState(context.World)
	if err := htmlui.SyncSystem("").System(context); err != nil {
		return err
	}
	if needsFrame {
		request.Request()
	}
	replacedFocus := preserve && (!context.World.IsAlive(state.Entity) || !context.World.Has[htmlui.Focusable](state.Entity))
	if replacedFocus {
		// Enrich the replacement before restoring native focus and composition.
		refreshUIChildren(context.World)
	}
	enrichHTMLControls(context.World)
	if replacedFocus {
		restoreHTMLFocusRebuildState(context.World, state)
	}
	if inputState, ok := context.World.GetResource[*uiEventState](); ok && inputState != nil && inputState.Focused != 0 && !scene.IsInteractive(context.World, inputState.Focused) {
		focus(context.World, inputState, 0)
	}
	autofocusHTMLElement(context.World)
	return nil
}

func captureHTMLFocusRebuildState(world *ecs.World) (htmlFocusRebuildState, bool) {
	input, ok := world.GetResource[*uiEventState]()
	if !ok || input == nil || input.Focused == 0 {
		return htmlFocusRebuildState{}, false
	}
	entity := input.Focused
	focusable, ok := world.Get[htmlui.Focusable](entity)
	if !ok {
		return htmlFocusRebuildState{}, false
	}
	ordinal := 0
	if focusable.ID == "" {
		lookup := htmlFocusLookup(world)
		var found bool
		ordinal, found = lookup.ordinals[entity]
		if !found {
			ordinal = len(lookup.groups[htmlFocusGroup{owner: focusable.Owner, tag: focusable.Tag, kind: focusable.Type}])
		}
	}
	state := htmlFocusRebuildState{Entity: entity, Focusable: focusable, Ordinal: ordinal, FocusVisible: input.FocusVisible}
	if htmlfeatures.TextEditing {
		state.Field, state.HasField = world.Get[TextField](entity)
		if state.HasField && !state.Field.Focused {
			return htmlFocusRebuildState{}, false
		}
		state.Textarea, state.HasTextarea = world.Get[Textarea](entity)
	}
	state.ControlState, state.HasState = world.Get[htmlControlState](entity)
	return state, true
}

func restoreHTMLFocusRebuildState(world *ecs.World, state htmlFocusRebuildState) {
	entity, found := matchingHTMLFocusable(world, state.Focusable, state.Ordinal)
	if !found {
		if input, exists := world.GetResource[*uiEventState](); exists && input != nil {
			if input.Focused == state.Entity {
				input.Focused = 0
			}
			if input.ActivatedOnPress == state.Entity {
				input.ActivatedOnPress = 0
			}
			if input.LastInputClick == state.Entity {
				input.LastInputClick = 0
			}
		}
		if focus, exists := world.GetResource[*scene.InputFocus](); exists && focus != nil && focus.Keyboard == state.Entity {
			focus.Keyboard = 0
		}
		if capture, exists := world.GetResource[*scene.InputCapture2D](); exists && capture != nil {
			if capture.Target == state.Entity {
				capture.Target = 0
			}
			if capture.Receiver == state.Entity {
				capture.Receiver = 0
			}
		}
		if uiInputState, exists := world.GetResource[*input.State](); exists && uiInputState != nil {
			uiInputState.BlurTextInput()
		}
		return
	}
	var field *TextField
	if htmlfeatures.TextEditing && state.HasField {
		field = world.GetMut[TextField](entity)
		if field == nil {
			return
		}
		authored := *field
		*field = state.Field
		field.Placeholder, field.Password, field.MaxRunes = authored.Placeholder, authored.Password, authored.MaxRunes
		field.FontSize, field.DPI = authored.FontSize, authored.DPI
		if field.Buffer == nil {
			field.Value, field.CommittedValue = authored.Value, authored.CommittedValue
		}
		length := field.Text().Runes()
		field.Caret = max(0, min(field.Caret, length))
		field.Anchor = max(0, min(field.Anchor, length))
	}
	if htmlfeatures.TextEditing && state.HasTextarea {
		if textarea := world.GetMut[Textarea](entity); textarea != nil {
			wrap, padding, barSize, disableHorizontalScroll := textarea.Wrap, textarea.Padding, textarea.BarSize, textarea.DisableHorizontalScroll
			*textarea = state.Textarea
			textarea.Wrap, textarea.Padding, textarea.BarSize = wrap, padding, barSize
			textarea.DisableHorizontalScroll = disableHorizontalScroll
		}
	}
	if state.HasState {
		if controlState := world.GetMut[htmlControlState](entity); controlState != nil {
			*controlState = state.ControlState
		}
	}
	if input, exists := world.GetResource[*uiEventState](); exists && input != nil {
		if input.Focused == state.Entity {
			input.Focused = entity
		}
		if input.ActivatedOnPress == state.Entity {
			input.ActivatedOnPress = entity
		}
		if input.LastInputClick == state.Entity {
			input.LastInputClick = entity
		}
	}
	if focus, exists := world.GetResource[*scene.InputFocus](); exists && focus != nil && focus.Keyboard == state.Entity {
		focus.Keyboard = entity
	}
	scene.RemapInputEntity2D(world, state.Entity, entity)
	if field != nil {
		if uiInputState, exists := world.GetResource[*input.State](); exists && uiInputState != nil {
			selectionStart, selectionEnd := orderedSelection(field.Anchor, field.Caret)
			uiInputState.SetTextInputSelection(selectionStart, selectionEnd)
		}
	}
	if field == nil || field.Focused {
		htmlui.SetFocusableFocusVisible(world, entity, true, state.FocusVisible)
	}
}

func matchingHTMLFocusable(world *ecs.World, previous htmlui.Focusable, ordinal int) (ecs.Entity, bool) {
	if previous.ID == "" {
		lookup := htmlFocusLookup(world)
		entities := lookup.groups[htmlFocusGroup{owner: previous.Owner, tag: previous.Tag, kind: previous.Type}]
		if ordinal >= 0 && ordinal < len(entities) {
			return entities[ordinal], true
		}
		return 0, false
	}
	for candidate, access := range world.Query[htmlui.Focusable]().All {
		target := access.Get()

		if target.Owner != previous.Owner || target.Tag != previous.Tag || target.Type != previous.Type {
			continue
		}
		if target.ID == previous.ID {
			return candidate, true
		}
	}
	return 0, false
}

func updateHTMLRuntime(context *ecs.SystemContext) error {
	if context == nil || context.World == nil {
		return nil
	}
	world := context.World
	enrichHTMLControls(world)
	readers := context.Local[htmlEventReadersTag, htmlEventReaders]()
	for event := range readers.Events.All(world) {
		syncHTMLInputState(world, event)
		if htmlfeatures.Select && event.Kind == scene.InputEventCancel {
			readers.PressedSelector = 0
		}
		if event.Handled || !isHTMLActivationTarget(world, event.Entity) || !scene.IsInteractive(world, event.Entity) {
			continue
		}
		switch event.Kind {
		case scene.InputEventPress:
			if !htmlfeatures.Select {
				continue
			}
			if control := world.GetRef[htmlui.Control](event.Entity); control != nil && control.Tag == "select" && !control.Disabled {
				readers.PressedSelector = event.Entity
				SetHTMLSelectOpen(world, event.Entity, !control.Open)
				event.Handled = true
			}
			continue
		case scene.InputEventTap:
			event.Handled = true
		default:
			continue
		}
		pressed := readers.PressedSelector
		if htmlfeatures.Select {
			readers.PressedSelector = 0
			if item, ok := world.Get[SelectorItem](event.Entity); ok {
				handleHTMLSelectTap(world, item)
				continue
			}
		}
		control, ok := world.Get[htmlui.Control](event.Entity)
		if !ok || control.Disabled {
			continue
		}
		controlType := htmlControlType(control)
		if htmlfeatures.Forms && (controlType == "checkbox" || controlType == "radio") {
			checked := controlType == "radio" || !control.Checked()
			if checked == control.Checked() {
				writeHTMLEvent(world, event.Entity, control, htmlui.EventClick)
				continue
			}
			if SetHTMLControlChecked(world, event.Entity, checked) {
				control, _ = world.Get[htmlui.Control](event.Entity)
				writeHTMLEvent(world, event.Entity, control, htmlui.EventClick)
				writeHTMLEvent(world, event.Entity, control, htmlui.EventInput)
				writeHTMLEvent(world, event.Entity, control, htmlui.EventChange)
			}
			continue
		}
		if htmlfeatures.Select && control.Tag == "select" && pressed != event.Entity {
			SetHTMLSelectOpen(world, event.Entity, !control.Open)
		}
		writeHTMLEvent(world, event.Entity, control, htmlui.EventClick)
		switch controlType {
		case "reset":
			if !htmlfeatures.Forms || !htmlui.HasControlForm(world, event.Entity) {
				break
			}
			reset := htmlui.PublishEvent(world, htmlui.Event{
				Entity: control.Owner, ID: control.FormID, FormID: control.FormID, Kind: htmlui.EventReset,
				Bubbles: true, Cancelable: true,
			})
			if !reset.DefaultPrevented && htmlui.ResetControlForm(world, event.Entity) {
				syncHTMLControlsAfterReset(world, control.Owner)
			}
		case "submit":
			writeHTMLEvent(world, event.Entity, control, htmlui.EventSubmit)
		}
	}
	for event := range readers.Focus.All(world) {
		focusable, focusableOK := world.Get[htmlui.Focusable](event.Entity)
		if !focusableOK {
			continue
		}
		control, isControl := world.Get[htmlui.Control](event.Entity)
		if !isControl {
			htmlui.SetFocusableFocusVisible(world, event.Entity, event.Focused, event.FocusVisible)
			kind := htmlui.EventBlur
			if event.Focused {
				kind = htmlui.EventFocus
			}
			world.WriteMessage(htmlui.Event{Entity: focusable.Owner, Target: event.Entity, ID: focusable.ID, Kind: kind})
			continue
		}
		if htmlfeatures.Select && !event.Focused && control.Tag == "select" {
			SetHTMLSelectOpen(world, event.Entity, false)
		}
		if event.Focused {
			if state := world.GetMut[htmlControlState](event.Entity); state != nil {
				state.FocusVisible = event.FocusVisible || isHTMLTextControl(control)
			}
			htmlui.SetFocusableFocusVisible(world, event.Entity, true, event.FocusVisible)
			writeHTMLEvent(world, event.Entity, control, htmlui.EventFocus)
			continue
		}
		if htmlfeatures.TextEditing {
			commitHTMLControl(world, event.Entity, control)
		}
		if state := world.GetMut[htmlControlState](event.Entity); state != nil {
			state.FocusVisible = false
		}
		htmlui.SetFocusableFocusVisible(world, event.Entity, false, false)
		writeHTMLEvent(world, event.Entity, control, htmlui.EventBlur)
	}
	return nil
}

func syncHTMLControlsAfterReset(world *ecs.World, owner ecs.Entity) {
	if world == nil || owner == 0 {
		return
	}
	if htmlfeatures.Select {
		for entity, access := range world.Query[htmlui.Control]().All {
			control := access.Ref()
			if control.Owner == owner && control.Tag == "select" && !control.Open {
				setHTMLSelectorVisibility(world, entity, false)
			}
		}
	}
	for _, access := range world.Query2[htmlui.ControlText, scene.Text2D]().All {
		control := world.GetRef[htmlui.Control](access.A.Ref().Control)
		if control != nil && control.Owner == owner {
			syncHTMLControlText(access.B, control)
		}
	}
	if state, ok := world.GetResource[*uiEventState](); ok && state != nil && state.Focused != 0 {
		syncTextInputFocus(world, state.Focused)
	}
}

// syncHTMLInputState applies pointer hover styles to generated HTML
// controls without invalidating the retained DOM or rebuilding the surface.
func syncHTMLInputState(world *ecs.World, event *scene.InputEvent) {
	if world == nil || event == nil {
		return
	}
	control, ok := world.Get[htmlui.Control](event.Entity)
	if !ok {
		switch event.Kind {
		case scene.InputEventEnter:
			htmlui.SetVisualHover(world, event.Entity, true)
		case scene.InputEventLeave:
			htmlui.SetVisualHover(world, event.Entity, false)
		case scene.InputEventPress:
			htmlui.SetVisualActive(world, event.Entity, true)
		case scene.InputEventRelease, scene.InputEventCancel:
			htmlui.SetVisualActive(world, event.Entity, false)
		}
		return
	}
	if control.Owner == 0 {
		return
	}
	switch event.Kind {
	case scene.InputEventEnter:
		htmlui.SetControlHover(world, event.Entity, true)
	case scene.InputEventLeave:
		htmlui.SetControlHover(world, event.Entity, false)
	case scene.InputEventPress:
		htmlui.SetControlActive(world, event.Entity, true)
	case scene.InputEventRelease, scene.InputEventCancel:
		htmlui.SetControlActive(world, event.Entity, false)
	}
}

func isHTMLActivationTarget(world *ecs.World, entity ecs.Entity) bool {
	return world.Has[htmlui.Control](entity) || isHTMLSelectorItem(world, entity)
}

func isHTMLSelectorItem(world *ecs.World, entity ecs.Entity) bool {
	if !htmlfeatures.Select {
		return false
	}
	item := world.GetRef[SelectorItem](entity)
	return item != nil && world.Has[htmlui.Control](item.Owner)
}

// SetHTMLSelectOpen opens or closes the picker for an HTML select.
func SetHTMLSelectOpen(world *ecs.World, entity ecs.Entity, open bool) {
	if !htmlfeatures.Select {
		return
	}
	control := world.GetRef[htmlui.Control](entity)
	if control != nil && control.Tag == "select" && control.Open != open {
		world.GetMut[htmlui.Control](entity).Open = open
		setHTMLSelectorVisibility(world, entity, open)
	}
}

func handleHTMLSelectTap(world *ecs.World, item SelectorItem) {
	entity := item.Owner
	control := world.GetRef[htmlui.Control](entity)
	if control == nil || control.Tag != "select" || control.Disabled || item.Disabled {
		return
	}
	if control.Multiple {
		shift, shortcut := htmlSelectionModifiers(world)
		if updateHTMLMultipleSelection(world, entity, control, item.Index, shift, shortcut, false) {
			publishHTMLSelectChange(world, entity)
		}
		return
	}
	SetHTMLSelectOpen(world, entity, false)
	if item.Index != control.Selected && htmlui.SetControlSelected(world, entity, item.Index) {
		publishHTMLSelectChange(world, entity)
	}
}

func handleHTMLSelectInput(context *scene.FocusedInputContext) {
	if context == nil || context.World == nil || context.Event.Kind != input.EventKeyDown {
		return
	}
	world, entity := context.World, context.Entity
	control := world.GetRef[htmlui.Control](entity)
	if control == nil || control.Tag != "select" || !control.Multiple || control.Disabled || len(control.Options) == 0 {
		return
	}
	shift, shortcut := htmlSelectionModifiers(world)
	current := control.SelectionFocus
	if current < 0 {
		current = control.Selected
	}
	target := -1
	switch context.Event.Key {
	case input.KeyUp:
		target = enabledHTMLOption(control.Options, current, -1)
	case input.KeyDown:
		target = enabledHTMLOption(control.Options, current, 1)
	case input.KeyHome:
		target = enabledHTMLOption(control.Options, -1, 1)
	case input.KeyEnd:
		target = enabledHTMLOption(control.Options, len(control.Options), -1)
	case input.KeySpace:
		context.Consume()
		if !shortcut {
			return
		}
		if current < 0 || current >= len(control.Options) || control.Options[current].Disabled {
			current = enabledHTMLOption(control.Options, -1, 1)
		}
		if current < 0 {
			return
		}
		anchor := control.SelectionAnchor
		changed := htmlui.SetControlOptionSelected(world, entity, current, !control.Options[current].Selected())
		if anchor < 0 {
			anchor = current
		}
		htmlui.SetControlSelectionFocus(world, entity, anchor, current)
		if changed {
			publishHTMLSelectChange(world, entity)
		}
		return
	case input.KeyA:
		if !shortcut {
			return
		}
		context.Consume()
		first := enabledHTMLOption(control.Options, -1, 1)
		last := enabledHTMLOption(control.Options, len(control.Options), -1)
		if first >= 0 && last >= 0 && updateHTMLMultipleSelection(world, entity, control, last, true, false, true) {
			publishHTMLSelectChange(world, entity)
		}
		return
	default:
		return
	}
	context.Consume()
	if target < 0 {
		return
	}
	if shortcut && !shift {
		anchor := control.SelectionAnchor
		if anchor < 0 {
			anchor = current
		}
		htmlui.SetControlSelectionFocus(world, entity, anchor, target)
		return
	}
	if updateHTMLMultipleSelection(world, entity, control, target, shift, shortcut, false) {
		publishHTMLSelectChange(world, entity)
	}
}

func htmlSelectionModifiers(world *ecs.World) (shift, shortcut bool) {
	state, ok := world.GetResource[*input.State]()
	if !ok || state == nil {
		return false, false
	}
	shift = state.KeyHeld(input.KeyLeftShift) || state.KeyHeld(input.KeyRightShift)
	shortcut = state.KeyHeld(input.KeyLeftControl) || state.KeyHeld(input.KeyRightControl) ||
		state.KeyHeld(input.KeyLeftSuper) || state.KeyHeld(input.KeyRightSuper)
	return shift, shortcut
}

func enabledHTMLOption(options []htmlui.SelectOption, current, direction int) int {
	for index := current + direction; index >= 0 && index < len(options); index += direction {
		if !options[index].Disabled {
			return index
		}
	}
	return -1
}

func updateHTMLMultipleSelection(world *ecs.World, entity ecs.Entity, control *htmlui.Control, target int, extend, shortcut, selectAll bool) bool {
	if target < 0 || target >= len(control.Options) || control.Options[target].Disabled {
		return false
	}
	if shortcut && !extend {
		changed := htmlui.SetControlOptionSelected(world, entity, target, !control.Options[target].Selected())
		htmlui.SetControlSelectionFocus(world, entity, target, target)
		return changed
	}
	if !extend {
		changed := control.SelectedCount != 1 || !control.Options[target].Selected()
		if !changed {
			htmlui.SetControlSelectionFocus(world, entity, target, target)
			return false
		}
		if !htmlui.SetControlSelected(world, entity, target) {
			return false
		}
		htmlui.SetControlSelectionFocus(world, entity, target, target)
		return true
	}
	anchor := control.SelectionAnchor
	if selectAll {
		anchor = enabledHTMLOption(control.Options, -1, 1)
	} else if anchor < 0 {
		anchor = control.SelectionFocus
		if anchor < 0 {
			anchor = control.Selected
		}
		if anchor < 0 {
			anchor = target
		}
	}
	start, end := min(anchor, target), max(anchor, target)
	changed := false
	for index, option := range control.Options {
		if option.Disabled {
			continue
		}
		if option.Selected() != (index >= start && index <= end) {
			changed = true
			break
		}
	}
	if !changed {
		htmlui.SetControlSelectionFocus(world, entity, anchor, target)
		return false
	}
	return htmlui.SetControlSelectionRange(world, entity, anchor, target)
}

func syncHTMLSelectorState(world *ecs.World, entity ecs.Entity) {
	control, ok := world.Get[htmlui.Control](entity)
	if !ok {
		return
	}
	refreshHTMLControlText(world, entity, control)
}

func publishHTMLSelectChange(world *ecs.World, entity ecs.Entity) {
	control, ok := world.Get[htmlui.Control](entity)
	if !ok {
		return
	}
	refreshHTMLControlText(world, entity, control)
	writeHTMLEvent(world, entity, control, htmlui.EventInput)
	writeHTMLEvent(world, entity, control, htmlui.EventChange)
}

func enrichHTMLControls(world *ecs.World) {
	enrichHTMLControlStates(world)
	if htmlfeatures.Select {
		cleanupHTMLSelectorElements(world)
	}
	enrichHTMLParts(world)
}

func enrichHTMLControlStates(world *ecs.World) {
	state, changed, full := prepareHTMLBridge[htmlControlsScratch](world, htmlControlBridgeVersions(world))
	if !changed {
		return
	}
	controls := world.FrameScratch[htmlControlsScratch, ecs.Entity]()
	defer controls.ReleaseUnused()
	query := world.Query[htmlui.Control]()
	changes := state.changes(world)
	if !full {
		query = world.Query[htmlui.Control](changes.Changed[htmlui.Control]())
	}
	for entity, access := range query.All {
		control := access.Get()

		state, exists := world.Get[htmlControlState](entity)
		// Structural HTML updates can change order without changing authored
		// control data. Keep the selector bridge current without rebuilding it.
		if htmlfeatures.Select && exists && control.Tag == "select" {
			if selector := world.GetRef[Selector](entity); selector != nil {
				stack := htmlControlStackIndex(world, entity)
				if selector.StackIndex != stack {
					current := world.GetMut[Selector](entity)
					current.StackIndex = stack
				}
			}
		}
		if !exists || state.RenderRevision != control.RenderRevision {
			controls.Values = append(controls.Values, entity)
		}
	}
	for _, entity := range controls.Values {
		control, ok := world.Get[htmlui.Control](entity)
		if !ok {
			continue
		}
		if runtime := world.GetMut[htmlControlState](entity); runtime != nil {
			runtime.RenderRevision = control.RenderRevision
			refreshRetainedHTMLControl(world, entity, control)
			continue
		}
		runtime := htmlControlState{RenderRevision: control.RenderRevision}
		switch {
		case isHTMLTextControl(control):
			if control.Tag == "textarea" {
				textarea := Textarea{Wrap: control.Wrap}
				syncHTMLTextareaScrollStyle(world, entity, &textarea, false)
				_ = world.Insert3(entity, Control{}, runtime, textarea)
			} else {
				_ = world.Insert3(entity, Control{}, runtime, Input{})
			}
		case control.Tag == "button" || control.Tag == "input":
			_ = world.Insert3(entity, Control{}, runtime, Button{})
		case htmlfeatures.Select && control.Tag == "select":
			selector := Selector{ItemHeight: htmlSelectorDefaultItemHeight, ListHeight: float32(len(control.Options)) * htmlSelectorDefaultItemHeight, StackIndex: htmlControlStackIndex(world, entity)}
			// Reuse the common control patch on mount. A select-specific four-type
			// patch would also link its generated ECS command machinery.
			_ = world.Insert2(entity, Control{}, runtime)
			_ = world.Insert(entity, selector)
			_ = world.Insert(entity, scene.FocusedInputHandler{Handle: handleHTMLSelectInput})
			bindHTMLSelector(world, entity, control, mgl32.Vec2{})
			syncHTMLSelectorState(world, entity)
			setHTMLSelectorVisibility(world, entity, control.Open)
		default:
			_ = world.Insert2(entity, Control{}, runtime)
		}
	}

	state.capture(world, htmlControlBridgeVersions(world))
}

const (
	htmlSelectorDefaultItemHeight float32 = 30
	htmlSelectorPopupGap          float32 = 4
)

// HTMLSelectStyle supplies native option interaction colors for an HTML surface.
// Normal option colors continue to come from the authored select control.
type HTMLSelectStyle struct {
	Item StateStyle[SurfaceStyle]
	Text StateStyle[graphics.ColorRGBA]
}

func htmlSelectStyleFor(world *ecs.World, selector ecs.Entity) *HTMLSelectStyle {
	control := world.GetRef[htmlui.Control](selector)
	if control == nil {
		return nil
	}
	return world.GetRef[HTMLSelectStyle](control.Owner)
}

func htmlOptionColor(world *ecs.World, owner ecs.Entity) (graphics.ColorRGBA, bool) {
	if !htmlfeatures.Select {
		return graphics.ColorRGBA{}, false
	}
	item := world.GetRef[SelectorItem](owner)
	if item == nil {
		return graphics.ColorRGBA{}, false
	}
	color, ok := htmlui.ControlTextColor(world, item.Owner)
	if !ok {
		return color, false
	}
	if state, exists := controlViewFor(world, owner); exists {
		if authored := htmlSelectStyleFor(world, item.Owner); authored != nil {
			color = authored.Text.resolveOr(controlState(&state, false), &color)
		} else if (state.Selected || state.Hovered || state.Pressed) && !state.Disabled {
			color = graphics.White
		}
	}
	return color, true
}

func htmlControlStackIndex(world *ecs.World, entity ecs.Entity) int {
	if stack, ok := world.Get[scene.UIStackIndex](entity); ok {
		return int(stack)
	}
	return 0
}

func bindHTMLSelector(world *ecs.World, owner ecs.Entity, control htmlui.Control, position mgl32.Vec2) {
	if world == nil || owner == 0 || !world.IsAlive(owner) || popupFor(world, owner) != nil {
		return
	}
	retirements := world.FrameValue[htmlSelectorRetirements, htmlSelectorRetirements]()
	if !retirements.bound {
		world.OnComponentRemove[*selectorPopup](retireHTMLSelector)
		retirements.bound = true
	}
	controlView, ok := world.Get[scene.InputTarget2D](owner)
	if !ok {
		return
	}
	itemHeight := htmlSelectorDefaultItemHeight
	listHeight := float32(len(control.Options)) * htmlSelectorDefaultItemHeight
	theme := controlTheme(world)
	if html := world.GetRef[htmlui.Surface](control.Owner); html != nil {
		if html.Font != nil {
			theme.Font = html.Font
		}
		if html.FontSize > 0 {
			theme.FontSize = html.FontSize
		}
		if html.DPI > 0 {
			theme.DPI = html.DPI
		}
	}
	if text, ok := htmlui.ControlTextStyle(world, owner); ok {
		if text.Font != nil {
			theme.Font = text.Font
		}
		theme.FontSize, theme.DPI = text.FontSize, text.DPI
	}
	sprite, _ := world.Get[scene.Sprite2D](owner)
	popupFill := theme.Surface
	if sprite.Shape.Fill.A > 0 {
		popupFill = sprite.Shape.Fill
	}
	popupBorder := sprite.Shape.Border
	if popupBorder.A <= 0 {
		popupBorder = alphaColor(theme.Muted, 0.48)
	}

	// The popup escapes the control's clip and clips its own scrolling options.
	viewport := mgl32.Vec2{controlView.Width, listHeight}
	bundle := newUIBundle(scene.UITransformFromXY(0, controlView.Height+htmlSelectorPopupGap), selectorPopupStackBase, 12)
	bundle.Put(scene.Parent{Entity: owner})
	bundle.Put(scene.ClipExempt2D{})
	bundle.Put(SelectorList{Selector: owner})
	bundle.Put(scene.Size2D{Width: controlView.Width, Height: listHeight})
	bundle.Put(scene.ClipRect2D{Width: controlView.Width, Height: listHeight})
	bundle.Put(scene.RoundedClip2D{Width: controlView.Width, Height: listHeight, Radius: sprite.Shape.Radius})
	bundle.Put(scene.UIScroll{Position: position, ViewportSize: viewport, ContentSize: viewport, WheelStep: itemHeight, Vertical: true, ConsumeWheel: true, DisableInput: true})
	list := world.Spawn(bundle)
	selectorStyle := formSkinFor(world, theme).Selector
	selectorStyle.Popup = ColorSurface(popupFill).WithBorder(
		scene.OutlinedRoundedRectShape2D(graphics.ColorRGBA{}, popupBorder, 0, 1),
	)
	selectorStyle.Item.Normal = ColorSurface(popupFill)
	_ = world.Insert(owner, StyleOverride[SelectorStyle]{Value: selectorStyle})
	popup := &selectorPopup{list: list, theme: theme, options: control.Options, radius: CornerRadius(sprite.Shape.Radius), authoredFont: true, controlSize: scene.Size2D{Width: controlView.Width, Height: controlView.Height}, controlShape: sprite.Shape}
	popup.parts = spawnSelectorSurfaces(world, list, controlView.Width, listHeight, popupFill, popup.radius)
	popup.bind(world, owner, controlView.Width, itemHeight, listHeight)
}

func setHTMLSelectorVisibility(world *ecs.World, selector ecs.Entity, visible bool) {
	runtime := popupFor(world, selector)
	if runtime == nil {
		return
	}
	for entity := range runtime.entities {
		setVisible(world, entity, visible)
	}
}

func retireHTMLSelector(world *ecs.World, _ ecs.Entity, removed **selectorPopup) {
	runtime := *removed
	if !runtime.authoredFont {
		return
	}
	retirements := world.FrameValue[htmlSelectorRetirements, htmlSelectorRetirements]()
	for entity := range runtime.entities {
		retirements.entities = append(retirements.entities, entity)
	}
}

func cleanupHTMLSelectorElements(world *ecs.World) {
	retirements := world.FrameValue[htmlSelectorRetirements, htmlSelectorRetirements]()
	for _, entity := range retirements.entities {
		world.Despawn(entity)
	}
	retirements.entities = retirements.entities[:0]
}

func refreshHTMLControlText(world *ecs.World, controlEntity ecs.Entity, control htmlui.Control) {
	for _, access := range world.Query2[htmlui.ControlText, scene.Text2D]().All {
		if access.A.Ref().Control == controlEntity {
			syncHTMLControlText(access.B, &control)
		}
	}
}

func syncHTMLControlText(text ecs.ComponentAccess[scene.Text2D], control *htmlui.Control) {
	value := ""
	if control.Tag == "input" && htmlControlType(*control) == "checkbox" && control.Checked() {
		value = "✓"
	}
	if control.Tag == "select" && control.Selected >= 0 && control.Selected < len(control.Options) {
		value = control.Options[control.Selected].Label
	}
	if snapshot := piecetree.FromString(value); !text.Ref().Value.Equal(snapshot) {
		text.Mut().Value = snapshot
	}
}

func isHTMLTextControl(control htmlui.Control) bool {
	return htmlfeatures.TextEditing && element.IsTextControl(control.Tag, control.Type)
}

func htmlControlType(control htmlui.Control) string {
	typeValue := strings.ToLower(strings.TrimSpace(control.Type))
	if typeValue != "" {
		return typeValue
	}
	if control.Tag == "button" {
		return "submit"
	}
	return "text"
}

func writeHTMLEvent(world *ecs.World, target ecs.Entity, control htmlui.Control, kind htmlui.EventKind) {
	bubbles := kind != htmlui.EventFocus && kind != htmlui.EventBlur
	event := htmlui.Event{
		Entity: control.Owner, Target: target, ID: control.ID, FormID: control.FormID, Name: control.Name, Kind: kind, Value: htmlui.ControlValue(world, target),
		Checked: control.Checked(), Selected: control.Selected, SelectedCount: control.SelectedCount, Bubbles: bubbles,
	}
	event.Cancelable = kind == htmlui.EventSubmit
	htmlui.PublishEvent(world, event)
}

func dispatchHTMLEditableBeforeInput(world *ecs.World, target ecs.Entity, inputType, data string) bool {
	editable, ok := world.Get[htmlui.Editable](target)
	if !ok {
		return false
	}
	field := world.GetRef[TextField](target)
	if field == nil {
		return false
	}
	event := htmlui.PublishEvent(world, htmlui.Event{
		Entity: editable.Owner, Target: target, ID: editable.ID, Kind: htmlui.EventBeforeInput,
		Value: field.Text().String(), InputType: inputType, Data: data, Anchor: field.Anchor, Focus: field.Caret,
		Bubbles: true, Cancelable: true,
	})
	return event.DefaultPrevented
}

func publishHTMLTextInput(world *ecs.World, target ecs.Entity, inputType, data string) {
	htmlui.CommitTextEdit(world, target)
	field := world.GetRef[TextField](target)
	if field == nil {
		return
	}
	if editable, ok := world.Get[htmlui.Editable](target); ok {
		htmlui.PublishEvent(world, htmlui.Event{
			Entity: editable.Owner, Target: target, ID: editable.ID, Kind: htmlui.EventInput, Value: field.Text().String(),
			InputType: inputType, Data: data, Anchor: field.Anchor, Focus: field.Caret, Bubbles: true,
		})
	} else if control, ok := world.Get[htmlui.Control](target); ok {
		if field.Buffer != nil {
			htmlui.PublishEvent(world, htmlui.Event{Entity: control.Owner, Target: target, ID: control.ID, FormID: control.FormID, Name: control.Name, Kind: htmlui.EventInput, Snapshot: field.Source, Document: true, Bubbles: true})
		} else {
			writeHTMLEvent(world, target, control, htmlui.EventInput)
		}
	}
}

func submitHTMLControl(world *ecs.World, entity ecs.Entity) {
	if control, ok := world.Get[htmlui.Control](entity); ok {
		commitHTMLControl(world, entity, control)
		writeHTMLEvent(world, entity, control, htmlui.EventSubmit)
	}
}

func commitHTMLControl(world *ecs.World, target ecs.Entity, control htmlui.Control) {
	field := world.GetRef[TextField](target)
	if field == nil || field.CommittedValue == field.Text().String() {
		return
	}
	world.GetMut[TextField](target).CommittedValue = field.Text().String()
	writeHTMLEvent(world, target, control, htmlui.EventChange)
}

// BlurHTMLControl removes focus from a native HTML control, including its text
// input and IME state, like HTMLElement.blur().
func BlurHTMLControl(world *ecs.World, entity ecs.Entity) {
	if !world.Has[htmlui.Control](entity) {
		return
	}
	if state, ok := world.GetResource[*uiEventState](); ok && state != nil && state.Focused == entity {
		focus(world, state, 0)
	}
}

// HTML buttons activate with Enter on keydown and Space on keyup. Select
// navigation changes the live selection without sending scene-level commands.
func updateHTMLKeyboard(world *ecs.World, entity ecs.Entity, inputState *input.State) {
	c, ok := world.Get[htmlui.Control](entity)
	if !ok || c.Disabled || inputState.Composing() {
		return
	}
	kind := htmlControlType(c)
	if htmlfeatures.Select && c.Tag == "select" && !c.Multiple {
		index := -1
		switch {
		case inputState.KeyPressed(input.KeyDown):
			index = enabledHTMLOption(c.Options, c.Selected, 1)
		case inputState.KeyPressed(input.KeyUp):
			index = enabledHTMLOption(c.Options, c.Selected, -1)
		case inputState.KeyPressed(input.KeyHome):
			index = enabledHTMLOption(c.Options, -1, 1)
		case inputState.KeyPressed(input.KeyEnd):
			index = enabledHTMLOption(c.Options, len(c.Options), -1)
		case inputState.KeyPressed(input.KeyEscape):
			SetHTMLSelectOpen(world, entity, false)
		case inputState.KeyPressed(input.KeyEnter), inputState.KeyPressed(input.KeySpace):
			scene.DispatchInputEvent(world, scene.InputEvent{Entity: entity, Kind: scene.InputEventTap})
		}
		if index >= 0 && index != c.Selected && htmlui.SetControlSelected(world, entity, index) {
			publishHTMLSelectChange(world, entity)
		}
		return
	}
	button := c.Tag == "button" || kind == "button" || kind == "submit" || kind == "reset"
	if !button && kind != "checkbox" && kind != "radio" {
		return
	}
	state := world.GetMut[htmlControlState](entity)
	if state == nil {
		return
	}
	if inputState.KeyPressed(input.KeySpace) {
		state.SpacePressed = true
	}
	space := inputState.KeyReleased(input.KeySpace) && state.SpacePressed
	if inputState.KeyReleased(input.KeySpace) {
		state.SpacePressed = false
	}
	if space || button && inputState.KeyPressed(input.KeyEnter) {
		scene.DispatchInputEvent(world, scene.InputEvent{Entity: entity, Kind: scene.InputEventTap})
	}
}

// Refresh authored data while preserving the live interaction components of a
// retained control. A select popup is regenerated only when its content or
// geometry changes; the select itself keeps its identity and keyboard state.
func refreshRetainedHTMLControl(world *ecs.World, entity ecs.Entity, control htmlui.Control) {
	if htmlfeatures.TextEditing {
		if textarea := world.GetMut[Textarea](entity); textarea != nil {
			textarea.Wrap = control.Wrap
			syncHTMLTextareaScrollStyle(world, entity, textarea, true)
		}
	}
	if !htmlfeatures.Select || control.Tag != "select" {
		return
	}
	target, _ := world.Get[scene.InputTarget2D](entity)
	sprite, _ := world.Get[scene.Sprite2D](entity)
	var scrollPosition mgl32.Vec2
	if runtime := popupFor(world, entity); runtime != nil && (runtime.controlSize.Width != target.Width || runtime.controlSize.Height != target.Height || runtime.controlShape != sprite.Shape || !slices.Equal(runtime.options, control.Options)) {
		if scroll := world.GetRef[scene.UIScroll](runtime.list); scroll != nil {
			scrollPosition = scroll.Position
		}
		world.Discard(entity, ecs.Type[*selectorPopup]())
	}
	if selector := world.GetMut[Selector](entity); selector != nil {
		selector.ItemHeight, selector.ListHeight = htmlSelectorDefaultItemHeight, float32(len(control.Options))*htmlSelectorDefaultItemHeight
		selector.StackIndex = htmlControlStackIndex(world, entity)
	}
	bindHTMLSelector(world, entity, control, scrollPosition)
	syncHTMLSelectorState(world, entity)
	setHTMLSelectorVisibility(world, entity, control.Open)
}
